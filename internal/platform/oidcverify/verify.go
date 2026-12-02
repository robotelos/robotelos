// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package oidcverify checks OIDC access tokens and extracts verified claims.
package oidcverify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Config names the token issuer and the audience tokens must be minted for.
type Config struct {
	Issuer   string
	Audience string
	// Now is replaceable in tests; it defaults to the wall clock.
	Now func() time.Time
}

// Verifier checks access tokens against the provider's keys. It needs no
// database, so adapters that only gate HTTP requests can use it alone.
type Verifier struct {
	verifier *oidc.IDTokenVerifier
}

// NewVerifier discovers the provider's keys. It needs the provider to be reachable.
func NewVerifier(ctx context.Context, config Config) (*Verifier, error) {
	if strings.TrimSpace(config.Issuer) == "" || strings.TrimSpace(config.Audience) == "" {
		return nil, errors.New("OIDC issuer and API audience are required")
	}
	provider, err := oidc.NewProvider(ctx, config.Issuer)
	if err != nil {
		return nil, fmt.Errorf("discover OIDC provider: %w", err)
	}
	// go-oidc compares the token audience with ClientID. Access tokens carry the
	// API audience, so it is configured here and ID tokens are rejected.
	return &Verifier{verifier: provider.Verifier(&oidc.Config{ClientID: config.Audience, Now: config.Now})}, nil
}

// Errors reported by Verify.
var (
	ErrInvalidToken     = errors.New("invalid bearer token")
	ErrEmailNotVerified = errors.New("a verified email address is required")
)

// Identity is what a verified access token asserts about its caller.
type Identity struct {
	Issuer      string
	Subject     string
	Email       string
	DisplayName string
	ExpiresAt   time.Time
	// Scopes are the scopes of the token, from its `scope` claim: what the client was allowed, not what the person may do.
	Scopes []string
}

// Verify checks the token and returns its claims. It never touches the
// database, so HTTP adapters can reject bad tokens cheaply.
func (v *Verifier) Verify(ctx context.Context, raw string) (Identity, error) {
	token, err := v.verifier.Verify(ctx, raw)
	if err != nil || strings.TrimSpace(token.Subject) == "" {
		return Identity{}, ErrInvalidToken
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		PreferredName string `json:"preferred_username"`
		Scope         string `json:"scope"`
	}
	if err := token.Claims(&claims); err != nil {
		return Identity{}, ErrInvalidToken
	}
	if !claims.EmailVerified || strings.TrimSpace(claims.Email) == "" {
		return Identity{}, ErrEmailNotVerified
	}
	name := strings.TrimSpace(claims.Name)
	if name == "" {
		name = strings.TrimSpace(claims.PreferredName)
	}
	return Identity{Issuer: token.Issuer, Subject: token.Subject, Email: claims.Email, DisplayName: name, ExpiresAt: token.Expiry, Scopes: strings.Fields(claims.Scope)}, nil
}
