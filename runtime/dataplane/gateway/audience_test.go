// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	gatewayFleet = "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f"
	otherFleet   = "0b7e3c1a-9f2d-4e8b-8c6a-5d4e3f2a1b0c"
	testSecret   = "0123456789abcdef0123456789abcdef"
)

func b64(v any) string {
	raw, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func claimsFor(audience string) map[string]any {
	return map[string]any{
		"iss": "robotelos-web", "aud": audience, "sub": "par_1", "account": "acct_1",
		"exp": time.Now().Add(time.Hour).Unix(),
	}
}

func signHS256(claims map[string]any) string {
	signed := b64(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + b64(claims)
	mac := hmac.New(sha256.New, []byte(testSecret))
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func signRS256(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	signed := b64(map[string]string{"alg": "RS256", "kid": "k1"}) + "." + b64(claims)
	sum := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// authModes are the two ways a gateway verifies a token: a shared secret, and the issuer's published keys.
func authModes(t *testing.T) map[string]struct {
	config func(environment, fleet string) Config
	sign   func(claims map[string]any) string
} {
	t.Helper()
	dir := t.TempDir()
	secretFile := filepath.Join(dir, "secret")
	if err := os.WriteFile(secretFile, []byte(testSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(jwks.Close)
	return map[string]struct {
		config func(environment, fleet string) Config
		sign   func(claims map[string]any) string
	}{
		"HS256": {
			config: func(environment, fleet string) Config {
				return Config{JWTSecretFile: secretFile, JWTIssuer: "robotelos-web", JWTAudience: "robotelos-gateway", Environment: environment, FleetID: fleet, JWTLabelClaims: []string{"tier"}}
			},
			sign: signHS256,
		},
		"JWKS": {
			config: func(environment, fleet string) Config {
				return Config{JWTJWKSURL: jwks.URL, JWTIssuer: "robotelos-web", JWTAudience: "robotelos-gateway", Environment: environment, FleetID: fleet, JWTLabelClaims: []string{"tier"}}
			},
			sign: func(claims map[string]any) string { return signRS256(t, key, claims) },
		},
	}
}

// A gateway accepts only a token whose audience names its own environment and fleet, in Authorization and in
// X-Auth-Identity alike.
func TestTheGatewayAcceptsOnlyTokensForItsEnvironmentAndFleet(t *testing.T) {
	for mode, m := range authModes(t) {
		t.Run(mode, func(t *testing.T) {
			cfg := m.config("dev", gatewayFleet)
			authenticator, err := cfg.Authenticator()
			if err != nil {
				t.Fatal(err)
			}
			identity, err := cfg.IdentityAuthenticator()
			if err != nil || identity == nil {
				t.Fatalf("identity authenticator: %v, %v", identity, err)
			}
			for audience, accepted := range map[string]bool{
				"robotelos-gateway:dev:" + gatewayFleet:  true,
				"robotelos-gateway":                      false,
				"robotelos-gateway:stg:" + gatewayFleet:  false,
				"robotelos-gateway:prod:" + gatewayFleet: false,
				"robotelos-gateway:dev:" + otherFleet:    false,
			} {
				token := m.sign(claimsFor(audience))
				if _, err := authenticator.Authenticate(t.Context(), token); (err == nil) != accepted {
					t.Errorf("Authorization with audience %q: err = %v, want accepted = %v", audience, err, accepted)
				}
				if _, err := identity.Authenticate(t.Context(), token); (err == nil) != accepted {
					t.Errorf("X-Auth-Identity with audience %q: err = %v, want accepted = %v", audience, err, accepted)
				}
			}
		})
	}
}

// A gateway built without an environment or a fleet does not fall back to the bare audience.
func TestTheJWTVerifierNeedsAnEnvironmentAndAFleet(t *testing.T) {
	for mode, m := range authModes(t) {
		for name, cfg := range map[string]Config{
			"no environment":    m.config("", gatewayFleet),
			"local":             m.config("local", gatewayFleet),
			"no fleet":          m.config("dev", ""),
			"fleet not an id":   m.config("dev", "nonprod-1"),
			"fleet with spaces": m.config("dev", " "+gatewayFleet),
		} {
			if _, err := cfg.Authenticator(); err == nil {
				t.Errorf("%s, %s: Authenticator built", mode, name)
			}
			if _, err := cfg.IdentityAuthenticator(); err == nil {
				t.Errorf("%s, %s: IdentityAuthenticator built", mode, name)
			}
		}
	}
}

func jwtEnv(extra map[string]string) map[string]string {
	m := valid()
	delete(m, "ROBOTELOS_GATEWAY_TOKENS_FILE")
	m["ROBOTELOS_GATEWAY_JWT_JWKS_URL"] = "https://cp.example.com/.well-known/jwks.json"
	m["ROBOTELOS_GATEWAY_JWT_ISSUER"] = "robotelos-web"
	m["ROBOTELOS_GATEWAY_JWT_AUDIENCE"] = "robotelos-gateway"
	m["ROBOTELOS_GATEWAY_ENVIRONMENT"] = "dev"
	m["ROBOTELOS_GATEWAY_FLEET_ID"] = gatewayFleet
	for k, v := range extra {
		if v == "-" {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	return m
}

func TestAGatewayWithJWTSignInNeedsItsEnvironmentAndFleet(t *testing.T) {
	cfg, err := LoadConfig(env(jwtEnv(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FleetID != gatewayFleet || cfg.Environment != "dev" {
		t.Fatalf("fleet %q, environment %q", cfg.FleetID, cfg.Environment)
	}
	upper, err := LoadConfig(env(jwtEnv(map[string]string{"ROBOTELOS_GATEWAY_FLEET_ID": strings.ToUpper(gatewayFleet)})))
	if err != nil || upper.FleetID != gatewayFleet {
		t.Fatalf("an upper-case id = %q, %v; want it in canonical form", upper.FleetID, err)
	}
	for name, extra := range map[string]map[string]string{
		"no environment":  {"ROBOTELOS_GATEWAY_ENVIRONMENT": "-"},
		"local":           {"ROBOTELOS_GATEWAY_ENVIRONMENT": "local"},
		"no fleet":        {"ROBOTELOS_GATEWAY_FLEET_ID": "-"},
		"fleet not an id": {"ROBOTELOS_GATEWAY_FLEET_ID": "nonprod-1"},
		"secret, no env":  {"ROBOTELOS_GATEWAY_JWT_JWKS_URL": "-", "ROBOTELOS_GATEWAY_JWT_SECRET_FILE": "/run/secret", "ROBOTELOS_GATEWAY_ENVIRONMENT": "-"},
	} {
		if _, err := LoadConfig(env(jwtEnv(extra))); err == nil {
			t.Errorf("%s: the gateway started", name)
		}
	}
	if _, err := LoadConfig(env(jwtEnv(map[string]string{"ROBOTELOS_GATEWAY_FLEET_ID": "nonprod-1"}))); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_FLEET_ID") {
		t.Errorf("a malformed fleet id is not named: %v", err)
	}
}

// Production verifies only the control plane's published keys: no shared secret, no development tokens.
func TestAProductionGatewayAcceptsOnlyPublishedKeys(t *testing.T) {
	if _, err := LoadConfig(env(jwtEnv(map[string]string{"ROBOTELOS_GATEWAY_ENVIRONMENT": "prod"}))); err != nil {
		t.Fatalf("prod with JWKS: %v", err)
	}
	for name, extra := range map[string]map[string]string{
		"secret":      {"ROBOTELOS_GATEWAY_ENVIRONMENT": "prod", "ROBOTELOS_GATEWAY_JWT_JWKS_URL": "-", "ROBOTELOS_GATEWAY_JWT_SECRET_FILE": "/run/secret"},
		"tokens file": {"ROBOTELOS_GATEWAY_ENVIRONMENT": "prod", "ROBOTELOS_GATEWAY_TOKENS_FILE": "/etc/robotelos/tokens.json"},
		"tokens only": {"ROBOTELOS_GATEWAY_ENVIRONMENT": "prod", "ROBOTELOS_GATEWAY_JWT_JWKS_URL": "-", "ROBOTELOS_GATEWAY_TOKENS_FILE": "/etc/robotelos/tokens.json", "ROBOTELOS_GATEWAY_FLEET_ID": "-"},
	} {
		if _, err := LoadConfig(env(jwtEnv(extra))); err == nil || !strings.Contains(err.Error(), "prod") {
			t.Errorf("%s: err = %v, want a refusal naming prod", name, err)
		}
	}
	// dev and stg keep both.
	for _, environment := range []string{"dev", "stg"} {
		extra := map[string]string{"ROBOTELOS_GATEWAY_ENVIRONMENT": environment, "ROBOTELOS_GATEWAY_JWT_JWKS_URL": "-", "ROBOTELOS_GATEWAY_JWT_SECRET_FILE": "/run/secret", "ROBOTELOS_GATEWAY_TOKENS_FILE": "/etc/robotelos/tokens.json"}
		if _, err := LoadConfig(env(jwtEnv(extra))); err != nil {
			t.Errorf("%s with a secret and tokens: %v", environment, err)
		}
	}
}

// The local development stack signs in with the tokens file only: no environment, no fleet, no JWT.
func TestTheLocalStackWithATokensFileNeedsNoFleet(t *testing.T) {
	for _, environment := range []string{"", "local"} {
		m := valid()
		if environment != "" {
			m["ROBOTELOS_GATEWAY_ENVIRONMENT"] = environment
		}
		if _, err := LoadConfig(env(m)); err != nil {
			t.Errorf("environment %q with a tokens file: %v", environment, err)
		}
	}
}
