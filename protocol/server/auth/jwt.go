// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol/principalid"
	"github.com/robotelos/robotelos/protocol/server"
)

// JWTConfig configures the JWT provider. Give exactly one key source:
//
//   - Secret: a shared secret, tokens signed with HS256;
//   - PublicKey: an *rsa.PublicKey (RS256) or *ecdsa.PublicKey on P-256 (ES256);
//   - JWKSURL: a JWKS endpoint of your identity provider, keys chosen by "kid".
//
// The algorithm is decided by the key, never by the token's header, so a token
// cannot pick a weaker algorithm ("none", or HS256 with a public key as secret).
type JWTConfig struct {
	Secret    []byte
	PublicKey crypto.PublicKey
	JWKSURL   string

	// Issuer and Audience, when set, must match the token's "iss" and "aud".
	// Set both in production: a token for another service must not work here.
	Issuer   string
	Audience string
	// RefusedAudience, when set, refuses a token that carries it, also beside Audience: a token that is meant for
	// another purpose too is not a credential here.
	RefusedAudience string

	// Claims that become the Principal. Defaults: "sub", "account", "name".
	IDClaim      string
	AccountClaim string
	DisplayClaim string
	// LabelClaims names claims whose string values are kept on the Principal as Claims, for a caller
	// that routes on them (a canary match on "tier", say). Other claims are dropped, and a claim that
	// is not a string is left out.
	LabelClaims []string
	// IDPrefix is put before the id claim unless it is already there. Default
	// principalid.Prefix, the form of the principals of the control plane.
	IDPrefix string

	Leeway time.Duration // clock skew allowed for exp and nbf; default 30 s
	Now    func() time.Time
	HTTP   *http.Client // for the JWKS request
}

type jwtAuth struct {
	cfg  JWTConfig
	keys keySource
}

// JWT returns the JWT provider. A token is accepted only if its signature
// verifies, "exp" is present and in the future, "nbf" has passed, the issuer
// and audience match when configured, and the account claim is present: a
// token with no account would have no home, so it is refused rather than
// guessed.
func JWT(cfg JWTConfig) (Authenticator, error) {
	j, err := newJWT(cfg)
	if err != nil {
		return nil, err
	}
	return observed("jwt", j), nil
}

func newJWT(cfg JWTConfig) (*jwtAuth, error) {
	sources := 0
	if len(cfg.Secret) > 0 {
		sources++
	}
	if cfg.PublicKey != nil {
		sources++
	}
	if cfg.JWKSURL != "" {
		sources++
	}
	if sources != 1 {
		return nil, errors.New("auth: JWT needs exactly one of Secret, PublicKey or JWKSURL")
	}
	if len(cfg.Secret) > 0 && len(cfg.Secret) < 32 {
		return nil, errors.New("auth: a JWT secret must be at least 32 bytes")
	}
	if cfg.IDClaim == "" {
		cfg.IDClaim = "sub"
	}
	if cfg.AccountClaim == "" {
		cfg.AccountClaim = "account"
	}
	if cfg.DisplayClaim == "" {
		cfg.DisplayClaim = "name"
	}
	if cfg.IDPrefix == "" {
		cfg.IDPrefix = principalid.Prefix
	}
	if cfg.Leeway == 0 {
		cfg.Leeway = 30 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	j := &jwtAuth{cfg: cfg}
	switch {
	case len(cfg.Secret) > 0:
		j.keys = staticKey{k: cfg.Secret}
	case cfg.PublicKey != nil:
		switch k := cfg.PublicKey.(type) {
		case *rsa.PublicKey, *ecdsa.PublicKey:
			j.keys = staticKey{k: k}
		default:
			return nil, fmt.Errorf("auth: unsupported public key type %T", cfg.PublicKey)
		}
	default:
		hc := cfg.HTTP
		if hc == nil {
			hc = &http.Client{Timeout: 10 * time.Second}
		}
		j.keys = &jwks{url: cfg.JWKSURL, hc: hc, now: cfg.Now}
	}
	return j, nil
}

type keySource interface {
	key(ctx context.Context, kid string) (any, error)
}

type staticKey struct{ k any }

func (s staticKey) key(context.Context, string) (any, error) { return s.k, nil }

func b64(s string) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode base64url: %w", err)
	}
	return b, nil
}

