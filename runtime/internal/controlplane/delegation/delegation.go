// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package delegation lets the engine act for a user at the Control API without holding the user's token (ADR-MA-009).
// For one attempt the engine signs a short-lived assertion naming the account, the subject, the run, the operation and the
// only RPCs it may call. The Control API verifies it against the engine's public key, authenticates the request as the
// subject, and refuses any other method or account. The database then evaluates the subject's own permissions, so the
// engine never has more authority than the user, and a revoked membership blocks the next attempt. Nothing here stores a
// credential.
package delegation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	grpcauth "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/api/scopes"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

const (
	// Header carries the assertion. It is never sent together with an Authorization header.
	Header = "x-robotelos-delegation"
	// DefaultLifetime is how long an assertion lives: one attempt, not a session.
	DefaultLifetime = 60 * time.Second
	// MaxLifetime is the longest assertion a verifier accepts, whatever a signer wrote.
	MaxLifetime = 2 * time.Minute

	issuer   = "robotelos-engine"
	audience = "robotelos-controlplane"
	leeway   = 5 * time.Second
)

// Errors a Verifier reports.
var (
	ErrInvalid           = errors.New("invalid delegation assertion")
	ErrExpired           = errors.New("delegation assertion expired")
	ErrMethodNotAllowed  = errors.New("delegation assertion does not allow this method")
	ErrAccountNotAllowed = errors.New("this key may not act in this account")
)

// Claims is what an assertion says. JTI and Expiry are set by the signer.
type Claims struct {
	Subject   string // the control-plane user the engine acts for
	AccountID string // the only account the assertion is good for
	RunID     string
	OpKey     string
	Scopes    []string // delegable scopes (resource:action); each opens only the RPCs the registry lists for it
	// Command is the command id the assertion is good for. A call that creates something must carry exactly this id (checked by
	// AccountBinding), so a captured assertion can only replay the idempotent command it was signed for.
	Command string
	JTI     string
	Expiry  time.Time
}

type wire struct {
	Account string `json:"acct"`
	Run     string `json:"run"`
	Op      string `json:"op,omitempty"`
	Scope   string `json:"scope"` // space delimited, as an OAuth 2.0 access token carries it (RFC 9068)
	Cmd     string `json:"cmd,omitempty"`
}

// Option configures a Signer or Verifier.
type Option func(*settings)

type settings struct {
	now      func() time.Time
	lifetime time.Duration
	keyID    string
}

// WithKeyID names the signing key in the assertion's header, so the Control API can find the key and the accounts it is registered
// for. Without it the assertion carries no key id.
func WithKeyID(id string) Option { return func(s *settings) { s.keyID = id } }

// WithClock replaces the wall clock, for tests.
func WithClock(now func() time.Time) Option { return func(s *settings) { s.now = now } }

// WithLifetime sets how long a signer's assertions live.
func WithLifetime(d time.Duration) Option { return func(s *settings) { s.lifetime = d } }

func settingsOf(opts []Option) settings {
	s := settings{now: time.Now, lifetime: DefaultLifetime}
	for _, o := range opts {
		o(&s)
	}
	return s
}

// Signer is the engine's side.
type Signer struct {
	signer jose.Signer
	s      settings
}

// NewSigner signs with the engine's Ed25519 key.
func NewSigner(key ed25519.PrivateKey, opts ...Option) (*Signer, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("delegation: an Ed25519 private key is required")
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: jose.JSONWebKey{Key: key, KeyID: settingsOf(opts).keyID}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return nil, fmt.Errorf("delegation: build signer: %w", err)
	}
	return &Signer{signer: signer, s: settingsOf(opts)}, nil
}

