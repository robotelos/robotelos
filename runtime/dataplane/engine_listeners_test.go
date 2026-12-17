// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// heldDB is a database whose connection attempt stays open until the test releases it and then fails.
type heldDB struct{ entered, release chan struct{} }

func (h heldDB) Connect(context.Context) (driver.Conn, error) {
	h.entered <- struct{}{}
	<-h.release
	return nil, errors.New("the database is down")
}

func (heldDB) Driver() driver.Driver { return nil }

type pingFunc func(context.Context) error

func (f pingFunc) PingContext(ctx context.Context) error { return f(ctx) }

var up = pingFunc(func(context.Context) error { return nil })

type noPass struct{}

func (noPass) PassRunningFor() (time.Duration, bool) { return 0, false }

type passFor time.Duration

func (p passFor) PassRunningFor() (time.Duration, bool) { return time.Duration(p), true }

func healthyEngine() *engineHealth {
	return &engineHealth{
		pass: noPass{}, limit: time.Minute, engineDB: up, appDB: up,
		schema: func(context.Context) error { return nil }, log: quiet(),
	}
}

func probe(t *testing.T, h *engineHealth, method, path string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.handler().ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))
	return w.Code, w.Body.String()
}

// builtEngine is the engine of the role on the given database.
func builtEngine(t *testing.T, db *sql.DB) *compose.Built {
	t.Helper()
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil {
		t.Fatal(err)
	}
	ms, err := models.Open(t.Context(), cfg.Models)
	if err != nil {
		t.Fatal(err)
	}
	built, services, err := assemble(cfg, db, &sql.DB{}, ms, quiet())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeAssembled(built, services))
	return built
}

func TestHealthzTurnsRedWhileAPassIsStuckAndGreenAgainWhenItEnds(t *testing.T) {
	held := heldDB{entered: make(chan struct{}), release: make(chan struct{})}
	db := sql.OpenDB(held)
	defer func() { _ = db.Close() }()
	built := builtEngine(t, db)
	h := healthyEngine()
	h.pass, h.limit = built.Engine, time.Nanosecond

	if code, body := probe(t, h, http.MethodGet, "/healthz"); code != http.StatusOK {
		t.Fatalf("idle = %d %q, want 200", code, body)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = built.RunOnce(t.Context())
	}()
	<-held.entered
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, _ := probe(t, h, http.MethodGet, "/healthz")
		if code == http.StatusServiceUnavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a pass over its limit = %d, want 503", code)
		}
		time.Sleep(time.Millisecond)
	}
	close(held.release)
	<-done
	// The pass failed, which counts as finished: a database outage does not turn liveness red.
	if code, body := probe(t, h, http.MethodGet, "/healthz"); code != http.StatusOK {
		t.Errorf("after the pass ended = %d %q, want 200", code, body)
	}
}

func TestHealthzAllowsAPassUpToItsLimit(t *testing.T) {
	h := healthyEngine()
	h.pass, h.limit = passFor(time.Minute), time.Minute
	if code, _ := probe(t, h, http.MethodGet, "/healthz"); code != http.StatusOK {
		t.Errorf("at the limit = %d, want 200", code)
	}
	h.pass = passFor(time.Minute + 1)
	if code, _ := probe(t, h, http.MethodGet, "/healthz"); code != http.StatusServiceUnavailable {
		t.Errorf("over the limit = %d, want 503", code)
	}
}

func TestHealthzTurnsRedWhenTheWorkLoopHasStopped(t *testing.T) {
	h := healthyEngine()
	h.stopped.Store(true)
	if code, _ := probe(t, h, http.MethodGet, "/healthz"); code != http.StatusServiceUnavailable {
		t.Errorf("stopped loop = %d, want 503", code)
	}
}

func TestReadyzFailsForAnUnreachableDatabaseAndNeitherLeaksItNorTurnsHealthzRed(t *testing.T) {
	const url = "postgres://engine:not-a-real-password@127.0.0.1:1/robotelos?sslmode=disable&connect_timeout=1"
	down, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = down.Close() }()
	built := builtEngine(t, down)
	if _, err := built.RunOnce(t.Context()); err == nil {
		t.Fatal("a pass without a database must fail")
	}
	for name, set := range map[string]func(*engineHealth){
		"engine database":      func(h *engineHealth) { h.engineDB = down },
		"application database": func(h *engineHealth) { h.appDB = down },
		"schema": func(h *engineHealth) {
			h.schema = func(context.Context) error { return errors.New("dial " + url + ": refused") }
		},
	} {
		h := healthyEngine()
		h.pass = built.Engine
		set(h)
		code, body := probe(t, h, http.MethodGet, "/readyz")
		if code != http.StatusServiceUnavailable || !strings.Contains(body, name) {
			t.Errorf("%s: readyz = %d %q, want 503 naming it", name, code, body)
		}
		for _, leak := range []string{"postgres://", "not-a-real-password", "127.0.0.1", "refused", "dial"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s: the body leaks %q: %q", name, leak, body)
			}
		}
		if code, _ := probe(t, h, http.MethodGet, "/healthz"); code != http.StatusOK {
			t.Errorf("%s: healthz = %d, want 200", name, code)
		}
	}
	if code, body := probe(t, healthyEngine(), http.MethodGet, "/readyz"); code != http.StatusOK {
		t.Errorf("all up: readyz = %d %q, want 200", code, body)
	}
}

