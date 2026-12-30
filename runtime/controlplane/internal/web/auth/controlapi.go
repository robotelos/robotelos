// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	grpcauth "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
)

// Extension adds services to the Control API behind the same authentication: the gRPC services
// on the private server, and their REST handlers on the gateway.
type Extension struct {
	RegisterServer   func(*grpc.Server)
	RegisterHandlers func(context.Context, *runtime.ServeMux, *grpc.ClientConn) error
	// RegisterRoutes adds plain HTTP routes (not gRPC, not generated) to the server's mux. authenticate names the
	// caller of a request: the signed-in browser session, or a bearer token when the deployment verifies one. For a
	// session it also refuses a write that does not come from the application's own origin, which the Control API's
	// own routes get from the prefix handler and a route of its own does not.
	RegisterRoutes func(mux *http.ServeMux, authenticate func(*http.Request) (apiidentity.Principal, error))
}

// DefaultServingStopBound is the stop bound of the in-process Control API gRPC server when Config.ServingStopBound is 0.
const DefaultServingStopBound = 4 * time.Second

// servingStopBound validates the stop bound of the in-process gRPC server: 0 takes the default rather than a hard stop
// at once, a negative bound is refused.
func servingStopBound(bound time.Duration) (time.Duration, error) {
	switch {
	case bound < 0:
		return 0, fmt.Errorf("the Control API gRPC stop bound %s is negative", bound)
	case bound == 0:
		return DefaultServingStopBound, nil
	default:
		return bound, nil
	}
}

// newControlGateway keeps the REST adapter on the same gRPC service and
// interceptors used by native clients. bufconn gives the web deployment a
// private in-process gRPC hop without opening a second listener. ctx is the build context; serving ends that gRPC
// server, so a role can keep it up past its stop signal while it drains (Config.Serving). Once serving ends, the server
// is stopped within stopBound (shutdown.StopGRPC; 0 means DefaultServingStopBound), and the returned channel is closed
// when that stop has returned and the hop is closed.
func newControlGateway(ctx, serving context.Context, stopBound time.Duration, sessions *scs.SessionManager, secureCookie bool, server controlplanev1.AccountsServer, logger *slog.Logger, extensions ...Extension) (http.Handler, <-chan struct{}, error) {
	if sessions == nil || server == nil {
		return nil, nil, errors.New("session manager and Control API server are required")
	}
	stopBound, err := servingStopBound(stopBound)
	if err != nil {
		return nil, nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	listener := bufconn.Listen(1 << 20)
	grpcServer := apiserver.New(sessionAuthFunc(sessions, secureCookie), server, logger)
	for _, e := range extensions {
		if e.RegisterServer != nil {
			e.RegisterServer(grpcServer)
		}
	}
	serveErr := make(chan error, 1)
	go func() {
		if err := grpcServer.Serve(listener); err != nil {
			serveErr <- err
		}
	}()

	conn, err := grpc.NewClient("passthrough:///robotelos-control", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
		return listener.Dial()
	}), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		grpcServer.Stop()
		_ = listener.Close()
		return nil, nil, fmt.Errorf("connect Control API gateway to gRPC server: %w", err)
	}
	gateway := runtime.NewServeMux(append(apiserver.GatewayOptions(), runtime.WithMetadata(func(_ context.Context, request *http.Request) metadata.MD {
		return metadata.Pairs("cookie", request.Header.Get("Cookie"))
	}))...)
	if err := controlplanev1.RegisterAccountsHandler(ctx, gateway, conn); err != nil {
		_ = conn.Close()
		grpcServer.Stop()
		_ = listener.Close()
		return nil, nil, fmt.Errorf("register Control API gateway: %w", err)
	}
	for _, e := range extensions {
		if e.RegisterHandlers == nil {
			continue
		}
		if err := e.RegisterHandlers(ctx, gateway, conn); err != nil {
			_ = conn.Close()
			grpcServer.Stop()
			_ = listener.Close()
			return nil, nil, fmt.Errorf("register Control API extension gateway: %w", err)
		}
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-serving.Done()
		// Bounded: a call held open must not keep the stop, and the role that awaits it, past the bound.
		shutdown.StopGRPC(stopBound, logger, "Control API in-process gRPC", grpcServer)
		_ = conn.Close()
		_ = listener.Close()
		select {
		case err := <-serveErr:
			if !errors.Is(err, grpc.ErrServerStopped) {
				logger.Error("Control API gRPC server stopped unexpectedly", "error", err)
			}
		default:
		}
	}()
	return gateway, stopped, nil
}

func sessionAuthFunc(sessions *scs.SessionManager, secureCookie bool) grpcauth.AuthFunc {
	cookieName := "robotelos_session"
	if secureCookie {
		cookieName = "__Host-robotelos_session"
	}
	return func(ctx context.Context) (context.Context, error) {
		incoming, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		var rawCookie string
		for _, value := range incoming.Get("cookie") {
			if rawCookie == "" {
				rawCookie = value
			} else {
				rawCookie += "; " + value
			}
		}
		request := &http.Request{Header: http.Header{"Cookie": []string{rawCookie}}}
		cookie, err := request.Cookie(cookieName)
		if err != nil || cookie.Value == "" {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		sessionCtx, err := sessions.Load(ctx, cookie.Value)
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		userID := strings.TrimSpace(sessions.GetString(sessionCtx, userIDKey))
		if userID == "" {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		principal := apiidentity.Principal{
			UserID: userID, Email: sessions.GetString(sessionCtx, emailKey),
			DisplayName: sessions.GetString(sessionCtx, displayNameKey),
		}
		return apiidentity.WithPrincipal(sessionCtx, principal), nil
	}
}

// requestPrincipal authenticates a plain HTTP request for the routes of an extension. A request that carries an
// Authorization header is judged by that header alone: a verified bearer token, or nothing. Otherwise the browser session
// (already loaded into the request by the session middleware) names the caller, and a write must come from the
// application's origin, because a cookie travels on cross-site requests.
func requestPrincipal(sessions *scs.SessionManager, origin *url.URL, bearer func(context.Context, string) (apiidentity.Principal, error)) func(*http.Request) (apiidentity.Principal, error) {
	return func(r *http.Request) (apiidentity.Principal, error) {
		if header := r.Header.Get("Authorization"); header != "" {
			scheme, token, ok := strings.Cut(header, " ")
			if !ok || !strings.EqualFold(scheme, "bearer") || strings.TrimSpace(token) == "" || bearer == nil {
				return apiidentity.Principal{}, errors.New("a verified bearer token is required")
			}
			return bearer(r.Context(), strings.TrimSpace(token))
		}
		userID := strings.TrimSpace(sessions.GetString(r.Context(), userIDKey))
		if userID == "" {
			return apiidentity.Principal{}, errors.New("authentication required")
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !requestFromSameOrigin(r, origin) {
			return apiidentity.Principal{}, errors.New("request origin is not allowed")
		}
		return apiidentity.Principal{UserID: userID, Email: sessions.GetString(r.Context(), emailKey), DisplayName: sessions.GetString(r.Context(), displayNameKey)}, nil
	}
}
