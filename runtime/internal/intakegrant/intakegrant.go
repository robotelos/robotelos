// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package intakegrant is the signed, short-lived grant that lets one person store one credential version in one fleet
// (design-secrets.md, sections 3 and 4; issue 124). The control plane signs it after it checked who asks; the fleet's
// intake verifies it against the control plane's published keys. The package is neutral: it imports neither plane nor
// the database, so both sides may use it and the fleet's intake cannot reach the control database through it.
//
// It writes no cryptography. Signing is the injected Signer (signingkeys.Provider.Sign), and verification is go-jose:
// jwt.ParseSigned with ES256 only, the key chosen by key id from a jose.JSONWebKeySet. The control plane signs the grant
// with the key of its conversation and API tokens, so the audience is what keeps them apart: a grant's audience is the
// fixed prefix plus the fleet, which the API verifier (exact audience robotelos-api) and the gateway refuse, and a token
// of either is refused here.
//
// Spending a grant once is not done here: the verifier says the grant is genuine and gives its jti; the intake records
// the jti in its own database.
package intakegrant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
)

const (
	// AudiencePrefix starts the audience of every grant; the fleet's id follows it.
	AudiencePrefix = "robotelos-intake:"
	// DefaultIssuer is the issuer the control plane's tokens carry (apiaccess.DefaultIssuer, the gateway's configuration).
	DefaultIssuer = "robotelos-web"
	// MaxLifetime is the longest a grant lives, whatever a signer wrote; it is the one-time link's lifetime.
	MaxLifetime = 10 * time.Minute

	leeway       = 5 * time.Second
	maxEnvLen    = 64
	maxSecretLen = 512
)

var (
	// ErrInvalid means the token is not a valid grant for this fleet. The message never holds a claim or the token.
	ErrInvalid = errors.New("intakegrant: not a valid grant")
	// ErrKeysUnavailable means the control plane's keys could not be read, so nothing can be said about the token. It is
	// not ErrInvalid: the caller refuses the request (fail closed) and may retry later.
	ErrKeysUnavailable = errors.New("intakegrant: the control plane's keys are unavailable")
	// ErrSigning means the signer failed. Its message is fixed; the cause is reachable with errors.Is and errors.As.
	ErrSigning = errors.New("intakegrant: signing failed")
)

// Audience is the audience of a grant for the fleet.
func Audience(fleetID string) string { return AudiencePrefix + fleetID }

// Signer signs the claims of a token as a compact ES256 JWT with a key id. It has the signature of
// signingkeys.Provider.Sign, so the control plane hands in its ring or its OpenBao signer.
type Signer interface {
	Sign(claims any) (string, error)
}

// KeySource returns the published key set (a JWKS document) of the control plane. An error means the keys are unavailable.
type KeySource func(ctx context.Context) ([]byte, error)

// Option configures an Issuer or a Verifier.
type Option func(*settings)

type settings struct {
	now      func() time.Time
	issuer   string
	lifetime time.Duration
	refresh  KeySource
}

// WithClock replaces the wall clock, for tests.
func WithClock(now func() time.Time) Option { return func(s *settings) { s.now = now } }

// WithIssuer sets the issuer claim, which must match on both sides.
func WithIssuer(issuer string) Option { return func(s *settings) { s.issuer = issuer } }

// WithLifetime sets how long an issued grant lives; it must be above zero and at most MaxLifetime.
func WithLifetime(d time.Duration) Option { return func(s *settings) { s.lifetime = d } }

// WithRefresh gives a Verifier a way to read the keys again once when a token names a key id the keys do not hold, so a
// rotation needs no restart. Fetcher.Refresh is rate limited, so a flood of unknown key ids is not a flood of requests.
func WithRefresh(refresh KeySource) Option { return func(s *settings) { s.refresh = refresh } }

func settingsOf(opts []Option) settings {
	s := settings{now: time.Now, issuer: DefaultIssuer, lifetime: MaxLifetime}
	for _, o := range opts {
		o(&s)
	}
	return s
}

// Grant is what the control plane asks to have signed: one version of one secret in one environment of one account, for
// one fleet, requested by one person. Every identifier but the environment and the reference is a UUID.
type Grant struct {
	Fleet       string
	Account     string
	Environment string
	SecretRef   string
	VersionID   string
	Actor       string
}