// Sign returns an assertion for the claims. It refuses claims that name no subject, account, run or scope, a scope that is not registered,
// including a wildcard.
func (s *Signer) Sign(c Claims) (string, error) {
	if c.Subject == "" || c.AccountID == "" || c.RunID == "" || len(c.Scopes) == 0 {
		return "", errors.New("delegation: subject, account, run and at least one scope are required")
	}
	for _, s := range c.Scopes {
		if !scopes.Delegable(s) {
			return "", fmt.Errorf("delegation: %q is not a scope the engine may delegate", s)
		}
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", fmt.Errorf("delegation: create an identifier: %w", err)
	}
	now := s.s.now()
	std := jwt.Claims{
		Issuer: issuer, Audience: jwt.Audience{audience}, Subject: c.Subject, ID: hex.EncodeToString(id),
		IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(s.s.lifetime)),
	}
	token, err := jwt.Signed(s.signer).Claims(std).Claims(wire{Account: c.AccountID, Run: c.RunID, Op: c.OpKey, Scope: strings.Join(c.Scopes, " "), Cmd: c.Command}).Serialize()
	if err != nil {
		return "", fmt.Errorf("delegation: sign: %w", err)
	}
	return token, nil
}

// Verifier is the Control API's side.
type Verifier struct {
	key  ed25519.PublicKey // the one key of a single-key verifier, which serves every account and needs no key id
	ring map[string]Key    // the registered keys, by key id; when set it replaces key
	s    settings
}

// Key is an engine's public key, registered with the accounts it may serve.
type Key struct {
	ID       string
	Public   ed25519.PublicKey
	Accounts []string
}

// NewKeyRing checks assertions against several engines' keys, each registered by key id with the accounts it may act in. An
// assertion must name a registered key id, be signed by that key, and be for one of its accounts: a key that leaks, or an
// engine run by someone else, can then act only inside its own accounts.
func NewKeyRing(keys []Key, opts ...Option) (*Verifier, error) {
	if len(keys) == 0 {
		return nil, errors.New("delegation: at least one engine key is required")
	}
	ring := make(map[string]Key, len(keys))
	for _, k := range keys {
		switch {
		case k.ID == "":
			return nil, errors.New("delegation: every engine key needs an id")
		case len(k.Public) != ed25519.PublicKeySize:
			return nil, fmt.Errorf("delegation: engine key %q is not an Ed25519 public key", k.ID)
		case len(k.Accounts) == 0:
			return nil, fmt.Errorf("delegation: engine key %q is registered for no account", k.ID)
		}
		if _, dup := ring[k.ID]; dup {
			return nil, fmt.Errorf("delegation: engine key id %q is registered twice", k.ID)
		}
		ring[k.ID] = Key{ID: k.ID, Public: slices.Clone(k.Public), Accounts: slices.Clone(k.Accounts)}
	}
	return &Verifier{ring: ring, s: settingsOf(opts)}, nil
}

// NewVerifier checks assertions against the engine's public key.
func NewVerifier(key ed25519.PublicKey, opts ...Option) (*Verifier, error) {
	if len(key) != ed25519.PublicKeySize {
		return nil, errors.New("delegation: an Ed25519 public key is required")
	}
	return &Verifier{key: key, s: settingsOf(opts)}, nil
}

