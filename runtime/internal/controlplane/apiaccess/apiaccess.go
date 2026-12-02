// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package apiaccess is the token the Control API accepts for a caller whose membership is a claim (ADR-MA-009). The control
// plane signs it with the same key as the conversation token and publishes the same JWKS, but it is a different token: its
// audience is robotelos-api, it names the account, the role the user holds in it and the scopes it may use, and it lives a few
// minutes. The Control API refuses a conversation token (audience robotelos-gateway) and the gateway refuses this one, so a
// token for one service can never act at the other. Nothing is open by default: a call needs the scope the registry names for
// its method, and the account of the request must be the account of the token.
package apiaccess

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	grpcauth "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/api/scopes"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

const (
	// Audience is the only audience this package issues and accepts.
	Audience = "robotelos-api"
	// DefaultIssuer is the issuer both control-plane tokens carry, the one the gateway is configured with.
	DefaultIssuer = "robotelos-web"
	// Lifetime of an issued token. MaxLifetime is the longest a verifier accepts, whatever a signer wrote.
	Lifetime    = 5 * time.Minute
	MaxLifetime = 10 * time.Minute
	leeway      = 5 * time.Second
)

// ErrInvalidRequest means Issue was asked for something it will never issue: no user, no scope, or a scope that is not registered.
var ErrInvalidRequest = errors.New("apiaccess: invalid request")

// AccountSelector confirms a user's membership and returns the role in it.
type AccountSelector interface {
	SelectableAccount(ctx context.Context, userID, accountID string) (accounts.Account, error)
}

// Signer signs the claims of a token as a compact JWT (signingkeys.Provider).
type Signer interface {
	Sign(claims any) (string, error)
}

// Option configures an Issuer or a Verifier.
type Option func(*settings)

type settings struct {
	now    func() time.Time
	issuer string
}

// WithClock replaces the wall clock, for tests.
func WithClock(now func() time.Time) Option { return func(s *settings) { s.now = now } }

// WithIssuer sets the issuer claim, which must match on both sides.
func WithIssuer(issuer string) Option { return func(s *settings) { s.issuer = issuer } }

func settingsOf(opts []Option) settings {
	s := settings{now: time.Now, issuer: DefaultIssuer}
	for _, o := range opts {
		o(&s)
	}
	return s
}

// Token is an issued token and what it says.
type Token struct {
	AccessToken string
	TokenType   string
	ExpiresAt   time.Time
	AccountID   string
	Role        string
	Scopes      []string
}

type claims struct {
	Issuer    string `json:"iss"`
	Audience  string `json:"aud"`
	Subject   string `json:"sub"`
	Account   string `json:"account"`
	Role      string `json:"role"`
	Scope     string `json:"scope"`
	JTI       string `json:"jti"`
	IssuedAt  int64  `json:"iat"`
	NotBefore int64  `json:"nbf"`
	ExpiresAt int64  `json:"exp"`
}

// Issuer signs tokens for members of an account.
type Issuer struct {
	selector AccountSelector
	signer   Signer
	s        settings
}

// NewIssuer builds an Issuer.
func NewIssuer(selector AccountSelector, signer Signer, opts ...Option) (*Issuer, error) {
	if selector == nil || signer == nil {
		return nil, errors.New("apiaccess: an account selector and a signer are required")
	}
	return &Issuer{selector: selector, signer: signer, s: settingsOf(opts)}, nil
}

// Issue returns a token for the user in the account with the scopes. It is refused unless the user is a member (the role is
// read now) and every scope is registered; there is no wildcard.
func (i *Issuer) Issue(ctx context.Context, principal apiidentity.Principal, accountID string, requested []string) (Token, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return Token{}, fmt.Errorf("%w: a user is required", ErrInvalidRequest)
	}
	if len(requested) == 0 {
		return Token{}, fmt.Errorf("%w: at least one scope is required", ErrInvalidRequest)
	}
	for _, s := range requested {
		if !scopes.Known(s) {
			return Token{}, fmt.Errorf("%w: %q is not a registered scope", ErrInvalidRequest, s)
		}
	}
	account, err := i.selector.SelectableAccount(ctx, principal.UserID, accountID)
	if err != nil {
		return Token{}, fmt.Errorf("apiaccess: authorize: %w", err)
	}
	if account.AccountRole == "" {
		return Token{}, errors.New("apiaccess: the membership has no role")
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return Token{}, fmt.Errorf("apiaccess: create an identifier: %w", err)
	}
	now := i.s.now().UTC()
	expires := now.Add(Lifetime)
	raw, err := i.signer.Sign(claims{
		Issuer: i.s.issuer, Audience: Audience, Subject: principal.UserID, Account: account.ID, Role: account.AccountRole,
		Scope: strings.Join(requested, " "), JTI: hex.EncodeToString(id), IssuedAt: now.Unix(), NotBefore: now.Unix(), ExpiresAt: expires.Unix(),
	})
	if err != nil {
		return Token{}, fmt.Errorf("apiaccess: sign: %w", err)
	}
	return Token{AccessToken: raw, TokenType: "Bearer", ExpiresAt: expires, AccountID: account.ID, Role: account.AccountRole, Scopes: requested}, nil
}

