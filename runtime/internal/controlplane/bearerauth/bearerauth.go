// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package bearerauth authenticates native Control API callers (the CLI and MCP
// adapters) with OAuth2 access tokens issued by the OIDC provider. Signature,
// issuer, audience and expiry checks are done by go-oidc; the caller becomes
// the same apiidentity.Principal the browser session path produces.
package bearerauth

import (
	"context"
	"errors"
	"fmt"

	grpcauth "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/internal/platform/oidcverify"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// IdentityProvisioner links a verified external identity to a Robotelos user.
type IdentityProvisioner interface {
	ProvisionIdentity(ctx context.Context, issuer, subject, email, displayName string) (accounts.User, error)
}

type Config = oidcverify.Config

// Authenticator turns a bearer access token into a Principal.
type Authenticator struct {
	*oidcverify.Verifier
	users IdentityProvisioner
}

// New builds an Authenticator that also resolves callers to Robotelos users.
func New(ctx context.Context, config Config, users IdentityProvisioner) (*Authenticator, error) {
	if users == nil {
		return nil, errors.New("identity provisioner is required")
	}
	verifier, err := oidcverify.NewVerifier(ctx, config)
	if err != nil {
		return nil, err
	}
	return &Authenticator{Verifier: verifier, users: users}, nil
}

// Principal verifies a raw access token and resolves its caller to a Robotelos user. The gRPC authentication function and the
// HTTP routes that accept a bearer token (the credential intake) share it.
func (a *Authenticator) Principal(ctx context.Context, raw string) (apiidentity.Principal, error) {
	identity, err := a.Verify(ctx, raw)
	if err != nil {
		return apiidentity.Principal{}, err
	}
	user, err := a.users.ProvisionIdentity(ctx, identity.Issuer, identity.Subject, identity.Email, identity.DisplayName)
	if err != nil {
		return apiidentity.Principal{}, fmt.Errorf("resolve the caller's identity: %w", err)
	}
	return apiidentity.Principal{UserID: user.ID, Email: user.Email, DisplayName: user.DisplayName}, nil
}

// AuthFunc is installed in the go-grpc-middleware auth interceptor.
func (a *Authenticator) AuthFunc() grpcauth.AuthFunc {
	return func(ctx context.Context) (context.Context, error) {
		raw, err := grpcauth.AuthFromMD(ctx, "bearer")
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "bearer token required")
		}
		identity, err := a.Verify(ctx, raw)
		switch {
		case errors.Is(err, oidcverify.ErrEmailNotVerified):
			return nil, status.Error(codes.PermissionDenied, oidcverify.ErrEmailNotVerified.Error())
		case err != nil:
			return nil, status.Error(codes.Unauthenticated, oidcverify.ErrInvalidToken.Error())
		}
		user, err := a.users.ProvisionIdentity(ctx, identity.Issuer, identity.Subject, identity.Email, identity.DisplayName)
		if err != nil {
			return nil, status.Error(codes.Internal, "identity could not be resolved")
		}
		return apiidentity.WithPrincipal(ctx, apiidentity.Principal{UserID: user.ID, Email: user.Email, DisplayName: user.DisplayName}), nil
	}
}
