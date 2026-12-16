// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// accountsEnv is the least a valid accounts role needs.
func accountsEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"ROBOTELOS_WEB_DATABASE_URL":       "postgres://web@localhost/robotelos",
		"ROBOTELOS_WEB_OIDC_ISSUER":        "https://issuer.example",
		"ROBOTELOS_WEB_OIDC_CLIENT_ID":     "client",
		"ROBOTELOS_WEB_OIDC_CLIENT_SECRET": "secret",
		"ROBOTELOS_WEB_OIDC_REDIRECT_URL":  "https://app.example/auth/callback",
	}
}

func TestParseRolesKnowsTheControlPlaneRoles(t *testing.T) {
	for in, want := range map[string][]string{
		"":                    {"executions"}, // what the program was before roles existed
		"accounts":            {"accounts"},
		"executions,accounts": {"executions", "accounts"},
	} {
		got, err := ParseRoles(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ParseRoles(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	_, err := ParseRoles("web")
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_CONTROLPLANE_ROLES") || !strings.Contains(err.Error(), "accounts, executions") {
		t.Errorf("got %v, want the variable and the valid roles named", err)
	}
}

func TestBuildDefaultsToExecutions(t *testing.T) {
	rs, _, err := build(env(nil), quiet())
	if err != nil || len(rs) != 1 || rs[0].Name != "executions" {
		t.Fatalf("%v, %v", rs, err)
	}
}

func TestBuildMakesTheRolesThatWereAskedFor(t *testing.T) {
	e := accountsEnv(t)
	e["ROBOTELOS_CONTROLPLANE_ROLES"] = "accounts,executions"
	rs, _, err := build(env(e), quiet())
	if err != nil || len(rs) != 2 || rs[0].Name != "accounts" || rs[1].Name != "executions" {
		t.Fatalf("%v, %v", rs, err)
	}
}

func TestBuildLayersOneFileAcrossControlPlaneRoles(t *testing.T) {
	e := accountsEnv(t)
	e["ROBOTELOS_CONTROLPLANE_ROLES"] = "accounts,reconciler,executions"
	e["ROBOTELOS_PLATFORM_ADMINS"] = "operator-user"
	path := filepath.Join(t.TempDir(), "control.yaml")
	e["ROBOTELOS_CONTROLPLANE_CONFIG_FILE"] = path
	raw := []byte("ROBOTELOS_CONTROL_DATABASE_URL: postgres://control@localhost/robotelos\nROBOTELOS_WEB_HTTP_ADDR: ':9000'\nROBOTELOS_HTTP_ADDR: ':9000'\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := build(env(e), quiet()); !isConfigError(err) || !strings.Contains(err.Error(), "same HTTP address") {
		t.Fatalf("expected file settings to reach both roles, got %v", err)
	}
	e["ROBOTELOS_HTTP_ADDR"] = ":9001"
	rs, _, err := build(env(e), quiet())
	if err != nil || len(rs) != 3 {
		t.Fatalf("environment override: roles=%v error=%v", rs, err)
	}
}

func isConfigError(err error) bool {
	var ce *ConfigError
	return errors.As(err, &ce)
}

func TestBuildRefusesWhatItCannotRun(t *testing.T) {
	both := accountsEnv(t)
	both["ROBOTELOS_CONTROLPLANE_ROLES"] = "accounts,executions"
	both["ROBOTELOS_WEB_HTTP_ADDR"] = ":9000"
	both["ROBOTELOS_HTTP_ADDR"] = ":9000"
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"unknown role":              {map[string]string{"ROBOTELOS_CONTROLPLANE_ROLES": "web"}, "ROBOTELOS_CONTROLPLANE_ROLES"},
		"accounts without settings": {map[string]string{"ROBOTELOS_CONTROLPLANE_ROLES": "accounts"}, "ROBOTELOS_WEB_DATABASE_URL"},
		"bad substrate":             {map[string]string{"ROBOTELOS_SUBSTRATE_ADDRESS": "x:1"}, "ROBOTELOS_SUBSTRATE_CA_FILE"},
		"both roles on one address": {both, "same HTTP address"},
	} {
		_, _, err := build(env(c.env), quiet())
		if !isConfigError(err) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want a ConfigError naming %q", name, err, c.want)
		}
	}
}

