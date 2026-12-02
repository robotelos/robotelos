// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package signingkeys_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/signingkeys"
)

type claims struct {
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Subject  string `json:"sub"`
	Account  string `json:"account"`
	Name     string `json:"name"`
	Issued   int64  `json:"iat"`
	Expires  int64  `json:"exp"`
}

func newClaims() claims {
	now := time.Now()
	return claims{
		Issuer: "robotelos-web", Audience: "robotelos-gateway", Subject: "par_user-1", Account: "acct-1", Name: "Ada",
		Issued: now.Unix(), Expires: now.Add(5 * time.Minute).Unix(),
	}
}

func generate(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func writePEM(t *testing.T, key any) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// gatewayAuth is the gateway's own JWT authenticator, pointed at the JWKS a control plane publishes: the verifier of
// production, with nothing but the public keys.
func gatewayAuth(t *testing.T, ring *signingkeys.Ring) auth.Authenticator {
	t.Helper()
	srv := httptest.NewServer(ring.Handler())
	t.Cleanup(srv.Close)
	a, err := auth.JWT(auth.JWTConfig{JWKSURL: srv.URL, Issuer: "robotelos-web", Audience: "robotelos-gateway"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestTheGatewayVerifiesAControlPlaneTokenWithOnlyThePublishedKeys(t *testing.T) {
	ring, err := signingkeys.New(generate(t))
	if err != nil {
		t.Fatal(err)
	}
	token, err := ring.Sign(newClaims())
	if err != nil {
		t.Fatal(err)
	}
	p, err := gatewayAuth(t, ring).Authenticate(t.Context(), token)
	if err != nil || p.ID != "par_user-1" || p.Account != "acct-1" {
		t.Fatalf("Authenticate = %+v, %v; want the participant and account of the token", p, err)
	}
}

func TestATokenOfAnotherKeyOrATamperedOneIsRefused(t *testing.T) {
	ring, _ := signingkeys.New(generate(t))
	other, _ := signingkeys.New(generate(t))
	foreign, _ := other.Sign(newClaims())
	a := gatewayAuth(t, ring)
	if _, err := a.Authenticate(t.Context(), foreign); err == nil {
		t.Fatal("a token of a key that is not published was accepted")
	}
	good, _ := ring.Sign(newClaims())
	parts := strings.Split(good, ".")
	parts[1] = parts[1][:len(parts[1])-2] + "AA"
	if _, err := a.Authenticate(t.Context(), strings.Join(parts, ".")); err == nil {
		t.Fatal("a tampered token was accepted")
	}
}

func TestTheKeyIdIsTheThumbprintOfThePublicKeyAndNeverRevealsAPrivateKey(t *testing.T) {
	key := generate(t)
	ring, _ := signingkeys.New(key)
	again, _ := signingkeys.New(key)
	if ring.KeyID() == "" || ring.KeyID() != again.KeyID() {
		t.Fatalf("kid %q and %q: the same key must have the same kid", ring.KeyID(), again.KeyID())
	}
	other, _ := signingkeys.New(generate(t))
	if other.KeyID() == ring.KeyID() {
		t.Fatal("two keys share a kid")
	}
	var set struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(ring.JWKS(), &set); err != nil || len(set.Keys) != 1 {
		t.Fatalf("JWKS = %s, %v", ring.JWKS(), err)
	}
	k := set.Keys[0]
	if k["kty"] != "EC" || k["crv"] != "P-256" || k["alg"] != "ES256" || k["use"] != "sig" || k["kid"] != ring.KeyID() {
		t.Fatalf("key = %v", k)
	}
	if _, leaked := k["d"]; leaked {
		t.Fatal("the JWKS carries the private key")
	}
}

func TestRotationKeepsTokensOfTheRetiredKeyValidUntilItIsDropped(t *testing.T) {
	oldKey, newKey := generate(t), generate(t)
	oldRing, _ := signingkeys.New(oldKey)
	token, _ := oldRing.Sign(newClaims())

	// Rotated: the new key signs, the old public key is still published.
	rotated, err := signingkeys.New(newKey, signingkeys.WithRetired(&oldKey.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gatewayAuth(t, rotated).Authenticate(t.Context(), token); err != nil {
		t.Fatalf("a token signed before the rotation = %v, want valid while the old key is published", err)
	}
	fresh, _ := rotated.Sign(newClaims())
	if _, err := gatewayAuth(t, rotated).Authenticate(t.Context(), fresh); err != nil {
		t.Fatalf("a token of the new key: %v", err)
	}
	var set struct{ Keys []map[string]any }
	_ = json.Unmarshal(rotated.JWKS(), &set)
	if len(set.Keys) != 2 || set.Keys[0]["kid"] != rotated.KeyID() {
		t.Fatalf("JWKS keys = %v, want the signing key first and the retired one second", set.Keys)
	}

	// Dropped: the old token is refused.
	dropped, _ := signingkeys.New(newKey)
	if _, err := gatewayAuth(t, dropped).Authenticate(t.Context(), token); err == nil {
		t.Fatal("a token of a dropped key was accepted")
	}
}

func TestTheJWKSEndpointIsPublicReadOnlyAndCacheable(t *testing.T) {
	ring, _ := signingkeys.New(generate(t))
	h := ring.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/.well-known/jwks.json", http.NoBody))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "max-age=") {
		t.Fatalf("GET = %d %v", rec.Code, rec.Header())
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, "/.well-known/jwks.json", http.NoBody))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s = %d, want 405", method, rec.Code)
		}
	}
}

func TestOnlyAP256KeyCanSign(t *testing.T) {
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	_, edKey, _ := ed25519.GenerateKey(rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	for name, key := range map[string]any{"rsa": rsaKey, "ed25519": edKey, "p384": p384, "nil": nil} {
		if _, err := signingkeys.New(key); err == nil {
			t.Errorf("%s was accepted as a signing key", name)
		}
	}
}

func TestTheRingIsLoadedFromPEMFilesAndRefusesWhatItCannotUse(t *testing.T) {
	current, old := generate(t), generate(t)
	ring, err := signingkeys.Load(writePEM(t, current), writePEM(t, old))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := signingkeys.New(current)
	if ring.KeyID() != want.KeyID() {
		t.Fatal("the first file must be the signing key")
	}
	var set struct{ Keys []map[string]any }
	_ = json.Unmarshal(ring.JWKS(), &set)
	if len(set.Keys) != 2 {
		t.Fatalf("keys = %d, want the signing key and one retired", len(set.Keys))
	}

	garbage := filepath.Join(t.TempDir(), "x.pem")
	_ = os.WriteFile(garbage, []byte("not a pem"), 0o600)
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	for name, path := range map[string]string{"missing": filepath.Join(t.TempDir(), "none.pem"), "garbage": garbage, "an RSA key": writePEM(t, rsaKey)} {
		if _, err := signingkeys.Load(path); err == nil {
			t.Errorf("%s was loaded", name)
		}
	}
	if _, err := signingkeys.Load(writePEM(t, current), writePEM(t, current)); err == nil {
		t.Error("the signing key was accepted as its own retired key")
	}
	if _, err := signingkeys.Load(); err == nil {
		t.Error("a ring without a signing key was loaded")
	}
}
