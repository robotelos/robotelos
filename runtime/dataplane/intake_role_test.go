// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const intakeFleet = "8f2c1a52-2f7e-4f0b-9a58-0d6a3a7d2b11"

func intakeEnv(t *testing.T) map[string]string {
	t.Helper()
	key := filepath.Join(t.TempDir(), "master.key")
	if err := os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"ROBOTELOS_DATAPLANE_ROLES":     "intake",
		"ROBOTELOS_ENVIRONMENT":         "development",
		"ROBOTELOS_INTAKE_JWKS_URL":     "https://control.example/.well-known/jwks.json",
		"ROBOTELOS_INTAKE_FLEET_ID":     intakeFleet,
		"ROBOTELOS_INTAKE_FLEET_CLASS":  "nonprod",
		"ROBOTELOS_INTAKE_DATABASE_URL": "postgres://intake@db/robotelos",
		"ROBOTELOS_INTAKE_KEY_FILE":     key,
		"ROBOTELOS_INTAKE_ISSUER":       "robotelos-web",
		"ROBOTELOS_INTAKE_ADDR":         "127.0.0.1:8443",
	}
}

func TestIntakeIsAKnownRole(t *testing.T) {
	got, err := ParseRoles("gateway,intake")
	if err != nil || len(got) != 2 || got[1] != "intake" {
		t.Fatalf("%v, %v", got, err)
	}
}

func TestIntakeConfigLoads(t *testing.T) {
	cfg, err := LoadIntakeConfig(env(intakeEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FleetID != intakeFleet || cfg.FleetClass != "nonprod" || cfg.Addr != "127.0.0.1:8443" || cfg.Issuer != "robotelos-web" || cfg.Keys == nil {
		t.Fatalf("%+v", cfg)
	}
}

func TestIntakeRefusesToStartAndNamesTheSetting(t *testing.T) {
	for _, tc := range []struct {
		name, key, value, named string
	}{
		{"no jwks", "ROBOTELOS_INTAKE_JWKS_URL", "", "ROBOTELOS_INTAKE_JWKS_URL"},
		{"relative jwks", "ROBOTELOS_INTAKE_JWKS_URL", "/jwks.json", "ROBOTELOS_INTAKE_JWKS_URL"},
		{"ftp jwks", "ROBOTELOS_INTAKE_JWKS_URL", "ftp://control/jwks", "ROBOTELOS_INTAKE_JWKS_URL"},
		{"no fleet", "ROBOTELOS_INTAKE_FLEET_ID", "", "ROBOTELOS_INTAKE_FLEET_ID"},
		{"fleet not a uuid", "ROBOTELOS_INTAKE_FLEET_ID", "fleet-1", "ROBOTELOS_INTAKE_FLEET_ID"},
		{"no class", "ROBOTELOS_INTAKE_FLEET_CLASS", "", "ROBOTELOS_INTAKE_FLEET_CLASS"},
		{"bad class", "ROBOTELOS_INTAKE_FLEET_CLASS", "dev", "ROBOTELOS_INTAKE_FLEET_CLASS"},
		{"no database", "ROBOTELOS_INTAKE_DATABASE_URL", "", "ROBOTELOS_INTAKE_DATABASE_URL"},
		{"bad database", "ROBOTELOS_INTAKE_DATABASE_URL", "not a url \x7f", "ROBOTELOS_INTAKE_DATABASE_URL"},
		{"no key file", "ROBOTELOS_INTAKE_KEY_FILE", "", "ROBOTELOS_INTAKE_KEY_FILE"},
		{"missing key file", "ROBOTELOS_INTAKE_KEY_FILE", filepath.Join(os.TempDir(), "no-such-intake-key"), "ROBOTELOS_INTAKE_KEY_FILE"},
		{"no issuer", "ROBOTELOS_INTAKE_ISSUER", "", "ROBOTELOS_INTAKE_ISSUER"},
		{"no address", "ROBOTELOS_INTAKE_ADDR", "", "ROBOTELOS_INTAKE_ADDR"},
		{"bad address", "ROBOTELOS_INTAKE_ADDR", "8443", "ROBOTELOS_INTAKE_ADDR"},
		{"production", "ROBOTELOS_ENVIRONMENT", "production", "ROBOTELOS_ENVIRONMENT"},
		{"no environment", "ROBOTELOS_ENVIRONMENT", "", "ROBOTELOS_ENVIRONMENT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := intakeEnv(t)
			e[tc.key] = tc.value
			_, err := build(env(e), quiet())
			var ce *ConfigError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.named) {
				t.Fatalf("got %v, want a ConfigError that names %s", err, tc.named)
			}
		})
	}
}