func TestRunRefusesABadConfigurationWithoutStartingAnything(t *testing.T) {
	_, err := Run(t.Context(), env(map[string]string{"ROBOTELOS_CONTROLPLANE_ROLES": "accounts"}), quiet())
	if !isConfigError(err) {
		t.Fatalf("got %v, want a ConfigError", err)
	}
}

func TestLoadAccountsConfig(t *testing.T) {
	cfg, err := loadAccountsConfig(env(accountsEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.address != ":8090" || !cfg.cookieSecure || len(cfg.protocolJWTSecret) != 0 {
		t.Fatalf("defaults wrong: %+v", cfg)
	}

	secret := filepath.Join(t.TempDir(), "jwt")
	if err := os.WriteFile(secret, []byte(strings.Repeat("s", 32)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := accountsEnv(t)
	e["ROBOTELOS_WEB_HTTP_ADDR"] = " 127.0.0.1:9 "
	e["ROBOTELOS_WEB_COOKIE_SECURE"] = "false"
	e["ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE"] = secret
	e["ROBOTELOS_WEB_PROTOCOL_JWT_ISSUER"] = "iss"
	e["ROBOTELOS_WEB_PROTOCOL_JWT_AUDIENCE"] = "aud"
	cfg, err = loadAccountsConfig(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.address != "127.0.0.1:9" || cfg.cookieSecure || string(cfg.protocolJWTSecret) != strings.Repeat("s", 32) ||
		cfg.protocolJWTIssuer != "iss" || cfg.protocolJWTAudience != "aud" {
		t.Fatalf("explicit settings not read: %+v", cfg)
	}
}

func TestLoadAccountsConfigRefusesBadSettings(t *testing.T) {
	short := filepath.Join(t.TempDir(), "short")
	if err := os.WriteFile(short, []byte("tooshort"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ key, value, want string }{
		"cookie flag":      {"ROBOTELOS_WEB_COOKIE_SECURE", "maybe", "true or false"},
		"missing secret":   {"ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE", filepath.Join(t.TempDir(), "none"), "read ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE"},
		"short secret":     {"ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE", short, "at least 32 bytes"},
		"no client secret": {"ROBOTELOS_WEB_OIDC_CLIENT_SECRET", "", "ROBOTELOS_WEB_OIDC_CLIENT_SECRET"},
		"no database":      {"ROBOTELOS_WEB_DATABASE_URL", "  ", "ROBOTELOS_WEB_DATABASE_URL"},
	} {
		e := accountsEnv(t)
		e[c.key] = c.value
		if _, err := loadAccountsConfig(env(e)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestConfigErrorKeepsTheCause(t *testing.T) {
	cause := errors.New("cause")
	err := error(&ConfigError{cause})
	if !errors.Is(err, cause) || err.Error() != "cause" {
		t.Fatalf("got %v", err)
	}
}

func TestTheUsageRoleNeedsTheControlDatabaseAndTheMeter(t *testing.T) {
	if got, err := ParseRoles("usage"); err != nil || !slices.Equal(got, []string{"usage"}) {
		t.Fatalf("ParseRoles(usage) = %v, %v", got, err)
	}
	if _, err := loadUsageConfig(env(nil)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_CONTROL_DATABASE_URL") || !strings.Contains(err.Error(), "ROBOTELOS_OPENMETER_URL") {
		t.Fatalf("an empty configuration gave %v, want both settings named", err)
	}
	cfg, err := loadUsageConfig(env(map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": "postgres://c@h/db", "ROBOTELOS_OPENMETER_URL": "http://om:8888"}))
	if err != nil || cfg.interval.String() != "1s" {
		t.Fatalf("config = %+v, %v; want the default interval of 1s", cfg, err)
	}
	if _, err := loadUsageConfig(env(map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": "x", "ROBOTELOS_OPENMETER_URL": "y", "ROBOTELOS_USAGE_INTERVAL": "1ms"})); err == nil {
		t.Fatal("an interval of 1ms was accepted")
	}
}

func TestTheMeterClientSendsItsTokenFromAFile(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("sekret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := newMeterClient(usageConfig{meterURL: srv.URL, tokenFile: file})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Ingest(context.Background(), nil)
	_, _ = c.Value(context.Background(), "acct:x", "ai_credits")
	if got != "Bearer sekret" {
		t.Fatalf("Authorization = %q, want the token from the file", got)
	}
	if _, err := newMeterClient(usageConfig{meterURL: srv.URL, tokenFile: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("a missing token file was accepted")
	}
}
