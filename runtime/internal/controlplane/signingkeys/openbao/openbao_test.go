// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package openbao_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/signingkeys"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/signingkeys/openbao"
)

// fakeBao is the part of the OpenBao Transit API the provider uses, as a real OpenBao answers it (probed against OpenBao 2.7.3):
// GET transit/keys/<key> lists the public key of every version, POST transit/sign/<key>/sha2-256 with the JWS marshaling returns
// "vault:v<n>:<base64url R||S>" and the version it used. The keys never leave it.
type fakeBao struct {
	mu       sync.Mutex
	token    string
	keys     []*ecdsa.PrivateKey // index 0 is version 1
	signs    int
	failSign int // HTTP status to answer signing with, 0 for none
	seen     []string
}

func newFake(t *testing.T) (*fakeBao, *httptest.Server) {
	t.Helper()
	f := &fakeBao{token: "s.test-token"}
	f.rotate(t)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeBao) rotate(t *testing.T) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.keys = append(f.keys, k)
	f.mu.Unlock()
}

func (f *fakeBao) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, r.Method+" "+r.URL.Path)
	if r.Header.Get("X-Vault-Token") != f.token {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"errors":["permission denied"]}`)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/transit/keys/robotelos-tokens":
		keys := map[string]any{}
		for i, k := range f.keys {
			der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
			keys[strconv.Itoa(i+1)] = map[string]any{"name": "P-256", "public_key": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"type": "ecdsa-p256", "latest_version": len(f.keys), "keys": keys, "supports_signing": true}})
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/transit/sign/robotelos-tokens"):
		f.signs++
		if f.failSign != 0 {
			w.WriteHeader(f.failSign)
			_, _ = io.WriteString(w, `{"errors":["boom with s.test-token inside"]}`)
			return
		}
		var req struct {
			Input         string `json:"input"`
			KeyVersion    int    `json:"key_version"`
			Marshaling    string `json:"marshaling_algorithm"`
			HashAlgorithm string `json:"hash_algorithm"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Marshaling != "jws" || (req.HashAlgorithm != "" && req.HashAlgorithm != "sha2-256") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		version := req.KeyVersion
		if version == 0 {
			version = len(f.keys)
		}
		input, _ := base64.StdEncoding.DecodeString(req.Input)
		sum := sha256.Sum256(input)
		rs, err := signRS(f.keys[version-1], sum[:])
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"key_version": version, "signature": fmt.Sprintf("vault:v%d:%s", version, base64.RawURLEncoding.EncodeToString(rs))}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func signRS(k *ecdsa.PrivateKey, digest []byte) ([]byte, error) {
	r, s, err := ecdsa.Sign(rand.Reader, k, digest)
	if err != nil {
		return nil, fmt.Errorf("sign: %w", err)
	}
	out := make([]byte, 64)
	r.FillBytes(out[:32])
	s.FillBytes(out[32:])
	return out, nil
}

