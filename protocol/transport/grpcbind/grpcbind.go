// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package grpcbind binds the message layer to gRPC: one bidirectional stream
// per connection, each gRPC message one protocol message carried as raw JSON
// bytes (proposal section 12.3). A custom codec passes the bytes through, so
// there is no IDL and no generated code; numbers and digests stay exact.
package grpcbind

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/mem"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/protocol/transport"
)

const (
	serviceName = "robotelos.protocol.v1.Conversation"
	method      = "/" + serviceName + "/Connect"
	codecName   = "robotelos-json-bytes"
)

// Authenticator maps the stream's metadata to a principal. False yields UNAUTHENTICATED.
type Authenticator func(md metadata.MD) (server.Principal, bool)

// BearerTokens authenticates by a static map from bearer token to principal.
func BearerTokens(tokens map[string]server.Principal) Authenticator {
	return func(md metadata.MD) (server.Principal, bool) {
		for _, v := range md.Get("authorization") {
			if t, ok := strings.CutPrefix(v, "Bearer "); ok {
				if p, ok := tokens[t]; ok {
					return p, true
				}
			}
		}
		return server.Principal{}, false
	}
}

// FromAuth adapts a server-wide auth.Authenticator to the gRPC metadata form.
func FromAuth(a auth.Authenticator) Authenticator {
	return func(md metadata.MD) (server.Principal, bool) {
		for _, v := range md.Get("authorization") {
			if token := auth.Bearer(v); token != "" {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				p, err := a.Authenticate(ctx, token)
				cancel()
				if err == nil {
					p.Channel, p.CallerClass = "", "" // the server's to say, never the credential's
					return p, true
				}
			}
		}
		return server.Principal{}, false
	}
}

