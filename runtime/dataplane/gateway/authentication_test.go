// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/auth"
)

// identityEnv is a gateway with JWT sign-in, one marked credential and the control plane as issuer of identities.
func identityEnv(extra map[string]string) map[string]string {
	m := jwtEnv(map[string]string{
		"ROBOTELOS_GATEWAY_CREDENTIALS":           "acct_1/par_gw-shop, acct_2/par_gw-bank",
		"ROBOTELOS_GATEWAY_IDENTITY_JWT_JWKS_URL": "https://cp.example.com/.well-known/jwks.json",
		"ROBOTELOS_GATEWAY_IDENTITY_JWT_ISSUER":   "robotelos-web",
		"ROBOTELOS_GATEWAY_IDENTITY_JWT_AUDIENCE": "robotelos-identity",
	})
	for k, v := range extra {
		if v == "-" {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	return m
}

func TestTheOperatorNamesTheGatewayCredentials(t *testing.T) {
	cfg, err := LoadConfig(env(identityEnv(nil)))
	if err != nil {
		t.Fatal(err)
	}
	want := []auth.CredentialID{{Account: "acct_1", ID: "par_gw-shop"}, {Account: "acct_2", ID: "par_gw-bank"}}
	if len(cfg.GatewayCredentials) != 2 || cfg.GatewayCredentials[0] != want[0] || cfg.GatewayCredentials[1] != want[1] {
		t.Fatalf("credentials = %+v, want %+v", cfg.GatewayCredentials, want)
	}
}

func TestAGatewayWithAnUnusableIdentityConfigurationDoesNotStart(t *testing.T) {
	const (
		list     = "ROBOTELOS_GATEWAY_CREDENTIALS"
		audience = "ROBOTELOS_GATEWAY_IDENTITY_JWT_AUDIENCE"
		issuer   = "ROBOTELOS_GATEWAY_IDENTITY_JWT_ISSUER"
		keys     = "ROBOTELOS_GATEWAY_IDENTITY_JWT_JWKS_URL"
	)
	for name, c := range map[string]struct {
		change map[string]string
		names  string
	}{
		"entry without an account": {map[string]string{list: "par_gw-shop"}, list},
		"entry with empty account": {map[string]string{list: "/par_gw-shop"}, list},
		"entry with empty id":      {map[string]string{list: "acct_1/"}, list},
		"entry without the prefix": {map[string]string{list: "acct_1/gw-shop"}, list},
		"only the prefix":          {map[string]string{list: "acct_1/par_"}, list},
		"entry with three parts":   {map[string]string{list: "acct_1/par_gw/shop"}, list},
		"entry with a space":       {map[string]string{list: "acct_1/par_gw shop"}, list},
		"an empty entry":           {map[string]string{list: "acct_1/par_gw-shop,,"}, list},
		"marked, no identity":      {map[string]string{audience: "-", issuer: "-", keys: "-"}, audience},
		"no audience":              {map[string]string{audience: "-"}, audience},
		"no issuer":                {map[string]string{issuer: "-"}, issuer},
		"no keys":                  {map[string]string{keys: "-"}, keys},
		"same audience":            {map[string]string{audience: "robotelos-gateway"}, audience},
		"list without JWT": {map[string]string{
			"ROBOTELOS_GATEWAY_JWT_JWKS_URL": "-", "ROBOTELOS_GATEWAY_TOKENS_FILE": "/etc/robotelos/tokens.json",
		}, list + " needs JWT"},
		"identity without a fleet": {map[string]string{
			list: "-", "ROBOTELOS_GATEWAY_JWT_JWKS_URL": "-", "ROBOTELOS_GATEWAY_TOKENS_FILE": "/etc/robotelos/tokens.json", "ROBOTELOS_GATEWAY_FLEET_ID": "-",
		}, "ROBOTELOS_GATEWAY_FLEET_ID"},
	} {
		if _, err := LoadConfig(env(identityEnv(c.change))); err == nil || !strings.Contains(err.Error(), c.names) {
			t.Errorf("%s: err = %v, want a refusal that names %s", name, err, c.names)
		}
	}
}

// The claims a rollout reads may come from the identity tokens alone, beside development tokens.
func TestLabelClaimsMayComeFromTheIdentityTokens(t *testing.T) {
	m := identityEnv(map[string]string{
		"ROBOTELOS_GATEWAY_CREDENTIALS": "-", "ROBOTELOS_GATEWAY_JWT_JWKS_URL": "-", "ROBOTELOS_GATEWAY_JWT_ISSUER": "-", "ROBOTELOS_GATEWAY_JWT_AUDIENCE": "-",
		"ROBOTELOS_GATEWAY_TOKENS_FILE": "/etc/robotelos/tokens.json", "ROBOTELOS_GATEWAY_JWT_LABEL_CLAIMS": "tier",
	})
	if _, err := LoadConfig(env(m)); err != nil {
		t.Fatal(err)
	}
}

func tokensFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A credential marked only in the tokens file is known when that file is read: the gateway must not start either.
func TestACredentialMarkedInTheTokensFileNeedsVerifiedIdentities(t *testing.T) {
	marked := tokensFile(t, `{"tokens":{"gateway-token":{"id":"par_gw","account":"acct_1","gateway":true}}}`)
	if _, err := (Config{TokensFile: marked}).Admission(); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_IDENTITY_JWT_AUDIENCE") {
		t.Errorf("marked without identity settings: %v", err)
	}
	cfg := Config{TokensFile: marked, IdentityJWKSURL: "https://cp", IdentityIssuer: "i", IdentityAudience: "a"}
	if _, err := cfg.Admission(); err == nil {
		t.Error("without an environment and a fleet the bare audience was accepted")
	}
	cfg.Environment, cfg.FleetID = "dev", gatewayFleet
	if _, err := cfg.Admission(); err != nil {
		t.Errorf("with identity settings: %v", err)
	}
}

func TestWithoutAMarkedCredentialAnIdentityTokenIsRefused(t *testing.T) {
	a, err := (Config{TokensFile: tokensFile(t, `{"tokens":{"alice-token":{"id":"par_alice","account":"acct_1"}}}`)}).Admission()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Admit(t.Context(), []string{"Bearer alice-token"}, nil); err != nil {
		t.Errorf("a direct login: %v", err)
	}
	if _, err := a.Admit(t.Context(), []string{"Bearer alice-token"}, []string{"Bearer x"}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("with an identity token: %v, want refused", err)
	}
}

// controlPlaneKeys stands in for the issuer of the end users' identity tokens: its published keys, and its signature.
type controlPlaneKeys struct {
	url string
	key *ecdsa.PrivateKey
}

func newControlPlaneKeys(t *testing.T) controlPlaneKeys {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "EC", "crv": "P-256", "kid": "k1", "x": enc(point[1:33]), "y": enc(point[33:])}}})
	}))
	t.Cleanup(srv.Close)
	return controlPlaneKeys{url: srv.URL, key: key}
}

