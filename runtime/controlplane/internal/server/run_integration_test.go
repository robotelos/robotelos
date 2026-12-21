//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// oidcStub answers the discovery document, which is all the accounts role needs at start.
func oidcStub(t *testing.T) string {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 srv.URL,
			"authorization_endpoint": srv.URL + "/authorize",
			"token_endpoint":         srv.URL + "/token",
			"jwks_uri":               srv.URL + "/jwks",
		})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func webEnv(t *testing.T, roles, webAddr, dbURL string) map[string]string {
	t.Helper()
	return map[string]string{
		"ROBOTELOS_CONTROLPLANE_ROLES":     roles,
		"ROBOTELOS_WEB_HTTP_ADDR":          webAddr,
		"ROBOTELOS_WEB_DATABASE_URL":       dbURL,
		"ROBOTELOS_WEB_OIDC_ISSUER":        oidcStub(t),
		"ROBOTELOS_WEB_OIDC_CLIENT_ID":     "client",
		"ROBOTELOS_WEB_OIDC_CLIENT_SECRET": "secret",
		"ROBOTELOS_WEB_OIDC_REDIRECT_URL":  "http://127.0.0.1:3000/auth/callback",
		"ROBOTELOS_WEB_COOKIE_SECURE":      "false",
		// No drain pause: the tests that stop a role through its context time the stop against the other bounds.
		ShutdownReadinessDelayVar: "0s",
	}
}

func start(t *testing.T, env map[string]string) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- runErr(Run(ctx, func(k string) string { return env[k] }, quiet())) }()
	return func() error {
		cancel()
		select {
		case err := <-errc:
			return err
		case <-time.After(40 * time.Second):
			return context.DeadlineExceeded
		}
	}
}

// The accounts role serves the Control API behind the browser login and removes expired sessions.
func TestAccountsRoleServesTheControlAPIAndCleansExpiredSessions(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sd.Admin, 2)
	insert(t, admin, "gone", "now() - interval '1 hour'")
	insert(t, admin, "kept", "now() + interval '1 hour'")
	old := sessionCleanupEvery
	sessionCleanupEvery = 20 * time.Millisecond
	t.Cleanup(func() { sessionCleanupEvery = old })

	addr := freeAddr(t)
	stop := start(t, webEnv(t, "accounts", addr, sd.App))
	waitFor(t, "http://"+addr+"/healthz")
	if got := status(t, "http://"+addr+"/api/v1/accounts"); got != http.StatusUnauthorized {
		t.Fatalf("the Control API without a session answered %d, want 401", got)
	}
	deadline := time.Now().Add(20 * time.Second)
	for sessions(t, admin) != "kept" {
		if time.Now().After(deadline) {
			t.Fatalf("expired sessions were not removed, or the wrong one was: left %q", sessions(t, admin))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
	if status(t, "http://"+addr+"/healthz") != 0 {
		t.Fatal("the accounts role still answers after the stop")
	}
}

func insert(t *testing.T, db *sql.DB, token, expiry string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), `INSERT INTO robotelos_web_sessions (token, data, expiry) VALUES ($1, '\x00', `+expiry+`)`, token); err != nil {
		t.Fatal(err)
	}
}