// Claims is a grant as the verifier read it.
type Claims struct {
	Issuer      string
	Fleet       string
	Account     string
	Environment string
	SecretRef   string
	VersionID   string
	// JTI is the grant's own identifier, unique per grant; the intake spends it once.
	JTI       string
	Actor     string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// wire is the claim set on the wire.
type wire struct {
	Issuer      string `json:"iss"`
	Audience    string `json:"aud"`
	Actor       string `json:"sub"`
	JTI         string `json:"jti"`
	Account     string `json:"account"`
	Environment string `json:"environment"`
	SecretRef   string `json:"secret_ref"`
	VersionID   string `json:"version_id"`
	IssuedAt    int64  `json:"iat"`
	NotBefore   int64  `json:"nbf"`
	ExpiresAt   int64  `json:"exp"`
}

// Token is a signed grant. Formatting it with fmt (%v, %+v, %#v, %s), logging it with log/slog (JSON or text handler) and
// encoding it as JSON or text print neither the compact token nor the claims. Reading the Value field is the only way to
// get the token out, so a log line or a response body cannot carry it by accident.
type Token struct {
	// Value is the compact JWT. Hand it to the person; never log it.
	Value  string
	Claims Claims
}

const redacted = "intakegrant.Token(redacted)"

// String redacts the token.
func (Token) String() string { return redacted }

// GoString redacts the token.
func (Token) GoString() string { return redacted }

// LogValue redacts the token for log/slog.
func (Token) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalJSON redacts the token for encoding/json.
func (Token) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

// MarshalText redacts the token for text encoders.
func (Token) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Issuer signs grants.
type Issuer struct {
	signer Signer
	s      settings
}

// NewIssuer builds an Issuer. The lifetime must be above zero and at most MaxLifetime.
func NewIssuer(signer Signer, opts ...Option) (*Issuer, error) {
	if signer == nil {
		return nil, errors.New("intakegrant: a signer is required")
	}
	s := settingsOf(opts)
	if s.lifetime <= 0 || s.lifetime > MaxLifetime {
		return nil, fmt.Errorf("intakegrant: the lifetime must be above zero and at most %s", MaxLifetime)
	}
	if strings.TrimSpace(s.issuer) == "" {
		return nil, errors.New("intakegrant: an issuer is required")
	}
	return &Issuer{signer: signer, s: s}, nil
}

type signError struct{ cause error }

func (signError) Error() string     { return ErrSigning.Error() }
func (e signError) Unwrap() []error { return []error{ErrSigning, e.cause} }

func newSignError(cause error) error { return signError{cause: cause} }

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil && len(s) == 36
}