func (k controlPlaneKeys) sign(t *testing.T, typ string, claims map[string]any) string {
	t.Helper()
	signed := b64(map[string]string{"alg": "ES256", "kid": "k1", "typ": typ}) + "." + b64(claims)
	sum := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, k.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// endUser issues the identity token of the end user par_xuna to a gateway credential.
func (k controlPlaneKeys) endUser(t *testing.T, account, gateway string, more map[string]any) string {
	t.Helper()
	claims := map[string]any{
		"iss": "robotelos-control", "aud": "robotelos-identity:dev:" + gatewayFleet, "sub": "par_xuna", "account": account,
		"gateway": gateway, "client_id": "web", "jti": "t1", "ver": 1, "exp": time.Now().Add(5 * time.Minute).Unix(),
	}
	maps.Copy(claims, more)
	return k.sign(t, "robotelos-identity+jwt", claims)
}

func (k controlPlaneKeys) configure(cfg *Config) {
	cfg.IdentityJWKSURL, cfg.IdentityIssuer, cfg.IdentityAudience = k.url, "robotelos-control", "robotelos-identity"
	cfg.Environment, cfg.FleetID = "dev", gatewayFleet
}

// The keys of the credentials never verify an identity: whoever holds the shared secret of a dev gateway could
// otherwise name any end user. And a token of either kind is of no use in the other's place.
func TestCredentialsAndIdentitiesAreVerifiedApart(t *testing.T) {
	k := newControlPlaneKeys(t)
	for mode, m := range authModes(t) {
		cfg := m.config("dev", gatewayFleet)
		k.configure(&cfg)
		cfg.GatewayCredentials = []auth.CredentialID{{Account: "acct_1", ID: "par_1"}}
		cfg.TokensFile = tokensFile(t, `{"tokens":{"xeno-token":{"id":"par_xeno","account":"acct_9"}}}`)
		a, err := cfg.Admission()
		if err != nil {
			t.Fatal(err)
		}
		credential := m.sign(claimsFor("robotelos-gateway:dev:" + gatewayFleet))
		identity := k.endUser(t, "acct_1", "par_1", nil)
		if _, err := a.Admit(t.Context(), []string{"Bearer " + credential}, []string{"Bearer " + identity}); err != nil {
			t.Errorf("%s: a gateway with its end user: %v", mode, err)
		}
		forged := claimsFor("robotelos-identity:dev:" + gatewayFleet)
		forged["iss"], forged["sub"], forged["gateway"], forged["client_id"], forged["jti"], forged["ver"] = "robotelos-control", "par_xuna", "par_1", "web", "t", 1
		both := claimsFor("")
		both["aud"] = []string{"robotelos-gateway:dev:" + gatewayFleet, "robotelos-identity:dev:" + gatewayFleet}
		both["sub"] = "par_2"
		for name, h := range map[string][2]string{
			"no identity":                           {credential},
			"an identity signed by the credentials": {credential, m.sign(forged)},
			"an identity as credential":             {identity},
			"an identity for both purposes": {credential, k.endUser(t, "acct_1", "par_1", map[string]any{
				"aud": []string{"robotelos-identity:dev:" + gatewayFleet, "robotelos-gateway:dev:" + gatewayFleet},
			})},
			"an identity with the id of a static token": {credential, k.endUser(t, "acct_1", "par_1", map[string]any{"sub": "par_xeno"})},
			"a credential for both purposes":            {m.sign(both)},
		} {
			var sent []string
			if h[1] != "" {
				sent = []string{"Bearer " + h[1]}
			}
			if _, err := a.Admit(t.Context(), []string{"Bearer " + h[0]}, sent); !errors.Is(err, auth.ErrUnauthenticated) {
				t.Errorf("%s, %s: err = %v, want refused", mode, name, err)
			}
		}
	}
}
