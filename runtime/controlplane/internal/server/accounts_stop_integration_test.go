//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The accounts role serves readiness and liveness while it runs and stops clean. Without a drain pause (delay 0) the
// HTTP Shutdown starts as soon as the context ends, so the stop is quick; the 503 of readiness during a pause is
// TestAccountsRoleKeepsServingThroughTheDrainPause.
func TestAccountsRoleServesReadinessAndLivenessAndStopsClean(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	addr := freeAddr(t)
	cfg, err := loadAccountsConfig(env(webEnv(t, "accounts", addr, sd.App)))
	if err != nil {
		t.Fatal(err)
	}
	bounds := ShutdownBounds{AccountsHTTP: 4 * time.Second, NativeGRPC: time.Second, Close: 2 * time.Second}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	errc := make(chan error, 1)
	go func() { errc <- runAccounts(ctx, cfg, bounds, quiet()) }()
	waitFor(t, "http://"+addr+"/healthz")

	if got := rawGet(t, dialRaw(t, addr), "/readyz"); got != http.StatusOK {
		t.Fatalf("readiness while running answered %d, want 200", got)
	}
	if got := rawGet(t, dialRaw(t, addr), "/healthz"); got != http.StatusOK {
		t.Fatalf("liveness while running answered %d, want 200", got)
	}
	start := time.Now()
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("a clean stop returned %v", err)
		}
		if took := time.Since(start); took > 2*time.Second {
			t.Fatalf("the stop without a drain pause took %v, want it at once", took)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the accounts role did not stop")
	}
}

// From the stop signal the accounts role answers readiness with 503 for the drain pause and still serves: liveness,
// and the Control API's REST routes through the in-process gRPC server behind the gateway (401 without a session, not
// 503 from a stopped server). Then it stops clean within the pause and its bounds.
func TestAccountsRoleKeepsServingThroughTheDrainPause(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	addr := freeAddr(t)
	cfg, err := loadAccountsConfig(env(webEnv(t, "accounts", addr, sd.App)))
	if err != nil {
		t.Fatal(err)
	}
	const pause = 2 * time.Second
	bounds := ShutdownBounds{ReadinessDelay: pause, AccountsHTTP: 4 * time.Second, NativeGRPC: time.Second, Close: 2 * time.Second}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	errc := make(chan error, 1)
	go func() { errc <- runAccounts(ctx, cfg, bounds, quiet()) }()
	waitFor(t, "http://"+addr+"/healthz")
	if got := rawGet(t, dialRaw(t, addr), "/api/v1/users/me"); got != http.StatusUnauthorized {
		t.Fatalf("the Control API while running answered %d, want 401", got)
	}

	start := time.Now()
	cancel()
	time.Sleep(200 * time.Millisecond) // past the stop signal, well inside the pause
	if got := rawGet(t, dialRaw(t, addr), "/readyz"); got != http.StatusServiceUnavailable {
		t.Fatalf("readiness during the drain pause answered %d, want 503", got)
	}
	if got := rawGet(t, dialRaw(t, addr), "/healthz"); got != http.StatusOK {
		t.Fatalf("liveness during the drain pause answered %d, want 200", got)
	}
	if got := rawGet(t, dialRaw(t, addr), "/api/v1/users/me"); got != http.StatusUnauthorized {
		t.Fatalf("the Control API during the drain pause answered %d, want 401 from the still serving gRPC server", got)
	}
	if took := time.Since(start); took >= pause {
		t.Fatalf("the probes took %v, longer than the %v pause: the test proves nothing", took, pause)
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("a clean stop returned %v", err)
		}
		if took := time.Since(start); took < pause-100*time.Millisecond || took > pause+bounds.AccountsHTTP {
			t.Fatalf("the stop took %v, want the %v pause and then a quick Shutdown", took, pause)
		}
	case <-time.After(pause + 10*time.Second):
		t.Fatal("the accounts role did not stop")
	}
}