// Authenticate implements Authenticator.
func (j *jwtAuth) Authenticate(ctx context.Context, token string) (server.Principal, error) {
	t, err := j.verified(ctx, token)
	if err != nil {
		return server.Principal{}, err
	}
	return j.principal(t)
}

// verifiedToken is a token whose signature, times, issuer and audience have been checked.
type verifiedToken struct {
	header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	claims  map[string]any
	expires time.Time
}

func (j *jwtAuth) verified(ctx context.Context, token string) (verifiedToken, error) {
	var t verifiedToken
	deny := func(why string) (verifiedToken, error) {
		return verifiedToken{}, fmt.Errorf("%w: %s", ErrUnauthenticated, why)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return deny("not a JWT")
	}
	rawHeader, err := b64(parts[0])
	if err != nil || json.Unmarshal(rawHeader, &t.header) != nil {
		return deny("bad header")
	}
	sig, err := b64(parts[2])
	if err != nil {
		return deny("bad signature encoding")
	}
	key, err := j.keys.key(ctx, t.header.Kid)
	if err != nil {
		if errors.Is(err, ErrUnauthenticated) {
			return deny("unknown key")
		}
		return verifiedToken{}, err // the provider itself failed
	}
	if !verify(key, t.header.Alg, []byte(parts[0]+"."+parts[1]), sig) {
		return deny("signature")
	}

	raw, err := b64(parts[1])
	if err != nil {
		return deny("bad payload")
	}
	if json.Unmarshal(raw, &t.claims) != nil {
		return deny("bad payload")
	}
	now := j.cfg.Now()
	exp, ok := numeric(t.claims["exp"])
	if !ok || !now.Before(time.Unix(exp, 0).Add(j.cfg.Leeway)) {
		return deny("expired or no exp")
	}
	if nbf, ok := numeric(t.claims["nbf"]); ok && now.Add(j.cfg.Leeway).Before(time.Unix(nbf, 0)) {
		return deny("not yet valid")
	}
	if j.cfg.Issuer != "" && t.claims["iss"] != j.cfg.Issuer {
		return deny("issuer")
	}
	if j.cfg.Audience != "" && !hasAudience(t.claims["aud"], j.cfg.Audience) {
		return deny("audience")
	}
	if j.cfg.RefusedAudience != "" && hasAudience(t.claims["aud"], j.cfg.RefusedAudience) {
		return deny("audience of another purpose")
	}
	t.expires = time.Unix(exp, 0)
	return t, nil
}

// principal reads who a verified token names.
func (j *jwtAuth) principal(t verifiedToken) (server.Principal, error) {
	id, _ := t.claims[j.cfg.IDClaim].(string)
	account, _ := t.claims[j.cfg.AccountClaim].(string)
	if id == "" || account == "" {
		return server.Principal{}, fmt.Errorf("%w: no subject or account", ErrUnauthenticated)
	}
	display, _ := t.claims[j.cfg.DisplayClaim].(string)
	if !strings.HasPrefix(id, j.cfg.IDPrefix) {
		id = j.cfg.IDPrefix + id
	}
	if display == "" {
		display = id
	}
	var kept map[string]string
	for _, name := range j.cfg.LabelClaims {
		if v, ok := t.claims[name].(string); ok {
			if kept == nil {
				kept = make(map[string]string, len(j.cfg.LabelClaims))
			}
			kept[name] = v
		}
	}
	return server.Principal{ID: id, Account: account, Display: display, Claims: kept, ExpiresAt: t.expires}, nil
}