func TestReadyzBoundsItsChecksInTime(t *testing.T) {
	h := healthyEngine()
	bounded := false
	h.engineDB = pingFunc(func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		bounded = ok && time.Until(deadline) <= 5*time.Second
		return nil
	})
	probe(t, h, http.MethodGet, "/readyz")
	if !bounded {
		t.Error("the ping of readyz has no short deadline")
	}
}

func TestTheEngineHealthListenerServesOnlyTheTwoProbes(t *testing.T) {
	h := healthyEngine()
	for _, path := range []string{"/", "/metrics", "/debug/pprof/", "/healthz/x"} {
		if code, _ := probe(t, h, http.MethodGet, path); code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, code)
		}
	}
	if code, _ := probe(t, h, http.MethodPost, "/healthz"); code != http.StatusMethodNotAllowed {
		t.Errorf("POST /healthz = %d, want 405", code)
	}
}

func get(t *testing.T, url string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestTheEngineHealthListenerIsOptionalAndClosesWithoutLeftovers(t *testing.T) {
	before := runtime.NumGoroutine()
	addr, stop, err := startEngineHealth("", healthyEngine(), time.Second)
	if err != nil || addr != "" {
		t.Fatalf("no address = %q, %v; want no listener", addr, err)
	}
	stop()
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("goroutines without an address: %d, were %d", n, before)
	}

	addr, stop, err = startEngineHealth("127.0.0.1:0", healthyEngine(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if code := get(t, "http://"+addr+"/healthz"); code != http.StatusOK {
		t.Errorf("healthz = %d, want 200", code)
	}
	stop()
	if code := get(t, "http://"+addr+"/healthz"); code != 0 {
		t.Errorf("after stop healthz = %d, want no listener", code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			t.Fatalf("goroutines after stop: %d, were %d", runtime.NumGoroutine(), before)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestWithoutADiagnosticsAddressTheEngineStartsNoProfiler(t *testing.T) {
	// diag.Start switches mutex sampling on, so an unchanged fraction means no listener was started.
	before := runtime.SetMutexProfileFraction(-1)
	stop, err := startEngineDiag("", quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if during := runtime.SetMutexProfileFraction(-1); during != before {
		t.Errorf("mutex sampling = %d, want %d: a diagnostics listener was started", during, before)
	}
}

func takenAddr(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().String()
}

func TestAHealthAddressInUseIsAnError(t *testing.T) {
	if _, _, err := startEngineHealth(takenAddr(t), healthyEngine(), time.Second); err == nil || !strings.Contains(err.Error(), "health") {
		t.Errorf("got %v, want the health listener to fail on the taken port", err)
	}
}

// The role takes the diagnostics address from its configuration and opens it before anything else.
func TestTheEngineRoleStartsTheDiagnosticsListenerOfItsConfiguration(t *testing.T) {
	m := engineEnv()
	m["ROBOTELOS_ENGINE_DIAG_ADDR"] = takenAddr(t)
	cfg, err := LoadEngineConfig(env(m))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := runEngine(ctx, cfg, quiet()); err == nil || !strings.Contains(err.Error(), "start diagnostics") {
		t.Fatalf("got %v, want the diagnostics listener to fail on the taken port", err)
	}
}

func TestTheEngineListenersAreOffByDefaultAndReadFromTheEnvironment(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil || cfg.DiagAddr != "" || cfg.HTTPAddr != "" {
		t.Fatalf("defaults = %q %q, %v; want both off", cfg.DiagAddr, cfg.HTTPAddr, err)
	}
	m := engineEnv()
	m["ROBOTELOS_ENGINE_DIAG_ADDR"], m["ROBOTELOS_ENGINE_HTTP_ADDR"] = "127.0.0.1:6060", "0.0.0.0:8081"
	cfg, err = LoadEngineConfig(env(m))
	if err != nil || cfg.DiagAddr != "127.0.0.1:6060" || cfg.HTTPAddr != "0.0.0.0:8081" {
		t.Fatalf("set = %q %q, %v", cfg.DiagAddr, cfg.HTTPAddr, err)
	}
}

func TestABadEngineListenerSettingIsAConfigurationError(t *testing.T) {
	for key, values := range map[string][]string{
		"ROBOTELOS_ENGINE_DIAG_ADDR":  {"0.0.0.0:6060", ":6060", "192.0.2.1:6060", "nonsense"},
		"ROBOTELOS_ENGINE_HTTP_ADDR":  {"nonsense"},
		"ROBOTELOS_ENGINE_PASS_LIMIT": {"soon", "0s", "-1m"},
	} {
		for _, v := range values {
			m := engineEnv()
			m[key] = v
			_, err := build(env(m), quiet())
			var ce *ConfigError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), key) {
				t.Errorf("%s=%q: got %v, want a ConfigError naming it", key, v, err)
			}
		}
	}
}

func TestThePassLimitFollowsTheModelTimeoutAndIsAtLeastThirtyMinutes(t *testing.T) {
	for name, tc := range map[string]struct {
		timeout, limit string
		want           time.Duration
	}{
		"nothing set":          {"", "", 30 * time.Minute},
		"a short model call":   {"45s", "", 30 * time.Minute},
		"a long model call":    {"5m", "", 50 * time.Minute},
		"the operator decides": {"5m", "90s", 90 * time.Second},
	} {
		m := engineEnv()
		m["ROBOTELOS_MODELS_TIMEOUT"], m["ROBOTELOS_ENGINE_PASS_LIMIT"] = tc.timeout, tc.limit
		cfg, err := LoadEngineConfig(env(m))
		if err != nil || cfg.PassLimit != tc.want {
			t.Errorf("%s: limit = %v, %v; want %v", name, cfg.PassLimit, err, tc.want)
		}
	}
}