func sessions(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT token FROM robotelos_web_sessions ORDER BY token`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var tokens []string
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, token)
	}
	return strings.Join(tokens, ",")
}

// The executions role with a database serves liveness and the Runtime gRPC API.
func TestExecutionsRoleServesTheRuntimeAPIOnPostgreSQL(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	httpAddr, grpcAddr := freeAddr(t), freeAddr(t)
	stop := start(t, map[string]string{
		"ROBOTELOS_HTTP_ADDR": httpAddr, "ROBOTELOS_RUNTIME_GRPC_ADDR": grpcAddr, "ROBOTELOS_DATABASE_URL": sd.App,
	})
	waitFor(t, "http://"+httpAddr+"/healthz")
	dialUp(t, grpcAddr)
	if err := stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
}

// Both roles in one process, each with its own address and database role, stop together.
func TestControlPlaneRunsBothRolesTogether(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	web, exec, grpcAddr := freeAddr(t), freeAddr(t), freeAddr(t)
	env := webEnv(t, "accounts,executions", web, sd.App)
	env["ROBOTELOS_HTTP_ADDR"], env["ROBOTELOS_RUNTIME_GRPC_ADDR"], env["ROBOTELOS_DATABASE_URL"] = exec, grpcAddr, sd.App
	stop := start(t, env)
	waitFor(t, "http://"+web+"/healthz")
	waitFor(t, "http://"+exec+"/healthz")
	if err := stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
	if status(t, "http://"+web+"/healthz") != 0 || status(t, "http://"+exec+"/healthz") != 0 {
		t.Fatal("a role still answers after the stop")
	}
}

// A role that fails stops the process: the accounts role cannot reach its database, and the
// executions role beside it must not be left serving.
func TestControlPlaneStopsTheExecutionsRoleWhenAccountsFails(t *testing.T) {
	exec := freeAddr(t)
	env := webEnv(t, "accounts,executions", freeAddr(t), "postgres://nobody@127.0.0.1:1/none?connect_timeout=2")
	env["ROBOTELOS_HTTP_ADDR"] = exec
	errc := make(chan error, 1)
	go func() { errc <- runErr(Run(t.Context(), func(k string) string { return env[k] }, quiet())) }()
	select {
	case err := <-errc:
		if err == nil || !strings.Contains(err.Error(), "accounts") {
			t.Fatalf("got %v, want the accounts role's failure", err)
		}
	case <-time.After(40 * time.Second):
		t.Fatal("the control plane kept running after a role failed")
	}
	if status(t, "http://"+exec+"/healthz") != 0 {
		t.Fatal("the executions role kept serving after accounts failed")
	}
}

// dialUp waits until something accepts TCP connections at addr: the gRPC listener of the role.
func dialUp(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("nothing listens at %s", addr)
}

func runOnce(t *testing.T, env map[string]string) error {
	t.Helper()
	errc := make(chan error, 1)
	go func() { errc <- runErr(Run(t.Context(), func(k string) string { return env[k] }, quiet())) }()
	select {
	case err := <-errc:
		return err
	case <-time.After(40 * time.Second):
		t.Fatal("the control plane did not end")
		return nil
	}
}

// The accounts role refuses a database whose account schema was not migrated, and says what to do.
func TestAccountsRoleRefusesAnUnmigratedDatabase(t *testing.T) {
	url := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	err := runOnce(t, webEnv(t, "accounts", freeAddr(t), url))
	if err == nil || !strings.Contains(err.Error(), "apply database migrations first") {
		t.Fatalf("got %v, want the missing schema named with the remedy", err)
	}
}

// The executions role fails, and says why, when its gRPC address is taken or its database is not there.
func TestExecutionsRoleReportsWhatItCannotOpen(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	err = runOnce(t, map[string]string{
		"ROBOTELOS_HTTP_ADDR": freeAddr(t), "ROBOTELOS_RUNTIME_GRPC_ADDR": taken.Addr().String(), "ROBOTELOS_DATABASE_URL": sd.App,
	})
	if err == nil || !strings.Contains(err.Error(), "executions") {
		t.Fatalf("an address in use: got %v", err)
	}
	err = runOnce(t, map[string]string{
		"ROBOTELOS_HTTP_ADDR": freeAddr(t), "ROBOTELOS_RUNTIME_GRPC_ADDR": freeAddr(t),
		"ROBOTELOS_DATABASE_URL": "postgres://nobody@127.0.0.1:1/none?connect_timeout=2",
	})
	if err == nil || !strings.Contains(err.Error(), "executions") {
		t.Fatalf("an unreachable database: got %v", err)
	}
}