// FromAuthWithIdentity is FromAuth for a server that also accepts the end user's token in the
// x-auth-identity metadata.
func FromAuthWithIdentity(a, identity auth.Authenticator) Authenticator {
	base := FromAuth(a)
	return func(md metadata.MD) (server.Principal, bool) {
		p, ok := base(md)
		if !ok {
			return server.Principal{}, false
		}
		token := ""
		for _, v := range md.Get(strings.ToLower(auth.IdentityHeader)) {
			if token = auth.Bearer(v); token != "" {
				break
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		p, err := auth.WithIdentity(ctx, p, token, identity)
		return p, err == nil
	}
}

// message is the one gRPC message type: opaque bytes.
type message struct{ data []byte }

type codec struct{}

func (codec) Name() string { return codecName }

func (codec) Marshal(v any) (mem.BufferSlice, error) {
	m, ok := v.(*message)
	if !ok {
		return nil, fmt.Errorf("grpcbind: cannot marshal %T", v)
	}
	return mem.BufferSlice{mem.SliceBuffer(m.data)}, nil
}

func (codec) Unmarshal(data mem.BufferSlice, v any) error {
	m, ok := v.(*message)
	if !ok {
		return fmt.Errorf("grpcbind: cannot unmarshal into %T", v)
	}
	m.data = data.Materialize()
	return nil
}

var _ encoding.CodecV2 = codec{}

// stream is the common shape of grpc.ServerStream and grpc.ClientStream.
type stream interface {
	SendMsg(m any) error
	RecvMsg(m any) error
}

type conn struct {
	st     stream
	sendMu sync.Mutex
	close  func()
}

func (c *conn) Send(ctx context.Context, msg []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	// A subscription can be revoked while it waits behind another stream write.
	// Recheck at the handoff boundary so that canceled queued frames never reach
	// SendMsg. Once SendMsg has begun, its individual write is not cancellable.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.st.SendMsg(&message{data: msg}); err != nil {
		return mapErr(err)
	}
	return nil
}

// SendGeneration implements transport.GenerationSender. An active SendMsg is
// governed by the gRPC stream. The generation is checked at the write lock.
func (c *conn) SendGeneration(ctx context.Context, msg []byte, _ bool) error {
	return c.Send(ctx, msg)
}

func (c *conn) Recv(_ context.Context) ([]byte, error) {
	var m message
	if err := c.st.RecvMsg(&m); err != nil {
		return nil, mapErr(err)
	}
	return m.data, nil
}

func (c *conn) Close() error {
	c.close()
	return nil
}

func mapErr(err error) error {
	if errors.Is(err, io.EOF) {
		return transport.ErrClosed
	}
	switch status.Code(err) {
	case codes.Canceled, codes.Unavailable, codes.OK:
		return transport.ErrClosed
	}
	return fmt.Errorf("grpc: %w", err)
}

type service struct {
	srv  *server.Server
	auth Authenticator
}

// Register adds the Conversation service to a gRPC server created with
// ServerOptions, so that the byte codec is used.
func Register(gs *grpc.Server, srv *server.Server, auth Authenticator) {
	svc := &service{srv: srv, auth: auth}
	gs.RegisterService(&grpc.ServiceDesc{
		ServiceName: serviceName,
		HandlerType: (*any)(nil),
		Streams: []grpc.StreamDesc{{
			StreamName:    "Connect",
			ServerStreams: true,
			ClientStreams: true,
			Handler:       svc.connect,
		}},
	}, svc)
}

// Defaults for the server's keepalive ping (see KeepAliveOptions).
const (
	DefaultKeepAliveInterval = 30 * time.Second
	DefaultKeepAliveTimeout  = 10 * time.Second
)

// ServerOptions returns the options a gRPC server needs for this binding, including a
// keepalive ping with the default interval and timeout.
func ServerOptions(srv *server.Server) []grpc.ServerOption {
	return append([]grpc.ServerOption{
		grpc.ForceServerCodecV2(codec{}),
		grpc.MaxRecvMsgSize(srv.Limits().MaxMessageBytes),
	}, KeepAliveOptions(DefaultKeepAliveInterval, DefaultKeepAliveTimeout)...)
}

// KeepAliveOptions makes the server ping a connection that has been quiet for interval
// and close it when the ping is not answered within timeout. Without it grpc-go pings
// after two hours, so a half-open connection (a client that vanished without a close)
// would hold its stream and the goroutines behind it for that long. Pass it after
// ServerOptions to replace the defaults. Clients answer pings on their own; the server
// accepts their pings no more often than every MinTime (grpc-go's default is 5 minutes).
func KeepAliveOptions(interval, timeout time.Duration) []grpc.ServerOption {
	return []grpc.ServerOption{grpc.KeepaliveParams(keepalive.ServerParameters{Time: interval, Timeout: timeout})}
}

func (s *service) connect(_ any, st grpc.ServerStream) error {
	md, _ := metadata.FromIncomingContext(st.Context())
	p, ok := s.auth(md)
	if !ok {
		return status.Error(codes.Unauthenticated, "unauthenticated")
	}
	ctx := server.WithTransport(st.Context(), "grpc")
	if tp := md.Get("traceparent"); len(tp) > 0 {
		ts := md.Get("tracestate")
		state := ""
		if len(ts) > 0 {
			state = ts[0]
		}
		ctx = server.WithTrace(ctx, tp[0], state)
	}
	return s.srv.Serve(ctx, &conn{st: st, close: func() {}}, p)
}

// Dial connects to target with a bearer token and opens the stream. It uses
// plaintext unless opts are given; use TLS credentials outside tests.
func Dial(_ context.Context, target, token string, opts ...grpc.DialOption) (transport.Conn, error) {
	if len(opts) == 0 {
		opts = []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
	}
	opts = append(opts, grpc.WithDefaultCallOptions(grpc.ForceCodecV2(codec{})))
	cc, err := grpc.NewClient(target, opts...)
	if err != nil {
		return nil, fmt.Errorf("grpc client: %w", err)
	}
	sctx, cancel := context.WithCancel(context.Background())
	sctx = metadata.AppendToOutgoingContext(sctx, "authorization", "Bearer "+token)
	st, err := cc.NewStream(sctx, &grpc.StreamDesc{StreamName: "Connect", ServerStreams: true, ClientStreams: true}, method)
	if err != nil {
		cancel()
		_ = cc.Close()
		return nil, fmt.Errorf("open stream: %w", err)
	}
	var once sync.Once
	return &conn{st: st, close: func() {
		once.Do(func() { cancel(); _ = cc.Close() })
	}}, nil
}