func TestIntakeNamesEveryProblemAtOnce(t *testing.T) {
	_, err := LoadIntakeConfig(env(map[string]string{}))
	for _, name := range []string{"ROBOTELOS_INTAKE_JWKS_URL", "ROBOTELOS_INTAKE_FLEET_ID", "ROBOTELOS_INTAKE_FLEET_CLASS", "ROBOTELOS_INTAKE_DATABASE_URL", "ROBOTELOS_INTAKE_KEY_FILE", "ROBOTELOS_INTAKE_ISSUER", "ROBOTELOS_INTAKE_ADDR"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s is not named in %v", name, err)
		}
	}
}

func TestIntakeDatabaseURLCarriesTheLockBoundOfTheEnvironment(t *testing.T) {
	for _, c := range []struct{ set, want string }{{"2s", "2000"}, {"", "10000"}} {
		e := intakeEnv(t)
		if c.set != "" {
			e["ROBOTELOS_DB_LOCK_TIMEOUT"] = c.set
		}
		cfg, err := LoadIntakeConfig(env(e))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(cfg.DatabaseURL, "lock_timeout="+c.want) {
			t.Errorf("set %q: url = %q, want lock_timeout=%s", c.set, cfg.DatabaseURL, c.want)
		}
		poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
		if err != nil {
			t.Fatal(err)
		}
		if got := poolCfg.ConnConfig.RuntimeParams["lock_timeout"]; got != c.want {
			t.Errorf("set %q: pool lock_timeout = %q, want %s", c.set, got, c.want)
		}
	}
	for _, bad := range []string{"0", "500us", "garbage"} {
		e := intakeEnv(t)
		e["ROBOTELOS_DB_LOCK_TIMEOUT"] = bad
		e["ROBOTELOS_INTAKE_DATABASE_URL"] = "postgres://u:hunter2-pw@db/robotelos"
		_, err := LoadIntakeConfig(env(e))
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_LOCK_TIMEOUT") || strings.Contains(err.Error(), "hunter2") {
			t.Fatalf("bound %q: %v", bad, err)
		}
	}
}

func TestIntakeErrorsNeverHoldTheDatabasePassword(t *testing.T) {
	e := intakeEnv(t)
	e["ROBOTELOS_INTAKE_DATABASE_URL"] = "postgres://u:hunter2-pw@db:notaport/x"
	_, err := LoadIntakeConfig(env(e))
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("got %v", err)
	}
}

func TestBuildAddsTheIntakeRole(t *testing.T) {
	rs, err := build(env(intakeEnv(t)), quiet())
	if err != nil || len(rs) != 1 || rs[0].Name != "intake" {
		t.Fatalf("%v, %v", names(rs), err)
	}
}

func TestIntakeServerSetsEveryLimit(t *testing.T) {
	srv := newIntakeServer(http.NotFoundHandler())
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 || srv.MaxHeaderBytes <= 0 || srv.MaxHeaderBytes > 64<<10 {
		t.Fatalf("%+v", srv)
	}
}

func TestServeIntakeServesAtItsPathAndStopsWithTheContext(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveIntake(ctx, ln, h, slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	base := "http://" + ln.Addr().String()
	resp, err := doRequest(t, http.MethodPost, base+IntakePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTeapot {
		t.Fatalf("status %d", resp.StatusCode)
	}
	other, err := doRequest(t, http.MethodGet, base+"/other")
	if err != nil {
		t.Fatal(err)
	}
	_ = other.Body.Close()
	if other.StatusCode != http.StatusNotFound {
		t.Fatalf("another path: %d", other.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not stop")
	}
	if c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", ln.Addr().String()); err == nil {
		_ = c.Close()
		t.Fatal("the listener is still open")
	}
}

func doRequest(t *testing.T, method, url string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request: %w", err)
	}
	return resp, nil
}

// Serving on a listener that cannot accept fails at once, even while the context lives, and says what failed.
func TestServeIntakeFailsAtOnceOnAClosedListener(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- serveIntake(t.Context(), ln, http.NotFoundHandler(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "serve the intake") || errors.Is(err, http.ErrServerClosed) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serveIntake did not return")
	}
}

// A pool that cannot be asked is refused with a fixed message that holds no URL.
func TestCheckIntakeRoleRefusesAPoolThatCannotBeAsked(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), "postgres://intake:hunter2-pw@127.0.0.1:1/robotelos")
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
	err = checkIntakeRole(t.Context(), pool)
	if err == nil || !strings.Contains(err.Error(), "cannot read the role of the login") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "postgres://") {
		t.Fatalf("the message holds a URL or a password: %v", err)
	}
}

// A URL that does not parse is refused before any connection, and the message holds no part of the URL.
func TestBuildIntakeRefusesAnUnparsableDatabaseURL(t *testing.T) {
	cfg := IntakeConfig{DatabaseURL: "postgres://u:hunter2-pw@db:notaport/x"}
	h, closeIntake, err := buildIntake(t.Context(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err == nil || h != nil || closeIntake != nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("%v, %v, %v", h, closeIntake != nil, err)
	}
}
