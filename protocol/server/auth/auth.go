// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package auth turns the credential a client presents into the Principal the
// server acts for. One Authenticator serves every binding (SSE, WebSocket,
// gRPC), so a deployment configures authentication once.
//
// Providers: Static (a fixed token map, for development and tests), JWT (a
// signed token from your identity provider, checked with a secret, a public key
// or a JWKS endpoint) and Chain (the first provider that accepts). Write your
// own by implementing Authenticator or with Func.
//
// The package uses only the standard library. Robotelos is not an identity
// source (PRD 5.2): the provider you plug in says who the caller is, and the
// Principal it returns carries the participant id and the home account that the
// server then enforces.
package auth

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// ErrUnauthenticated means the credential is missing, malformed, expired or not
// accepted. Bindings answer it with 401 (or gRPC UNAUTHENTICATED) and give the
// client no reason, so that a caller learns nothing about why.
var ErrUnauthenticated = errors.New("unauthenticated")

// Authenticator turns a bearer token into a Principal. It returns an error that
// wraps ErrUnauthenticated when the token is not acceptable. Any other error is
// a failure of the provider itself (for example its key server is unreachable);
// the binding treats it as unauthenticated too, but a Chain reports it
// instead of hiding it behind another provider's refusal.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (server.Principal, error)
}

// Func adapts a function to an Authenticator.
type Func func(ctx context.Context, token string) (server.Principal, error)

// Authenticate implements Authenticator.
func (f Func) Authenticate(ctx context.Context, token string) (server.Principal, error) {
	return f(ctx, token)
}

// Static accepts exactly the tokens in the map. It is for development and tests:
// real deployments use JWT or their own provider.
func Static(tokens map[string]server.Principal) Authenticator {
	copied := make(map[string]server.Principal, len(tokens))
	maps.Copy(copied, tokens)
	return observed("static", Func(func(_ context.Context, token string) (server.Principal, error) {
		if p, ok := copied[token]; ok && token != "" {
			return p, nil
		}
		return server.Principal{}, ErrUnauthenticated
	}))
}

// observed counts a provider's decisions (robotelos.auth.requests) by result: ok,
// denied (the token was refused) or error (the provider itself failed).
func observed(provider string, a Authenticator) Authenticator {
	count := counter(provider)
	return Func(func(ctx context.Context, token string) (server.Principal, error) {
		p, err := a.Authenticate(ctx, token)
		count(ctx, err)
		return p, err
	})
}

// counter returns the function that counts the decisions of one provider.
func counter(provider string) func(ctx context.Context, err error) {
	m, _ := telemetry.New(nil) // global meter provider; a nil Metrics records nothing
	return func(ctx context.Context, err error) {
		result := "ok"
		switch {
		case errors.Is(err, ErrUnauthenticated):
			result = "denied"
		case err != nil:
			result = "error"
		}
		m.Count(ctx, m.AuthRequests, 1, telemetry.KeyProvider.String(provider), telemetry.KeyResult.String(result))
	}
}

// Chain tries the providers in order and returns the first success. If none
// accepts, it returns ErrUnauthenticated; but if one failed for another reason
// than refusing the token, that error is returned so the outage is visible.
func Chain(providers ...Authenticator) Authenticator {
	return Func(func(ctx context.Context, token string) (server.Principal, error) {
		var failure error
		for _, a := range providers {
			p, err := a.Authenticate(ctx, token)
			if err == nil {
				return p, nil
			}
			if !errors.Is(err, ErrUnauthenticated) && failure == nil {
				failure = err
			}
		}
		if failure != nil {
			return server.Principal{}, failure
		}
		return server.Principal{}, ErrUnauthenticated
	})
}

// Bearer extracts the token from an Authorization header value ("Bearer x").
func Bearer(header string) string {
	const prefix = "bearer "
	if len(header) > len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
		return strings.TrimSpace(header[len(prefix):])
	}
	return ""
}

// The caller classes the server records: a request that carried an end-user identity next to the
// credential came through a gateway; any other connected directly.
const (
	CallerDirect  = "direct"
	CallerGateway = server.CallerGateway
)

// IdentityHeader carries the end user's own token when the request comes through a gateway that
// has taken the Authorization header for its own credential. Admission reads it; HTTP does not.
const IdentityHeader = "X-Auth-Identity"

// HTTP adapts an Authenticator to the form the HTTP-based bindings take: a
// function from a request to a principal. It is for a server without gateways that
// act for end users: it does not read IdentityHeader. Admission does.
func HTTP(a Authenticator) func(r *http.Request) (server.Principal, bool) {
	return func(r *http.Request) (server.Principal, bool) {
		token := Bearer(r.Header.Get("Authorization"))
		if token == "" {
			return server.Principal{}, false
		}
		p, err := a.Authenticate(r.Context(), token)
		return Direct(p), err == nil
	}
}

// Direct returns the principal of a person who presented their own credential. What an authenticator put into the
// fields that are the server's to say is dropped.
func Direct(p server.Principal) server.Principal {
	p.Channel, p.CallerClass, p.Via = "", "", server.ViaDirect
	return p
}

// Reauthenticate adapts an Authenticator to server.Config.Reauthenticate, for a server whose connections are
// authenticated with HTTP or grpcbind.FromAuth.
func Reauthenticate(a Authenticator) func(ctx context.Context, token string) (server.Principal, error) {
	return func(ctx context.Context, token string) (server.Principal, error) {
		p, err := a.Authenticate(ctx, token)
		if err != nil {
			return server.Principal{}, fmt.Errorf("refresh: %w", err)
		}
		return Direct(p), nil
	}
}
