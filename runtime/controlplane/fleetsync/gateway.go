// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
)

// Gateway serves FleetSync and FleetWatch over plain HTTP/1.1 with JSON, for networks that do not carry
// HTTP/2: the same services as gRPC, mapped by grpc-gateway (WaitRevision, GetSnapshot, ReportStatus,
// ReportPools as requests, Watch as a stream of JSON lines). It is an experiment (review E5) that stands next
// to the WebSocket and SSE fallbacks until it is shown to give the same answers.
//
// The gateway authenticates a request at the connection the fleet made: the bearer credential, and, when the
// coordinator requires it, the verified client certificate, which must name the fleet of the credential. A
// loopback gRPC server, reached in memory and never on a network, then serves the request for that fleet. A
// TLS-terminating proxy in front of the gateway removes the certificate, and the request is refused: as with
// the other transports, a proxy that must be crossed passes the TLS through.
type Gateway struct {
	http.Handler
	conn   *grpc.ClientConn
	server *grpc.Server
}

// Close stops the loopback server and its connection.
func (g *Gateway) Close() {
	_ = g.conn.Close()
	g.server.Stop()
}

// NewGateway builds the gateway handler. Close it when the server stops.
func (c *Coordinator) NewGateway(logger *slog.Logger) (*Gateway, error) {
	if logger == nil {
		logger = slog.Default()
	}
	listener := bufconn.Listen(1 << 20)
	server := c.grpcServer(logger, false)
	go func() { _ = server.Serve(listener) }()
	conn, err := grpc.NewClient("passthrough:///fleet-gateway",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		server.Stop()
		return nil, err //nolint:wrapcheck // a construction failure of the loopback connection
	}
	mux, err := gatewayMux(context.Background(), conn)
	if err != nil {
		_ = conn.Close()
		server.Stop()
		return nil, err
	}
	g := &Gateway{conn: conn, server: server}
	g.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := c.authenticateRequest(r); err != nil {
			writeStatus(w, err)
			return
		}
		mux.ServeHTTP(w, r)
	})
	return g, nil
}

// gatewayMux maps FleetSync and FleetWatch on HTTP/1.1 to the loopback connection. A query parameter of a GET is mapped
// to the request field of the same name: supports_secret_revocations=true on /v1/fleet/snapshot reaches GetSnapshot as
// GetSnapshotRequest.supports_secret_revocations, and a request without it is the request of an agent without it.
func gatewayMux(ctx context.Context, conn *grpc.ClientConn) (*runtime.ServeMux, error) {
	mux := runtime.NewServeMux(runtime.WithErrorHandler(jsonStatusError))
	if err := errors.Join(
		fleetv1.RegisterFleetSyncHandlerClient(ctx, mux, fleetv1.NewFleetSyncClient(conn)),
		fleetv1.RegisterFleetWatchHandlerClient(ctx, mux, fleetv1.NewFleetWatchClient(conn)),
	); err != nil {
		return nil, fmt.Errorf("register the fleet gateway handlers: %w", err)
	}
	return mux, nil
}

// authenticateRequest checks the credential, and the certificate when it is required, before anything is
// handed to the loopback server.
func (c *Coordinator) authenticateRequest(r *http.Request) error {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return status.Error(codes.Unauthenticated, "a bearer credential is required")
	}
	id, err := c.Authenticate(r.Context(), token)
	switch {
	case errors.Is(err, ErrUnauthenticated):
		return status.Error(codes.Unauthenticated, "the credential is unknown or revoked")
	case err != nil:
		return status.Error(codes.Internal, "authentication is unavailable")
	}
	if c.bindCertificate {
		if r.TLS == nil {
			return status.Error(codes.Unauthenticated, "a verified client certificate is required")
		}
		return checkChain(r.TLS.VerifiedChains, id.ID)
	}
	return nil
}

func writeStatus(w http.ResponseWriter, err error) {
	s, _ := status.FromError(err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(runtime.HTTPStatusFromCode(s.Code()))
	_ = json.NewEncoder(w).Encode(map[string]any{"code": int32(s.Code()), "message": s.Message()})
}

// jsonStatusError answers an error of the loopback server as {"code":N,"message":"..."}, with the HTTP status
// of that code, so that a client can give back the exact gRPC status.
func jsonStatusError(_ context.Context, _ *runtime.ServeMux, _ runtime.Marshaler, w http.ResponseWriter, _ *http.Request, err error) {
	writeStatus(w, err)
}