// Verifier checks tokens against the control plane's published keys.
type Verifier struct {
	jwks func() []byte
	s    settings
}

// NewVerifier reads the keys from jwks on every verification, so a rotation needs no restart.
func NewVerifier(jwks func() []byte, opts ...Option) *Verifier {
	return &Verifier{jwks: jwks, s: settingsOf(opts)}
}

// AuthFunc authenticates a token of the control plane as its user, with the account, role and scopes it names. A token that
// is not the control plane's (another issuer, or not a JWT) goes to next, the normal authentication. A token that is the
// control plane's and is not valid for this API (a conversation token, an expired one, another key) is refused here and never
// falls back to another credential.
func (v *Verifier) AuthFunc(next grpcauth.AuthFunc) grpcauth.AuthFunc {
	return func(ctx context.Context) (context.Context, error) {
		raw, err := grpcauth.AuthFromMD(ctx, "bearer")
		if err != nil || issuerOf(raw) != v.s.issuer {
			if next == nil {
				return nil, status.Error(codes.Unauthenticated, "bearer token required")
			}
			return next(ctx)
		}
		principal, err := v.verify(raw)
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "the token is not valid for this API")
		}
		return apiidentity.WithPrincipal(ctx, principal), nil
	}
}

// issuerOf reads the issuer of a JWT without trusting it, only to route the token to the right verifier.
func issuerOf(raw string) string {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var c struct {
		Issuer string `json:"iss"`
	}
	if json.Unmarshal(payload, &c) != nil {
		return ""
	}
	return c.Issuer
}

func (v *Verifier) verify(raw string) (apiidentity.Principal, error) {
	parsed, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil || len(parsed.Headers) != 1 {
		return apiidentity.Principal{}, errors.New("not a signed token")
	}
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(v.jwks(), &set); err != nil {
		return apiidentity.Principal{}, errors.New("no usable keys")
	}
	keys := set.Key(parsed.Headers[0].KeyID)
	if len(keys) != 1 {
		return apiidentity.Principal{}, errors.New("unknown key")
	}
	var std jwt.Claims
	var extra struct {
		Account string `json:"account"`
		Role    string `json:"role"`
		Scope   string `json:"scope"`
	}
	if err := parsed.Claims(keys[0].Key, &std, &extra); err != nil {
		return apiidentity.Principal{}, errors.New("bad signature")
	}
	if std.Issuer != v.s.issuer || !std.Audience.Contains(Audience) || std.Subject == "" || std.ID == "" ||
		std.Expiry == nil || std.IssuedAt == nil || extra.Account == "" || extra.Role == "" || extra.Scope == "" {
		return apiidentity.Principal{}, errors.New("not a token for this API")
	}
	if std.Expiry.Time().Sub(std.IssuedAt.Time()) > MaxLifetime {
		return apiidentity.Principal{}, errors.New("lives too long")
	}
	now := v.s.now()
	if now.After(std.Expiry.Time().Add(leeway)) || std.IssuedAt.Time().After(now.Add(leeway)) || (std.NotBefore != nil && std.NotBefore.Time().After(now.Add(leeway))) {
		return apiidentity.Principal{}, errors.New("not valid now")
	}
	return apiidentity.Principal{UserID: std.Subject, Account: extra.Account, Role: extra.Role, Scope: extra.Scope}, nil
}

type accountRequest interface{ GetAccountId() string }

// Enforce refuses a call of a caller whose membership is a claim unless the scopes open its method and the request names the
// account of the token. It must run after the authentication, and it leaves every other caller alone.
func Enforce() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		p, ok := apiidentity.FromContext(ctx)
		if !ok || !p.Claimed() {
			return handler(ctx, req)
		}
		if !scopes.Opens(strings.Fields(p.Scope), info.FullMethod) {
			return nil, status.Error(codes.PermissionDenied, "the token's scopes do not allow this method")
		}
		r, ok := req.(accountRequest)
		if !ok || r.GetAccountId() == "" || r.GetAccountId() != p.Account {
			return nil, status.Error(codes.PermissionDenied, "the token is for another account")
		}
		return handler(ctx, req)
	}
}
