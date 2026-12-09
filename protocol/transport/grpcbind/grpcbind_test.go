// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package grpcbind

import (
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/stats"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
)

type gatedStream struct {
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (s *gatedStream) SendMsg(any) error {
	if s.calls.Add(1) == 1 {
		close(s.entered)
		<-s.release
	}
	return nil
}

func (*gatedStream) RecvMsg(any) error { return io.EOF }

type checkedContext struct {
	context.Context
	checked chan struct{}
	calls   atomic.Int32
}

func (c *checkedContext) Err() error {
	if c.calls.Add(1) == 1 {
		close(c.checked)
		return nil
	}
	return c.Context.Err()
}

func TestCanceledSendWaitingForWriterLockDoesNotReachSendMsg(t *testing.T) {
	stream := &gatedStream{entered: make(chan struct{}), release: make(chan struct{})}
	c := &conn{st: stream}
	firstDone := make(chan error, 1)
	go func() { firstDone <- c.Send(context.Background(), []byte("first")) }()
	<-stream.entered // first SendMsg holds sendMu

	ctx, cancel := context.WithCancel(context.Background())
	checked := &checkedContext{Context: ctx, checked: make(chan struct{})}
	secondDone := make(chan error, 1)
	go func() { secondDone <- c.Send(checked, []byte("revoked")) }()
	<-checked.checked // second Send passed the pre-lock check and is waiting on sendMu
	cancel()
	close(stream.release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first send: %v", err)
	}
	if err := <-secondDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("revoked send error = %v; want context.Canceled", err)
	}
	if calls := stream.calls.Load(); calls != 1 {
		t.Fatalf("SendMsg called %d times; revoked queued message reached the stream", calls)
	}
}

// rpcEnds counts the RPCs that have finished on the server.
type rpcEnds struct{ n atomic.Int32 }

func (*rpcEnds) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context { return ctx }
func (e *rpcEnds) HandleRPC(_ context.Context, s stats.RPCStats) {
	if _, ok := s.(*stats.End); ok {
		e.n.Add(1)
	}
}
func (*rpcEnds) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context { return ctx }
func (*rpcEnds) HandleConn(context.Context, stats.ConnStats)                       {}

// blackhole is a TCP relay that can be told to swallow everything in both directions while
// it keeps both sockets open, which is what a vanished peer or a dead NAT flow looks like.
type blackhole struct {
	addr string
	dead atomic.Bool
}

func newBlackhole(t *testing.T, target string) *blackhole {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	b := &blackhole{addr: l.Addr().String()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			up, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", target)
			if err != nil {
				_ = c.Close()
				return
			}
			t.Cleanup(func() { _ = c.Close(); _ = up.Close() })
			go b.pipe(up, c)
			go b.pipe(c, up)
		}
	}()
	return b
}

func (b *blackhole) pipe(dst, src net.Conn) {
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 && !b.dead.Load() {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return
			}
			return
		}
	}
}

// startServer serves the binding with a one second keepalive.
func startServer(t *testing.T) (addr string, ends *rpcEnds) {
	t.Helper()
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ends = &rpcEnds{}
	opts := append(ServerOptions(srv), KeepAliveOptions(time.Second, time.Second)...)
	opts = append(opts, grpc.StatsHandler(ends))
	gs := grpc.NewServer(opts...)
	Register(gs, srv, BearerTokens(map[string]server.Principal{"tok": {ID: "par_g", Account: "acct_g", Display: "G"}}))
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = gs.Serve(l) }()
	t.Cleanup(gs.Stop)
	return l.Addr().String(), ends
}

func connect(t *testing.T, addr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := Dial(ctx, addr, "tok")
	if err != nil {
		t.Fatal(err)
	}
	c := client.New(conn)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "t"}}); err != nil {
		t.Fatal(err)
	}
}

// A peer that stops answering is dropped by the server's keepalive, and its stream ends.
func TestServerDropsAPeerThatStopsAnswering(t *testing.T) {
	addr, ends := startServer(t)
	relay := newBlackhole(t, addr)
	connect(t, relay.addr)
	relay.dead.Store(true)
	deadline := time.Now().Add(10 * time.Second)
	for ends.n.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the server kept the stream of a peer that answers no ping")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A peer that answers pings keeps its stream well past the keepalive interval and timeout.
func TestServerKeepsAPeerThatAnswers(t *testing.T) {
	addr, ends := startServer(t)
	relay := newBlackhole(t, addr)
	connect(t, relay.addr)
	time.Sleep(3500 * time.Millisecond) // three quiet intervals
	if ends.n.Load() != 0 {
		t.Fatal("the server dropped a peer that answers its pings")
	}
}

func TestDefaultsApplyThroughServerOptions(t *testing.T) {
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if n := len(ServerOptions(srv)); n != 3 {
		t.Fatalf("ServerOptions has %d options, want codec, receive size and keepalive", n)
	}
}

type signaledContext struct {
	context.Context
	checked chan struct{}
	first   atomic.Bool
}

func (c *signaledContext) Err() error {
	err := c.Context.Err()
	if c.first.CompareAndSwap(false, true) {
		close(c.checked)
	}
	return err
}

type countingWriteStream struct {
	stream
	sends int
}

func (s *countingWriteStream) SendMsg(any) error {
	s.sends++
	return nil
}

func TestSendRechecksGenerationAfterWaitingForWriteLock(t *testing.T) {
	ctx, retire := context.WithCancel(t.Context())
	defer retire()
	scoped := &signaledContext{Context: ctx, checked: make(chan struct{})}
	st := &countingWriteStream{}
	c := &conn{st: st}
	c.sendMu.Lock()
	result := make(chan error, 1)
	go func() { result <- c.Send(scoped, []byte("frame")) }()
	<-scoped.checked
	retire()
	c.sendMu.Unlock()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("send result = %v, want cancellation", err)
	}
	if st.sends != 0 {
		t.Fatal("canceled generation reached the gRPC stream")
	}
}