func inRange(s string, limit int) bool {
	return s != "" && len(s) <= limit && utf8.ValidString(s) && !hasControl(s)
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// Sign signs a grant that lives for the issuer's lifetime. It refuses a grant with a missing or malformed field before it
// calls the signer. A failure of the signer returns ErrSigning with a fixed message and no token.
func (i *Issuer) Sign(g Grant) (Token, error) {
	if !isUUID(g.Fleet) || !isUUID(g.Account) || !isUUID(g.VersionID) || !isUUID(g.Actor) ||
		!inRange(g.Environment, maxEnvLen) || !inRange(g.SecretRef, maxSecretLen) {
		return Token{}, fmt.Errorf("%w: a grant needs a fleet, an account, a version and an actor (UUIDs), an environment and a secret reference", ErrInvalid)
	}
	now := i.s.now().UTC()
	exp := now.Add(i.s.lifetime)
	jti := uuid.NewString()
	raw, err := i.signer.Sign(wire{
		Issuer: i.s.issuer, Audience: Audience(g.Fleet), Actor: g.Actor, JTI: jti, Account: g.Account, Environment: g.Environment,
		SecretRef: g.SecretRef, VersionID: g.VersionID, IssuedAt: now.Unix(), NotBefore: now.Unix(), ExpiresAt: exp.Unix(),
	})
	if err != nil {
		return Token{}, newSignError(err)
	}
	if raw == "" {
		return Token{}, newSignError(errors.New("the signer returned no token"))
	}
	return Token{Value: raw, Claims: Claims{
		Issuer: i.s.issuer, Fleet: g.Fleet, Account: g.Account, Environment: g.Environment, SecretRef: g.SecretRef,
		VersionID: g.VersionID, JTI: jti, Actor: g.Actor, IssuedAt: time.Unix(now.Unix(), 0).UTC(), ExpiresAt: time.Unix(exp.Unix(), 0).UTC(),
	}}, nil
}

// Verifier checks grants for one fleet against the control plane's published keys.
type Verifier struct {
	keys  KeySource
	fleet string
	s     settings
}

// NewVerifier builds a Verifier for the fleet. keys is asked on every verification, so a rotation needs no restart; give it
// the cache of a Fetcher.
func NewVerifier(keys KeySource, fleetID string, opts ...Option) (*Verifier, error) {
	if keys == nil {
		return nil, errors.New("intakegrant: a key source is required")
	}
	if !isUUID(fleetID) {
		return nil, errors.New("intakegrant: the fleet id must be a UUID")
	}
	s := settingsOf(opts)
	if strings.TrimSpace(s.issuer) == "" {
		return nil, errors.New("intakegrant: an issuer is required")
	}
	return &Verifier{keys: keys, fleet: fleetID, s: s}, nil
}

func invalid(reason string) error { return fmt.Errorf("%w: %s", ErrInvalid, reason) }

func unavailable(cause error) error {
	return fmt.Errorf("%w: %w", ErrKeysUnavailable, cause)
}

// keyFor reads the key set from source and returns the one key of the key id, or ok=false when the set does not hold it.
func keyFor(ctx context.Context, source KeySource, kid string) (key any, ok bool, err error) {
	raw, err := source(ctx)
	if err != nil {
		return nil, false, unavailable(err)
	}
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(raw, &set); err != nil || len(set.Keys) == 0 {
		return nil, false, unavailable(errors.New("the key set is empty or malformed"))
	}
	keys := set.Key(kid)
	if len(keys) != 1 || (keys[0].Algorithm != "" && keys[0].Algorithm != string(jose.ES256)) || !keys[0].IsPublic() {
		return nil, false, nil
	}
	return keys[0].Key, true, nil
}

// Verify returns the claims of a valid grant for the verifier's fleet. A token that is not valid is ErrInvalid; keys that
// cannot be read are ErrKeysUnavailable. Neither message holds the token or a claim.
func (v *Verifier) Verify(ctx context.Context, raw string) (Claims, error) {
	parsed, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil || len(parsed.Headers) != 1 {
		return Claims{}, invalid("not a signed token")
	}
	kid := parsed.Headers[0].KeyID
	if kid == "" {
		return Claims{}, invalid("no key id")
	}
	key, ok, err := keyFor(ctx, v.keys, kid)
	if err != nil {
		return Claims{}, err
	}
	if !ok && v.s.refresh != nil {
		if key, ok, err = keyFor(ctx, v.s.refresh, kid); err != nil {
			return Claims{}, err
		}
	}
	if !ok {
		return Claims{}, invalid("unknown key")
	}
	var std jwt.Claims
	var extra struct {
		Account     string `json:"account"`
		Environment string `json:"environment"`
		SecretRef   string `json:"secret_ref"`
		VersionID   string `json:"version_id"`
	}
	if err := parsed.Claims(key, &std, &extra); err != nil {
		return Claims{}, invalid("bad signature")
	}
	return v.check(std, extra.Account, extra.Environment, extra.SecretRef, extra.VersionID)
}

func (v *Verifier) check(std jwt.Claims, account, environment, secretRef, versionID string) (Claims, error) {
	if len(std.Audience) != 1 || std.Audience[0] != Audience(v.fleet) {
		return Claims{}, invalid("not a grant for this fleet")
	}
	if std.Expiry == nil || std.IssuedAt == nil || std.ID == "" || !isUUID(std.Subject) ||
		!isUUID(account) || !isUUID(versionID) || !inRange(environment, maxEnvLen) || !inRange(secretRef, maxSecretLen) {
		return Claims{}, invalid("a claim is missing or malformed")
	}
	issued, expires := std.IssuedAt.Time(), std.Expiry.Time()
	if !expires.After(issued) || expires.Sub(issued) > MaxLifetime {
		return Claims{}, invalid("lives too long")
	}
	// The issuer and the validity window (expiry, not-before and issued-at, each with the leeway) are the library's check.
	if err := std.ValidateWithLeeway(jwt.Expected{Issuer: v.s.issuer, Time: v.s.now()}, leeway); err != nil {
		return Claims{}, invalid("wrong issuer or not valid now")
	}
	return Claims{
		Issuer: std.Issuer, Fleet: v.fleet, Account: account, Environment: environment, SecretRef: secretRef, VersionID: versionID,
		JTI: std.ID, Actor: std.Subject, IssuedAt: issued.UTC(), ExpiresAt: expires.UTC(),
	}, nil
}
