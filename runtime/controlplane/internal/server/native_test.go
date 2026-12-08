// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeAPIIsDisabledByDefault(t *testing.T) {
	cfg, err := loadNativeConfig(env(nil))
	if err != nil || cfg.enabled() {
		t.Fatalf("cfg = %+v, err = %v; want disabled", cfg, err)
	}
}

func TestNativeAPIAcceptsLoopbackWithoutTLS(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8787", "localhost:8787", "[::1]:8787"} {
		cfg, err := loadNativeConfig(env(map[string]string{"ROBOTELOS_API_GRPC_ADDR": address, "ROBOTELOS_API_OIDC_AUDIENCE": "robotelos-api"}))
		if err != nil || !cfg.enabled() || cfg.audience != "robotelos-api" || cfg.tlsEnabled() {
			t.Errorf("%s: cfg = %+v, err = %v", address, cfg, err)
		}
	}
}

func TestNativeAPIRefusesBearerTokensOverCleartextOffLoopback(t *testing.T) {
	for _, address := range []string{":8787", "0.0.0.0:8787", "10.0.0.5:8787", "robotelos.example.com:8787"} {
		_, err := loadNativeConfig(env(map[string]string{"ROBOTELOS_API_GRPC_ADDR": address, "ROBOTELOS_API_OIDC_AUDIENCE": "robotelos-api"}))
		if err == nil || !strings.Contains(err.Error(), "TLS") {
			t.Errorf("%s: err = %v, want a TLS requirement", address, err)
		}
	}
	cfg, err := loadNativeConfig(env(map[string]string{
		"ROBOTELOS_API_GRPC_ADDR": ":8787", "ROBOTELOS_API_OIDC_AUDIENCE": "robotelos-api",
		"ROBOTELOS_API_GRPC_TLS_CERT_FILE": "cert.pem", "ROBOTELOS_API_GRPC_TLS_KEY_FILE": "key.pem",
	}))
	if err != nil || !cfg.tlsEnabled() {
		t.Fatalf("with TLS: cfg = %+v, err = %v", cfg, err)
	}
}

func TestNativeAPIValidatesTheRest(t *testing.T) {
	tests := map[string]map[string]string{
		"no audience":              {"ROBOTELOS_API_GRPC_ADDR": "127.0.0.1:8787"},
		"bad address":              {"ROBOTELOS_API_GRPC_ADDR": "not-an-address", "ROBOTELOS_API_OIDC_AUDIENCE": "a"},
		"cert without key":         {"ROBOTELOS_API_GRPC_ADDR": "127.0.0.1:8787", "ROBOTELOS_API_OIDC_AUDIENCE": "a", "ROBOTELOS_API_GRPC_TLS_CERT_FILE": "cert.pem"},
		"key without cert":         {"ROBOTELOS_API_GRPC_ADDR": "127.0.0.1:8787", "ROBOTELOS_API_OIDC_AUDIENCE": "a", "ROBOTELOS_API_GRPC_TLS_KEY_FILE": "key.pem"},
		"settings without address": {"ROBOTELOS_API_OIDC_AUDIENCE": "a"},
	}
	for name, values := range tests {
		if _, err := loadNativeConfig(env(values)); err == nil {
			t.Errorf("%s: accepted an invalid configuration", name)
		}
	}
}

