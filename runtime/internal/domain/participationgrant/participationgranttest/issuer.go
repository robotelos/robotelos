// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package participationgranttest signs participation grants with keys of its own and publishes them as a JWKS, for tests.
// Only _test.go files may import it (internal/architecture).
package participationgranttest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/domain/participationgrant"
)

type key struct {
	id   string
	priv *ecdsa.PrivateKey
}

// Issuer signs grants and serves the public keys. It is safe for concurrent use.
type Issuer struct {
	tb  testing.TB
	srv *httptest.Server

	mu   sync.Mutex
	keys []key // the last one signs
	made int
}

// New returns an issuer with one key. Its key server closes at the end of the test.
func New(tb testing.TB) *Issuer {
	tb.Helper()
	i := &Issuer{tb: tb}
	i.Rotate()
	i.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(i.JWKS())
	}))
	tb.Cleanup(i.srv.Close)
	return i
}

// URL is the address of the JWKS.
func (i *Issuer) URL() string { return i.srv.URL }

// Rotate signs with a new key from now on. The earlier keys stay published.
func (i *Issuer) Rotate() {
	i.tb.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		i.tb.Fatal(err)
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.made++
	// The part of its own keeps the key IDs of two issuers apart.
	i.keys = append(i.keys, key{id: uuid.NewString() + "-" + strconv.Itoa(i.made), priv: priv})
}

// Retire takes every key but the signing one out of the published set.
func (i *Issuer) Retire() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.keys = i.keys[len(i.keys)-1:]
}

// Key returns the signing key and its ID, for a test that forges a token.
func (i *Issuer) Key() (string, *ecdsa.PrivateKey) {
	i.mu.Lock()
	defer i.mu.Unlock()
	k := i.keys[len(i.keys)-1]
	return k.id, k.priv
}

// JWKS is the published key set.
func (i *Issuer) JWKS() []byte {
	i.mu.Lock()
	defer i.mu.Unlock()
	var set jose.JSONWebKeySet
	for _, k := range i.keys {
		set.Keys = append(set.Keys, jose.JSONWebKey{Key: &k.priv.PublicKey, KeyID: k.id, Algorithm: string(jose.ES256), Use: "sig"})
	}
	b, err := json.Marshal(set)
	if err != nil {
		i.tb.Error(err)
	}
	return b
}

// Sign signs the claims as a participation grant.
func (i *Issuer) Sign(claims any) string {
	i.tb.Helper()
	return i.SignTyped(participationgrant.TokenType, claims)
}

// SignTyped signs the claims with this typ header; an empty one leaves the header out.
func (i *Issuer) SignTyped(typ string, claims any) string {
	i.tb.Helper()
	id, priv := i.Key()
	opts := &jose.SignerOptions{}
	if typ != "" {
		opts.WithType(jose.ContentType(typ))
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: priv, KeyID: id}}, opts)
	if err != nil {
		i.tb.Fatal(err)
	}
	token, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		i.tb.Fatal(err)
	}
	return token
}

// InviteClaims are the claims of a valid invite grant that was signed at now: 5 minutes to use it, and 30 minutes to stay.
func InviteClaims(installation, issuer string, now time.Time) map[string]any {
	const principal = "person-one"
	return map[string]any{
		"iss": issuer, "aud": participationgrant.Audience(installation), "jti": uuid.NewString(),
		"iat": now.Unix(), "exp": now.Add(participationgrant.MaxLifetime).Unix(),
		"sub": principal, "purpose": string(participationgrant.Invite), "account": uuid.NewString(),
		"principal": principal, "other": "person-two", "call": "call-" + uuid.NewString(), "generation": 1,
		"activation": uuid.NewString(), "agent": "agent-one", "audience": "both people", "consent_revision": 2,
		"stay_until": now.Add(30 * time.Minute).Unix(),
	}
}

// DismissClaims are the claims of a dismiss grant of holder for the activation of invite, with a new grant ID.
func DismissClaims(invite map[string]any, holder string) map[string]any {
	c := map[string]any{"jti": uuid.NewString(), "sub": holder, "purpose": string(participationgrant.Dismiss)}
	for _, name := range []string{"iss", "aud", "iat", "exp", "account", "principal", "other", "call", "generation", "activation"} {
		c[name] = invite[name]
	}
	return c
}
