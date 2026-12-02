// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package apiserver builds the gRPC server for the Control API. The browser
// gateway and the native listener use it with different authentication
// functions, so both run the same interceptor chain around the same service.
package apiserver

import (
	"context"
	"log/slog"

	"buf.build/go/protovalidate"
	grpcmiddleware "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors"
	grpcauth "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	grpcvalidate "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/protovalidate"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/recovery"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/selector"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiaccess"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/delegation"
)

// Services are the Control API services a server offers. A nil service is not
// registered, so its calls answer Unimplemented.
type Services struct {
	Accounts controlplanev1.AccountsServer
}

// New registers the Accounts service behind panic recovery and authentication.
func New(authenticate grpcauth.AuthFunc, accounts controlplanev1.AccountsServer, logger *slog.Logger, options ...grpc.ServerOption) *grpc.Server {
	return NewWithServices(authenticate, Services{Accounts: accounts}, logger, options...)
}

// NewWithServices registers the given services behind panic recovery and
// authentication. Recovery is outermost so a panic in the authentication function
// is also contained. GetInvitation is public: the token in the link is the credential.
func NewWithServices(authenticate grpcauth.AuthFunc, services Services, logger *slog.Logger, options ...grpc.ServerOption) *grpc.Server {
	if logger == nil {
		logger = slog.Default()
	}
	public := controlplanev1.Accounts_GetInvitation_FullMethodName
	// The stats handler sees every call, including ones the interceptors refuse, and continues the
	// trace of the caller from its W3C trace context.
	options = append([]grpc.ServerOption{grpc.StatsHandler(otelgrpc.NewServerHandler()), grpc.ChainUnaryInterceptor(
		recovery.UnaryServerInterceptor(recovery.WithRecoveryHandlerContext(func(ctx context.Context, recovered any) error {
			logger.ErrorContext(ctx, "panic in Control API", "panic", recovered)
			return status.Error(codes.Internal, "internal server error")
		})),
		selector.UnaryServerInterceptor(grpcauth.UnaryServerInterceptor(authenticate), selector.MatchFunc(func(_ context.Context, call grpcmiddleware.CallMeta) bool {
			return call.FullMethod() != public
		})),
		// After authentication, so a caller who is not signed in learns nothing about the rules. The rules
		// are declared on the messages (buf.validate) and apply on every transport: REST, gRPC, MCP and CLI
		// all reach this server.
		validationInterceptor(logger),
	)}, options...)
	server := grpc.NewServer(options...)
	if services.Accounts != nil {
		controlplanev1.RegisterAccountsServer(server, services.Accounts)
	}
	return server
}

// validationInterceptor rejects a request that breaks the rules declared on its message with
// InvalidArgument, naming the fields. If the validator cannot be built it refuses every request instead of
// letting them through unchecked.
func validationInterceptor(logger *slog.Logger) grpc.UnaryServerInterceptor {
	validator, err := protovalidate.New()
	if err != nil {
		logger.Error("create the request validator; refusing all requests", "error", err)
		return func(context.Context, any, *grpc.UnaryServerInfo, grpc.UnaryHandler) (any, error) {
			return nil, status.Error(codes.Internal, "request validation is unavailable")
		}
	}
	return grpcvalidate.UnaryServerInterceptor(validator)
}

// Delegated lets the engine act for a user (ADR-MA-009). It returns the authentication function that first accepts a
// signed delegation assertion and otherwise defers to authenticate, and the server option that binds a delegated request
// to the account of its assertion. Pass the option to New or NewWithServices.
func Delegated(authenticate grpcauth.AuthFunc, verifier *delegation.Verifier) (grpcauth.AuthFunc, []grpc.ServerOption) {
	return verifier.AuthFunc(authenticate), []grpc.ServerOption{grpc.ChainUnaryInterceptor(delegation.AccountBinding())}
}

// Claimed lets a caller whose membership is a claim of a token the control plane signed (ADR-MA-009) call this API. It returns
// the authentication function that first accepts such a token and otherwise defers to authenticate (an identity provider's
// token), and the server option that makes a claimed call need the scope of its method and the account of its token.
func Claimed(authenticate grpcauth.AuthFunc, verifier *apiaccess.Verifier) (grpcauth.AuthFunc, []grpc.ServerOption) {
	return verifier.AuthFunc(authenticate), []grpc.ServerOption{grpc.ChainUnaryInterceptor(apiaccess.Enforce())}
}