func tokenFile(t *testing.T, value string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bao-token")
	if err := os.WriteFile(path, []byte(value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type claims struct {
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Subject  string `json:"sub"`
	Account  string `json:"account"`
	Issued   int64  `json:"iat"`
	Expires  int64  `json:"exp"`
}

func newClaims() claims {
	now := time.Now()
	return claims{Issuer: "robotelos-web", Audience: "robotelos-gateway", Subject: "par_user-1", Account: "acct-1", Issued: now.Unix(), Expires: now.Add(5 * time.Minute).Unix()}
}

func open(t *testing.T, srv *httptest.Server, f *fakeBao) *openbao.Signer {
	t.Helper()
	s, err := openbao.Open(t.Context(), openbao.Config{Addr: srv.URL, TokenFile: tokenFile(t, f.token), Key: "robotelos-tokens"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func gatewayAuth(t *testing.T, p signingkeys.Provider) auth.Authenticator {
	t.Helper()
	jwks := httptest.NewServer(p.Handler())
	t.Cleanup(jwks.Close)
	a, err := auth.JWT(auth.JWTConfig{JWKSURL: jwks.URL, Issuer: "robotelos-web", Audience: "robotelos-gateway"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestATokenSignedInOpenBaoIsVerifiedByTheGatewayWithOnlyThePublishedKeys(t *testing.T) {
	f, srv := newFake(t)
	s := open(t, srv, f)
	token, err := s.Sign(newClaims())
	if err != nil {
		t.Fatal(err)
	}
	p, err := gatewayAuth(t, s).Authenticate(t.Context(), token)
	if err != nil || p.ID != "par_user-1" || p.Account != "acct-1" {
		t.Fatalf("Authenticate = %+v, %v", p, err)
	}
	want, _ := signingkeys.PublicJWK(&f.keys[0].PublicKey)
	if s.KeyID() != want.KeyID {
		t.Fatalf("kid = %q, want the thumbprint %q: the same key has the same id whichever backend signs with it", s.KeyID(), want.KeyID)
	}
	if f.signs != 1 {
		t.Fatalf("signing calls = %d, want 1", f.signs)
	}
}

func TestTheTokenOfAnotherKeyIsRefused(t *testing.T) {
	f, srv := newFake(t)
	s := open(t, srv, f)
	otherF, otherSrv := newFake(t)
	other := open(t, otherSrv, otherF)
	foreign, _ := other.Sign(newClaims())
	if _, err := gatewayAuth(t, s).Authenticate(t.Context(), foreign); err == nil {
		t.Fatal("a token of a key that is not published was accepted")
	}
}

func TestRotationInOpenBaoIsPickedUpAndTheOldTokenStaysValid(t *testing.T) {
	f, srv := newFake(t)
	s := open(t, srv, f)
	old, _ := s.Sign(newClaims())
	oldKID := s.KeyID()

	f.rotate(t)
	// Until the provider looks again it keeps signing with the version it knows, which is still published.
	if still, _ := s.Sign(newClaims()); still == "" || s.KeyID() != oldKID {
		t.Fatalf("before Refresh the signing key changed to %q", s.KeyID())
	}
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.KeyID() == oldKID {
		t.Fatal("after Refresh the new version does not sign")
	}
	fresh, err := s.Sign(newClaims())
	if err != nil {
		t.Fatal(err)
	}
	a := gatewayAuth(t, s)
	for name, token := range map[string]string{"a token signed before the rotation": old, "a token of the new version": fresh} {
		if _, err := a.Authenticate(t.Context(), token); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	var set struct{ Keys []map[string]any }
	_ = json.Unmarshal(s.JWKS(), &set)
	if len(set.Keys) != 2 || set.Keys[0]["kid"] != s.KeyID() {
		t.Fatalf("JWKS keys = %v, want the signing version first and the older one second", set.Keys)
	}
	for _, k := range set.Keys {
		if _, leaked := k["d"]; leaked {
			t.Fatal("the JWKS carries a private key")
		}
	}
}

func TestTheBackendTokenIsReadFromAFileOnEveryCallAndNeverAppearsInAnError(t *testing.T) {
	f, srv := newFake(t)
	path := tokenFile(t, f.token)
	s, err := openbao.Open(t.Context(), openbao.Config{Addr: srv.URL, TokenFile: path, Key: "robotelos-tokens"})
	if err != nil {
		t.Fatal(err)
	}
	// The token is replaced (a renewed or rotated one): the next call uses it, no restart.
	f.mu.Lock()
	f.token = "s.rotated"
	f.mu.Unlock()
	if _, err := s.Sign(newClaims()); err == nil {
		t.Fatal("the old token was still accepted")
	}
	if err := os.WriteFile(path, []byte("s.rotated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sign(newClaims()); err != nil {
		t.Fatalf("after the token file was replaced: %v", err)
	}
	// A failure never repeats the token, even when the backend's own message does.
	f.mu.Lock()
	f.failSign = http.StatusInternalServerError
	f.mu.Unlock()
	_, err = s.Sign(newClaims())
	if err == nil || strings.Contains(err.Error(), "s.rotated") || strings.Contains(err.Error(), "s.test-token") {
		t.Fatalf("err = %v, want a failure that does not contain the token", err)
	}
}

func TestABackendFailureNeverProducesAToken(t *testing.T) {
	f, srv := newFake(t)
	s := open(t, srv, f)
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		f.mu.Lock()
		f.failSign = status
		f.mu.Unlock()
		if token, err := s.Sign(newClaims()); err == nil || token != "" {
			t.Errorf("status %d: Sign = %q, %v; want no token", status, token, err)
		}
	}
	srv.Close()
	if token, err := s.Sign(newClaims()); err == nil || token != "" {
		t.Errorf("an unreachable backend: Sign = %q, %v; want no token", token, err)
	}
}

func TestOpenRefusesWhatCannotWork(t *testing.T) {
	f, srv := newFake(t)
	good := openbao.Config{Addr: srv.URL, TokenFile: tokenFile(t, f.token), Key: "robotelos-tokens"}
	for name, mutate := range map[string]func(*openbao.Config){
		"no address":                 func(c *openbao.Config) { c.Addr = "" },
		"no token file":              func(c *openbao.Config) { c.TokenFile = "" },
		"an unreadable token file":   func(c *openbao.Config) { c.TokenFile = filepath.Join(t.TempDir(), "none") },
		"no key name":                func(c *openbao.Config) { c.Key = "" },
		"a key that does not exist":  func(c *openbao.Config) { c.Key = "other" },
		"a cleartext remote address": func(c *openbao.Config) { c.Addr = "http://bao.example.com:8200" },
		"a wrong token":              func(c *openbao.Config) { c.TokenFile = tokenFile(t, "nope") },
	} {
		c := good
		mutate(&c)
		if _, err := openbao.Open(t.Context(), c); err == nil {
			t.Errorf("%s: Open succeeded", name)
		}
	}
}

// A backend (or anything in front of it) that answers with a redirect must not receive the token: Go forwards custom headers,
// X-Vault-Token among them, to the target of a redirect, and the target can be another host or plain http.
func TestTheBackendTokenIsNeverSentToTheTargetOfARedirect(t *testing.T) {
	var leaked []string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = append(leaked, r.Header.Get("X-Vault-Token"))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirector.Close)
	_, err := openbao.Open(t.Context(), openbao.Config{Addr: redirector.URL, TokenFile: tokenFile(t, "s.secret"), Key: "robotelos-tokens"})
	if err == nil {
		t.Fatal("Open followed a redirect and succeeded")
	}
	if len(leaked) != 0 {
		t.Fatalf("the redirect target received %d request(s) with the token %v", len(leaked), leaked)
	}
	// The same when the caller supplies its own HTTP client: redirects are refused whatever the client was set up to do.
	_, err = openbao.Open(t.Context(), openbao.Config{Addr: redirector.URL, TokenFile: tokenFile(t, "s.secret"), Key: "robotelos-tokens", HTTP: &http.Client{Timeout: time.Second}})
	if err == nil || len(leaked) != 0 {
		t.Fatalf("with a caller's client: err %v, leaked %v", err, leaked)
	}
}

// A version of the key that was compromised, or that every token it signed has outlived, must stop being trusted without
// deleting it in OpenBao: the minimum version says from which version on keys are published and accepted.
func TestVersionsBelowTheMinimumAreNoLongerPublishedOrAccepted(t *testing.T) {
	f, srv := newFake(t)
	oldToken, err := open(t, srv, f).Sign(newClaims())
	if err != nil {
		t.Fatal(err)
	}
	f.rotate(t)
	f.rotate(t) // three versions now
	s, err := openbao.Open(t.Context(), openbao.Config{Addr: srv.URL, TokenFile: tokenFile(t, f.token), Key: "robotelos-tokens", MinVersion: 2})
	if err != nil {
		t.Fatal(err)
	}
	var set struct{ Keys []map[string]any }
	_ = json.Unmarshal(s.JWKS(), &set)
	if len(set.Keys) != 2 {
		t.Fatalf("published keys = %d, want versions 2 and 3 only", len(set.Keys))
	}
	if _, err := gatewayAuth(t, s).Authenticate(t.Context(), oldToken); err == nil {
		t.Fatal("a token of a version below the minimum was accepted")
	}
	fresh, _ := s.Sign(newClaims())
	if _, err := gatewayAuth(t, s).Authenticate(t.Context(), fresh); err != nil {
		t.Fatalf("a token of the current version: %v", err)
	}
	// A minimum above the newest version would leave nothing to sign with: refused, so a typo cannot stop all tokens silently.
	if _, err := openbao.Open(t.Context(), openbao.Config{Addr: srv.URL, TokenFile: tokenFile(t, f.token), Key: "robotelos-tokens", MinVersion: 9}); err == nil {
		t.Fatal("a minimum above the newest version was accepted")
	}
	if _, err := openbao.Open(t.Context(), openbao.Config{Addr: srv.URL, TokenFile: tokenFile(t, f.token), Key: "robotelos-tokens", MinVersion: -1}); err == nil {
		t.Fatal("a negative minimum was accepted")
	}
}
