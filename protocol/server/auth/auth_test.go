// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
)

var secret = []byte("0123456789abcdef0123456789abcdef")

func enc(v any) string {
	b, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hs256(claims map[string]any) string {
	signed := enc(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + enc(claims)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func rs256(key *rsa.PrivateKey, kid string, claims map[string]any) string {
	signed := enc(map[string]string{"alg": "RS256", "kid": kid}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(signed))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func es256(key *ecdsa.PrivateKey, kid string, claims map[string]any) string {
	signed := enc(map[string]string{"alg": "ES256", "kid": kid}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(signed))
	r, s, _ := ecdsa.Sign(rand.Reader, key, sum[:])
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func good() map[string]any {
	return map[string]any{
		"sub": "u1", "account": "acct_1", "name": "Una", "iss": "https://idp", "aud": "robotelos",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}
}

func with(c map[string]any, kv ...any) map[string]any {
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == nil {
			delete(c, kv[i].(string))
		} else {
			c[kv[i].(string)] = kv[i+1]
		}
	}
	return c
}

func TestStaticAndChain(t *testing.T) {
	a := auth.Static(map[string]server.Principal{"tok": {ID: "par_a", Account: "x"}})
	if p, err := a.Authenticate(context.Background(), "tok"); err != nil || p.ID != "par_a" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []string{"", "nope"} {
		if _, err := a.Authenticate(context.Background(), bad); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	jwt, _ := auth.JWT(auth.JWTConfig{Secret: secret})
	chain := auth.Chain(a, jwt)
	if _, err := chain.Authenticate(context.Background(), "tok"); err != nil {
		t.Fatal(err)
	}
	if _, err := chain.Authenticate(context.Background(), hs256(good())); err != nil {
		t.Fatal(err)
	}
	if _, err := chain.Authenticate(context.Background(), "garbage"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatal(err)
	}
	// A provider that fails for another reason is not hidden behind a refusal.
	broken := auth.Func(func(context.Context, string) (server.Principal, error) {
		return server.Principal{}, errors.New("idp down")
	})
	if _, err := auth.Chain(a, broken).Authenticate(context.Background(), "x"); err == nil || errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("an outage must be reported, got %v", err)
	}
}

func TestBearer(t *testing.T) {
	for in, want := range map[string]string{"Bearer abc": "abc", "bearer abc": "abc", "Basic abc": "", "Bearer": "", "": ""} {
		if got := auth.Bearer(in); got != want {
			t.Errorf("Bearer(%q) = %q, want %q", in, got, want)
		}
	}
}

// The principal carries the token's expiry, so the server can end a connection that outlives it.
func TestJWTPrincipalCarriesTheTokenExpiry(t *testing.T) {
	j, err := auth.JWT(auth.JWTConfig{Secret: secret, Issuer: "https://idp", Audience: "robotelos"})
	if err != nil {
		t.Fatal(err)
	}
	claims := good()
	p, err := j.Authenticate(context.Background(), hs256(claims))
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(claims["exp"].(float64)); p.ExpiresAt.Unix() != want {
		t.Fatalf("ExpiresAt = %v, want unix %d", p.ExpiresAt, want)
	}
}

func TestJWTHS256(t *testing.T) {
	j, err := auth.JWT(auth.JWTConfig{Secret: secret, Issuer: "https://idp", Audience: "robotelos"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := j.Authenticate(context.Background(), hs256(good()))
	if err != nil || p.ID != "par_u1" || p.Account != "acct_1" || p.Display != "Una" {
		t.Fatalf("%+v %v", p, err)
	}
	// An id that already has the prefix is not prefixed twice.
	if p, _ := j.Authenticate(context.Background(), hs256(with(good(), "sub", "par_zed"))); p.ID != "par_zed" {
		t.Fatalf("id: %q", p.ID)
	}

	now := time.Now()
	for name, claims := range map[string]map[string]any{
		"expired":        with(good(), "exp", float64(now.Add(-time.Hour).Unix())),
		"no exp":         with(good(), "exp", nil),
		"not yet valid":  with(good(), "nbf", float64(now.Add(time.Hour).Unix())),
		"wrong issuer":   with(good(), "iss", "https://evil"),
		"wrong audience": with(good(), "aud", "other"),
		"no account":     with(good(), "account", nil),
		"no subject":     with(good(), "sub", nil),
	} {
		if _, err := j.Authenticate(context.Background(), hs256(claims)); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s must be refused, got %v", name, err)
		}
	}
	// An audience list works.
	if _, err := j.Authenticate(context.Background(), hs256(with(good(), "aud", []any{"x", "robotelos"}))); err != nil {
		t.Errorf("audience list: %v", err)
	}
	// Tampering with the payload breaks the signature.
	tok := hs256(good())
	parts := strings.Split(tok, ".")
	forged := parts[0] + "." + enc(with(good(), "account", "acct_other")) + "." + parts[2]
	if _, err := j.Authenticate(context.Background(), forged); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("a forged payload must be refused: %v", err)
	}
	// alg "none" and a wrong algorithm are refused.
	none := enc(map[string]string{"alg": "none"}) + "." + enc(good()) + "."
	if _, err := j.Authenticate(context.Background(), none); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("alg none must be refused: %v", err)
	}
	for _, bad := range []string{"", "a.b", "a.b.c.d", "!!.!!.!!"} {
		if _, err := j.Authenticate(context.Background(), bad); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestJWTConfigIsValidated(t *testing.T) {
	for name, cfg := range map[string]auth.JWTConfig{
		"no key":       {},
		"two keys":     {Secret: secret, JWKSURL: "http://x"},
		"short secret": {Secret: []byte("short")},
	} {
		if _, err := auth.JWT(cfg); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

// With a public key, a token cannot choose HS256 and use the key as the secret.
func TestJWTAlgorithmConfusionIsRefused(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	j, err := auth.JWT(auth.JWTConfig{PublicKey: &key.PublicKey})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := j.Authenticate(context.Background(), rs256(key, "", good())); err != nil {
		t.Fatalf("RS256 with the right key: %v", err)
	}
	if _, err := j.Authenticate(context.Background(), hs256(good())); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("an HS256 token against an RSA key must be refused: %v", err)
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := j.Authenticate(context.Background(), rs256(other, "", good())); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatal("a token signed by another key must be refused")
	}
}

func TestJWTES256(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	j, _ := auth.JWT(auth.JWTConfig{PublicKey: &key.PublicKey})
	if _, err := j.Authenticate(context.Background(), es256(key, "", good())); err != nil {
		t.Fatal(err)
	}
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if _, err := j.Authenticate(context.Background(), es256(other, "", good())); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatal("a token signed by another key must be refused")
	}
}

func jwkRSA(kid string, k *rsa.PublicKey) map[string]string {
	return map[string]string{
		"kty": "RSA", "kid": kid,
		"n": base64.RawURLEncoding.EncodeToString(k.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.E)).Bytes()),
	}
}

func TestJWKSFetchCacheAndRotation(t *testing.T) {
	k1, _ := rsa.GenerateKey(rand.Reader, 2048)
	k2, _ := rsa.GenerateKey(rand.Reader, 2048)
	var served atomic.Value
	served.Store([]map[string]string{jwkRSA("k1", &k1.PublicKey)})
	var fetches atomic.Int32
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": served.Load()})
	}))
	t.Cleanup(idp.Close)

	clock := time.Now()
	j, err := auth.JWT(auth.JWTConfig{JWKSURL: idp.URL, Now: func() time.Time { return clock }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for range 3 {
		if _, err := j.Authenticate(ctx, rs256(k1, "k1", with(good(), "exp", float64(clock.Add(time.Hour).Unix())))); err != nil {
			t.Fatal(err)
		}
	}
	if fetches.Load() != 1 {
		t.Fatalf("keys should be cached, fetched %d times", fetches.Load())
	}
	// An unknown key id within a minute does not cause a refetch storm.
	for range 5 {
		_, _ = j.Authenticate(ctx, rs256(k2, "k2", good()))
	}
	if fetches.Load() != 1 {
		t.Fatalf("a bad kid must not refetch within a minute, fetched %d", fetches.Load())
	}
	// After the key rotated, a minute later the new key is found.
	served.Store([]map[string]string{jwkRSA("k1", &k1.PublicKey), jwkRSA("k2", &k2.PublicKey)})
	clock = clock.Add(2 * time.Minute)
	if _, err := j.Authenticate(ctx, rs256(k2, "k2", with(good(), "exp", float64(clock.Add(time.Hour).Unix())))); err != nil {
		t.Fatalf("a rotated key should be picked up: %v", err)
	}
	if fetches.Load() != 2 {
		t.Fatalf("fetched %d times, want 2", fetches.Load())
	}
}

func TestJWKSOutageIsNotAnAuthenticationFailure(t *testing.T) {
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusServiceUnavailable) }))
	t.Cleanup(idp.Close)
	j, _ := auth.JWT(auth.JWTConfig{JWKSURL: idp.URL})
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	_, err := j.Authenticate(context.Background(), rs256(key, "k", good()))
	if err == nil || errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("an unreachable key server is an error of its own, got %v", err)
	}
}

func TestHTTPAdapter(t *testing.T) {
	f := auth.HTTP(auth.Static(map[string]server.Principal{"tok": {ID: "par_a", Account: "x"}}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	if _, ok := f(r); ok {
		t.Fatal("no header")
	}
	r.Header.Set("Authorization", "Bearer tok")
	if p, ok := f(r); !ok || p.ID != "par_a" {
		t.Fatal("valid token")
	}
}