// watchControlAPI records the Control API handler the next accounts role builds, and gives a probe that waits until its
// in-process gRPC server stopped: the stop runs in a goroutine, so the probe polls.
func watchControlAPI(t *testing.T) (stopped func()) {
	t.Helper()
	var mu sync.Mutex
	var handler http.Handler
	old := onControlHandler
	onControlHandler = func(h http.Handler) {
		mu.Lock()
		defer mu.Unlock()
		handler = h
	}
	t.Cleanup(func() { onControlHandler = old })
	return func() {
		t.Helper()
		mu.Lock()
		h := handler
		mu.Unlock()
		if h == nil {
			t.Fatal("the accounts role built no Control API handler")
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			response := httptest.NewRecorder()
			h.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/users/me", http.NoBody))
			if response.Code != http.StatusUnauthorized {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the in-process gRPC server of the Control API still answers after the role returned")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// Every early return of the accounts role runs the stop sequence: the pools it opened are closed and the native gRPC
// listener it started is released; a return before or after the start of the HTTP server does not wait for the drain
// pause, and the in-process gRPC server behind the REST gateway is stopped too.
func TestAccountsRoleStopsWhatItOpenedOnEveryEarlyReturn(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sd.Admin, 2)

	t.Run("unmigrated schema", func(t *testing.T) {
		webURL := pgtest.WithParams(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), "application_name", "acct_unmigrated")
		err := runOnce(t, webEnv(t, "accounts", freeAddr(t), webURL))
		if err == nil || !strings.Contains(err.Error(), "apply database migrations first") {
			t.Fatalf("got %v, want the missing schema", err)
		}
		noConnections(t, admin, "acct_unmigrated")
	})

	t.Run("native listener taken", func(t *testing.T) {
		taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = taken.Close() }()
		e := nativeEnv(t, sd, freeAddr(t), taken.Addr().String(), "acct_native")
		stopped := longPause(t, e)
		start := time.Now()
		if err := runOnce(t, e); err == nil || !strings.Contains(err.Error(), "listen for the native API") {
			t.Fatalf("got %v, want the native listen failure", err)
		}
		noPause(t, start)
		stopped()
		noConnections(t, admin, "acct_native_web")
		noConnections(t, admin, "acct_native_control")
	})

	t.Run("serve error", func(t *testing.T) {
		taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = taken.Close() }()
		native := freeAddr(t)
		e := nativeEnv(t, sd, taken.Addr().String(), native, "acct_serve")
		stopped := longPause(t, e)
		start := time.Now()
		if err := runOnce(t, e); err == nil || !strings.Contains(err.Error(), "serve accounts role") {
			t.Fatalf("got %v, want the serve failure", err)
		}
		noPause(t, start)
		stopped()
		noConnections(t, admin, "acct_serve_web")
		noConnections(t, admin, "acct_serve_control")
		again, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", native)
		if err != nil {
			t.Fatalf("the native gRPC address is still held after the failed start: %v", err)
		}
		_ = again.Close()
	})
}

// A native gRPC stream that stays open is stopped hard at the native bound: the role exits clean, within the bound, and
// the log names the forced step. The Control API has no streaming RPC, so the test opens a stream on a unary method and
// never sends the request: the server waits for it.
func TestAccountsRoleStopsAnOpenNativeGRPCStreamAtItsBound(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	addr, native := freeAddr(t), freeAddr(t)
	e := nativeEnv(t, sd, addr, native, "acct_grpc")
	e[ShutdownNativeGRPCVar] = "500ms"
	logger, logs := capture()
	stop := startLogged(t, e, logger)
	waitFor(t, "http://"+addr+"/healthz")
	conn, err := grpc.NewClient(native, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	desc := &grpc.StreamDesc{StreamName: "GetCurrentUser", ClientStreams: true, ServerStreams: true}
	if _, err := conn.NewStream(t.Context(), desc, controlplanev1.Accounts_GetCurrentUser_FullMethodName); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // let the server take the stream
	took, err := stop()
	if err != nil {
		t.Fatalf("a stop with an open native stream exited with %v (log %q), want a clean exit", err, logs.String())
	}
	if took < 450*time.Millisecond || took > 500*time.Millisecond+3*time.Second {
		t.Fatalf("the stop took %v, want about the configured 500ms native bound", took)
	}
	if !strings.Contains(logs.String(), "did not drain within its bound and was stopped hard") {
		t.Errorf("log %q, want the forced-stop warning", logs.String())
	}
	if !strings.Contains(logs.String(), "native gRPC") {
		t.Errorf("log %q, want the forced native gRPC stop named", logs.String())
	}
}

// nativeEnv is the accounts role with the native gRPC API and the fleet administration (a second pool), each pool
// marked with an application name the test counts.
func nativeEnv(t *testing.T, sd pgtest.Schema, httpAddr, nativeAddr, name string) map[string]string {
	t.Helper()
	e := webEnv(t, "accounts", httpAddr, pgtest.WithParams(t, sd.App, "application_name", name+"_web"))
	e["ROBOTELOS_API_GRPC_ADDR"] = nativeAddr
	e["ROBOTELOS_API_OIDC_AUDIENCE"] = "robotelos-api"
	e["ROBOTELOS_CONTROL_DATABASE_URL"] = pgtest.WithParams(t, sd.Control, "application_name", name+"_control")
	e["ROBOTELOS_PLATFORM_ADMINS"] = "admin"
	return e
}

// noConnections waits until no database session carries the application name: the pool was closed.
func noConnections(t *testing.T, admin *sql.DB, name string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var n int
		if err := admin.QueryRowContext(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE application_name = $1`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d database sessions of %s are still open: the pool was not closed", n, name)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func dialRaw(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// rawGet sends one GET on conn and returns the status, or 0 when the connection gave no answer.
func rawGet(t *testing.T, conn net.Conn, path string) int {
	t.Helper()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: test\r\n\r\n", path); err != nil {
		t.Logf("write %s: %v", path, err)
		return 0
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Logf("read %s: %v", path, err)
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// longPause gives the role a drain pause far longer than any start (the grace period raised to fit it), so a return
// that waited for it shows; it returns the probe that the in-process gRPC server of the Control API stopped.
func longPause(t *testing.T, e map[string]string) (stopped func()) {
	t.Helper()
	e[ShutdownReadinessDelayVar] = "20s"
	e[TerminationGracePeriodVar] = "70"
	return watchControlAPI(t)
}

// noPause fails when an early return waited for the drain pause.
func noPause(t *testing.T, start time.Time) {
	t.Helper()
	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("the early return took %v: it waited for the 20s drain pause", took)
	}
}