// verify checks the signature. The algorithm follows the key type; a token whose
// header names another algorithm is refused.
func verify(key any, alg string, signed, sig []byte) bool {
	sum := sha256.Sum256(signed)
	switch k := key.(type) {
	case []byte:
		if alg != "HS256" {
			return false
		}
		mac := hmac.New(sha256.New, k)
		mac.Write(signed)
		return hmac.Equal(mac.Sum(nil), sig)
	case *rsa.PublicKey:
		return alg == "RS256" && rsa.VerifyPKCS1v15(k, crypto.SHA256, sum[:], sig) == nil
	case *ecdsa.PublicKey:
		if alg != "ES256" || len(sig) != 64 || k.Curve.Params().BitSize != 256 {
			return false
		}
		r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
		return ecdsa.Verify(k, sum[:], r, s)
	}
	return false
}

func numeric(v any) (int64, bool) {
	f, ok := v.(float64)
	if !ok {
		return 0, false
	}
	return int64(f), true
}

func hasAudience(v any, want string) bool {
	switch a := v.(type) {
	case string:
		return a == want
	case []any:
		for _, x := range a {
			if s, ok := x.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

// jwks fetches and caches a JWKS. An unknown key id triggers one refresh, at
// most once a minute, so a key rotation is picked up without letting a stream of
// bad tokens turn into a stream of requests to the identity provider.
type jwks struct {
	url string
	hc  *http.Client
	now func() time.Time

	mu        sync.Mutex
	keys      map[string]any
	fetchedAt time.Time
}

const (
	jwksTTL        = 10 * time.Minute
	jwksMinRefetch = time.Minute
)

func (j *jwks) key(ctx context.Context, kid string) (any, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.now()
	stale := j.keys == nil || now.Sub(j.fetchedAt) > jwksTTL
	if k, ok := j.keys[kid]; ok && !stale {
		return k, nil
	}
	if j.keys == nil || now.Sub(j.fetchedAt) >= jwksMinRefetch {
		if err := j.fetch(ctx); err != nil {
			return nil, err
		}
		j.fetchedAt = now
	}
	if k, ok := j.keys[kid]; ok {
		return k, nil
	}
	return nil, ErrUnauthenticated
}

func (j *jwks) fetch(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.url, http.NoBody)
	if err != nil {
		return fmt.Errorf("auth: build JWKS request: %w", err)
	}
	resp, err := j.hc.Do(req)
	if err != nil {
		return fmt.Errorf("auth: fetch JWKS: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("auth: fetch JWKS: %s", resp.Status)
	}
	var doc struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return fmt.Errorf("auth: decode JWKS: %w", err)
	}
	keys := map[string]any{}
	for _, k := range doc.Keys {
		switch k.Kty {
		case "RSA":
			n, e := b64Int(k.N), b64Int(k.E)
			if n != nil && e != nil && e.IsInt64() {
				keys[k.Kid] = &rsa.PublicKey{N: n, E: int(e.Int64())}
			}
		case "EC":
			if k.Crv != "P-256" {
				continue
			}
			pub, err := p256Key(k.X, k.Y)
			if err != nil {
				continue
			}
			keys[k.Kid] = pub
		}
	}
	j.keys = keys
	return nil
}

// p256Key builds a P-256 public key from the base64url coordinates of a JWK. The
// point is checked to lie on the curve by ecdsa.ParseUncompressedPublicKey, which
// replaces the low-level Curve.IsOnCurve call that is deprecated.
func p256Key(xs, ys string) (*ecdsa.PublicKey, error) {
	x, err := b64(xs)
	if err != nil || len(x) > 32 {
		return nil, errors.New("invalid P-256 x coordinate")
	}
	y, err := b64(ys)
	if err != nil || len(y) > 32 {
		return nil, errors.New("invalid P-256 y coordinate")
	}
	point := make([]byte, 65)
	point[0] = 4 // uncompressed point: 0x04 || X || Y, each coordinate padded to 32 bytes
	copy(point[1+32-len(x):33], x)
	copy(point[33+32-len(y):], y)
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		return nil, fmt.Errorf("parse P-256 public key: %w", err)
	}
	return key, nil
}

func b64Int(s string) *big.Int {
	b, err := b64(s)
	if err != nil || len(b) == 0 {
		return nil
	}
	return new(big.Int).SetBytes(b)
}
