// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pemFile(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	path := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheSigningKeyIsOptionalAndTheSharedSecretStillWorksWithoutIt(t *testing.T) {
	ring, err := loadTokenSigner(env(nil))
	if err != nil || ring != nil {
		t.Fatalf("no setting = %v, %v; want no signer and no error", ring, err)
	}
}

func TestTheSigningKeyFileAndItsRetiredKeysAreLoadedAndPublished(t *testing.T) {
	current, retired := pemFile(t), pemFile(t)
	ring, err := loadTokenSigner(env(map[string]string{
		"ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE":          current,
		"ROBOTELOS_WEB_PROTOCOL_JWT_RETIRED_KEY_FILES": retired + " ," + pemFile(t),
	}))
	if err != nil || ring == nil {
		t.Fatalf("loadTokenSigner = %v, %v", ring, err)
	}
	var set struct{ Keys []map[string]any }
	if err := json.Unmarshal(ring.JWKS(), &set); err != nil || len(set.Keys) != 3 {
		t.Fatalf("published keys = %v, %v; want the signing key and two retired", set.Keys, err)
	}
}

func TestABadSigningKeySettingIsRefusedAtStartupAndNamed(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.pem")
	_ = os.WriteFile(bad, []byte("nope"), 0o600)
	for name, settings := range map[string]map[string]string{
		"an unreadable key file":     {"ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE": filepath.Join(t.TempDir(), "missing.pem")},
		"a key file that is not PEM": {"ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE": bad},
		"retired keys without a key": {"ROBOTELOS_WEB_PROTOCOL_JWT_RETIRED_KEY_FILES": pemFile(t)},
		"a bad retired key":          {"ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE": pemFile(t), "ROBOTELOS_WEB_PROTOCOL_JWT_RETIRED_KEY_FILES": bad},
	} {
		if _, err := loadTokenSigner(env(settings)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_WEB_PROTOCOL_JWT") {
			t.Errorf("%s: err = %v, want the setting named", name, err)
		}
	}
}

func TestANilSignerIsNotAnInterfaceThatLooksConfigured(t *testing.T) {
	if (accountsConfig{}).conversationSigner() != nil {
		t.Fatal("a missing ring became a non-nil signer: the issuer would believe it is configured and fail at the first token")
	}
}

// A tiny OpenBao: it answers only the key read the provider makes at start-up.
func tinyBao(t *testing.T) *httptest.Server {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "s.ok" || r.URL.Path != "/v1/transit/keys/robotelos-tokens" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"type": "ecdsa-p256", "supports_signing": true,
			"keys": map[string]any{"1": map[string]any{"public_key": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}},
		}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTheSigningKeyCanLiveInOpenBaoAndOnlyOneBackendIsChosen(t *testing.T) {
	srv := tinyBao(t)
	tokenPath := filepath.Join(t.TempDir(), "bao-token")
	_ = os.WriteFile(tokenPath, []byte("s.ok\n"), 0o600)
	good := map[string]string{
		"ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_ADDR": srv.URL, "ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_TOKEN_FILE": tokenPath,
		"ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_KEY": "robotelos-tokens",
	}
	provider, err := loadTokenSigner(env(good))
	if err != nil || provider == nil {
		t.Fatalf("loadTokenSigner = %v, %v", provider, err)
	}
	var set struct{ Keys []map[string]any }
	if err := json.Unmarshal(provider.JWKS(), &set); err != nil || len(set.Keys) != 1 {
		t.Fatalf("published keys = %v, %v", set.Keys, err)
	}

	both := map[string]string{"ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE": pemFile(t)}
	maps.Copy(both, good)
	partial := map[string]string{"ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_ADDR": srv.URL}
	wrongToken := map[string]string{
		"ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_ADDR": srv.URL, "ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_KEY": "robotelos-tokens",
		"ROBOTELOS_WEB_PROTOCOL_JWT_OPENBAO_TOKEN_FILE": func() string {
			p := filepath.Join(t.TempDir(), "t")
			_ = os.WriteFile(p, []byte("nope"), 0o600)
			return p
		}(),
	}
	for name, settings := range map[string]map[string]string{"a file key and OpenBao together": both, "only part of the OpenBao settings": partial, "a token OpenBao refuses": wrongToken} {
		if _, err := loadTokenSigner(env(settings)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_WEB_PROTOCOL_JWT") {
			t.Errorf("%s: err = %v, want the settings named", name, err)
		}
	}
}

// The issuer the deployment configured reaches the API token issuer and verifier, not only the conversation issuer.
func TestTheAPITokenSharesTheConfiguredIssuerOfTheConversationToken(t *testing.T) {
	if opts := (accountsConfig{}).apiAccessOptions(); len(opts) != 0 {
		t.Fatalf("no configured issuer = %d options, want none: the default applies", len(opts))
	}
	cfg := accountsConfig{protocolJWTIssuer: "https://robotelos.example.com"}
	if opts := cfg.apiAccessOptions(); len(opts) != 1 {
		t.Fatalf("a configured issuer = %d options, want 1", len(opts))
	}
}