// Verify checks signature, issuer, audience, lifetime and time, and that the assertion names the method.
func (v *Verifier) Verify(token, method string) (Claims, error) {
	parsed, err := jwt.ParseSigned(token, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil {
		return Claims{}, ErrInvalid
	}
	verifyKey := v.key
	var registered *Key
	if v.ring != nil {
		if len(parsed.Headers) != 1 {
			return Claims{}, ErrInvalid
		}
		k, ok := v.ring[parsed.Headers[0].KeyID]
		if !ok {
			return Claims{}, ErrInvalid
		}
		verifyKey, registered = k.Public, &k
	}
	var std jwt.Claims
	var w wire
	if err := parsed.Claims(verifyKey, &std, &w); err != nil {
		return Claims{}, ErrInvalid
	}
	if std.Issuer != issuer || !std.Audience.Contains(audience) || std.Subject == "" || std.ID == "" ||
		std.IssuedAt == nil || std.NotBefore == nil || std.Expiry == nil || w.Account == "" || w.Run == "" {
		return Claims{}, ErrInvalid
	}
	if std.Expiry.Time().Sub(std.IssuedAt.Time()) > MaxLifetime {
		return Claims{}, ErrInvalid
	}
	now := v.s.now()
	if now.After(std.Expiry.Time().Add(leeway)) {
		return Claims{}, ErrExpired
	}
	if std.NotBefore.Time().After(now.Add(leeway)) || std.IssuedAt.Time().After(now.Add(leeway)) {
		return Claims{}, ErrInvalid
	}
	granted := strings.Fields(w.Scope)
	if registered != nil && !slices.Contains(registered.Accounts, w.Account) {
		return Claims{}, ErrAccountNotAllowed
	}
	if !scopes.Opens(granted, method) {
		return Claims{}, ErrMethodNotAllowed
	}
	return Claims{Subject: std.Subject, AccountID: w.Account, RunID: w.Run, OpKey: w.Op, Command: w.Cmd, Scopes: granted, JTI: std.ID, Expiry: std.Expiry.Time()}, nil
}

type claimsKey struct{}

// FromContext returns the claims of a delegated call.
func FromContext(ctx context.Context) (Claims, bool) {
	c, ok := ctx.Value(claimsKey{}).(Claims)
	return c, ok
}

// AuthFunc authenticates a delegated call as its subject. A call without an assertion goes to next. A call with a bad
// assertion, or with an assertion next to a bearer token, is refused and never falls back to another credential.
func (v *Verifier) AuthFunc(next grpcauth.AuthFunc) grpcauth.AuthFunc {
	return func(ctx context.Context) (context.Context, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		values := md.Get(Header)
		if len(values) == 0 {
			return next(ctx)
		}
		if len(values) != 1 || len(md.Get("authorization")) != 0 {
			return nil, status.Error(codes.Unauthenticated, "one credential is required")
		}
		method, _ := grpc.Method(ctx)
		claims, err := v.Verify(values[0], method)
		switch {
		case errors.Is(err, ErrMethodNotAllowed), errors.Is(err, ErrAccountNotAllowed):
			return nil, status.Error(codes.PermissionDenied, err.Error())
		case err != nil:
			return nil, status.Error(codes.Unauthenticated, err.Error())
		}
		ctx = context.WithValue(ctx, claimsKey{}, claims)
		return apiidentity.WithPrincipal(ctx, apiidentity.Principal{UserID: claims.Subject}), nil
	}
}

type accountRequest interface{ GetAccountId() string }

type commandRequest interface{ GetCommandId() string }

// AccountBinding refuses a delegated call whose request names another account than the assertion. It must run after
// the authentication, and it leaves calls without an assertion alone.
func AccountBinding() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		claims, delegated := FromContext(ctx)
		if !delegated {
			return handler(ctx, req)
		}
		r, ok := req.(accountRequest)
		if !ok || r.GetAccountId() == "" || r.GetAccountId() != claims.AccountID {
			return nil, status.Error(codes.PermissionDenied, "the assertion is for another account")
		}
		if c, isCommand := req.(commandRequest); isCommand && (claims.Command == "" || !strings.EqualFold(c.GetCommandId(), claims.Command)) {
			return nil, status.Error(codes.PermissionDenied, "the assertion is for another command")
		}
		return handler(ctx, req)
	}
}

// Credentials mints a fresh assertion for every call, as gRPC per-RPC credentials.
type Credentials struct {
	signer   *Signer
	claims   Claims
	insecure bool
}

// CredentialsOption configures Credentials.
type CredentialsOption func(*Credentials)

// WithInsecureTransport allows the assertion on a connection without TLS, for tests on a loopback listener.
func WithInsecureTransport() CredentialsOption { return func(c *Credentials) { c.insecure = true } }

// NewCredentials returns credentials for one attempt: the claims name the subject, run, operation and methods.
func NewCredentials(signer *Signer, claims Claims, opts ...CredentialsOption) (*Credentials, error) {
	if signer == nil {
		return nil, errors.New("delegation: a signer is required")
	}
	if _, err := signer.Sign(claims); err != nil {
		return nil, err
	}
	c := &Credentials{signer: signer, claims: claims}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// GetRequestMetadata implements credentials.PerRPCCredentials.
func (c *Credentials) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	token, err := c.signer.Sign(c.claims)
	if err != nil {
		return nil, err
	}
	return map[string]string{Header: token}, nil
}

// RequireTransportSecurity implements credentials.PerRPCCredentials.
func (c *Credentials) RequireTransportSecurity() bool { return !c.insecure }