func TestTheEnginesDelegationKeyIsOptionalAndMustBeAnEd25519PublicKey(t *testing.T) {
	base := map[string]string{"ROBOTELOS_API_GRPC_ADDR": "127.0.0.1:8787", "ROBOTELOS_API_OIDC_AUDIENCE": "robotelos-api"}
	cfg, err := loadNativeConfig(env(base))
	if err != nil || len(cfg.delegationKey) != 0 {
		t.Fatalf("no key: cfg = %+v, err = %v; want delegation off", cfg, err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	with := map[string]string{"ROBOTELOS_API_DELEGATION_PUBLIC_KEY": base64.StdEncoding.EncodeToString(pub)}
	maps.Copy(with, base)
	cfg, err = loadNativeConfig(env(with))
	if err != nil || !cfg.delegationKey.Equal(pub) {
		t.Fatalf("with a key: cfg = %+v, err = %v", cfg, err)
	}
	for name, bad := range map[string]string{"not base64": "%%%", "too short": base64.StdEncoding.EncodeToString(pub[:16]), "a private-key length": base64.StdEncoding.EncodeToString(make([]byte, 64))} {
		with := map[string]string{"ROBOTELOS_API_DELEGATION_PUBLIC_KEY": bad}
		maps.Copy(with, base)
		if _, err := loadNativeConfig(env(with)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_API_DELEGATION_PUBLIC_KEY") {
			t.Errorf("%s: err = %v, want the setting named", name, err)
		}
	}
	// A key without the native API is a mistake worth naming, not a silent no-op.
	if _, err := loadNativeConfig(env(map[string]string{"ROBOTELOS_API_DELEGATION_PUBLIC_KEY": base64.StdEncoding.EncodeToString(pub)})); err == nil {
		t.Error("a delegation key without the native API was accepted")
	}
}

func writeKeysFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine-keys.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Several engines, each with its own key and the accounts it may serve: a key that leaks acts only inside its accounts.
func TestTheEngineKeysCanBeRegisteredPerEngineWithTheirAccounts(t *testing.T) {
	pubA, _, _ := ed25519.GenerateKey(rand.Reader)
	pubB, _, _ := ed25519.GenerateKey(rand.Reader)
	b64 := base64.StdEncoding.EncodeToString
	base := map[string]string{"ROBOTELOS_API_GRPC_ADDR": "127.0.0.1:8787", "ROBOTELOS_API_OIDC_AUDIENCE": "robotelos-api"}
	body := `{"keys":[{"id":"engine-a","public_key":"` + b64(pubA) + `","accounts":["acct-1"]},{"id":"engine-b","public_key":"` + b64(pubB) + `","accounts":["acct-2","acct-3"]}]}`
	with := map[string]string{"ROBOTELOS_API_DELEGATION_KEYS_FILE": writeKeysFile(t, body)}
	maps.Copy(with, base)
	cfg, err := loadNativeConfig(env(with))
	if err != nil || len(cfg.delegationRing) != 2 || cfg.delegationRing[1].ID != "engine-b" || len(cfg.delegationRing[1].Accounts) != 2 {
		t.Fatalf("cfg = %+v, %v", cfg.delegationRing, err)
	}
	for name, settings := range map[string]map[string]string{
		"both a single key and a registry": {"ROBOTELOS_API_DELEGATION_KEYS_FILE": writeKeysFile(t, body), "ROBOTELOS_API_DELEGATION_PUBLIC_KEY": b64(pubA)},
		"a missing file":                   {"ROBOTELOS_API_DELEGATION_KEYS_FILE": filepath.Join(t.TempDir(), "none.json")},
		"not json":                         {"ROBOTELOS_API_DELEGATION_KEYS_FILE": writeKeysFile(t, "nope")},
		"a key with no account":            {"ROBOTELOS_API_DELEGATION_KEYS_FILE": writeKeysFile(t, `{"keys":[{"id":"k","public_key":"`+b64(pubA)+`","accounts":[]}]}`)},
		"a key that is not a public key":   {"ROBOTELOS_API_DELEGATION_KEYS_FILE": writeKeysFile(t, `{"keys":[{"id":"k","public_key":"c2hvcnQ=","accounts":["a"]}]}`)},
		"unknown fields are not ignored":   {"ROBOTELOS_API_DELEGATION_KEYS_FILE": writeKeysFile(t, `{"keys":[{"id":"k","public_key":"`+b64(pubA)+`","accounts":["a"],"all_accounts":true}]}`)},
		"no keys at all":                   {"ROBOTELOS_API_DELEGATION_KEYS_FILE": writeKeysFile(t, `{"keys":[]}`)},
	} {
		in := map[string]string{}
		maps.Copy(in, base)
		maps.Copy(in, settings)
		if _, err := loadNativeConfig(env(in)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_API_DELEGATION") {
			t.Errorf("%s: err = %v, want the setting named", name, err)
		}
	}
}
