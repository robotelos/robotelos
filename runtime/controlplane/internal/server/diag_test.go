// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/platform/roles"
)

func listening(t *testing.T, addr string) bool {
	t.Helper()
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func TestRunProfiledServesPprofWhileTheRolesRunAndClosesIt(t *testing.T) {
	addr := freeAddr(t)
	status := 0
	role := roles.Role{Name: "fake", Run: func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/debug/pprof/goroutine?debug=1", http.NoBody)
		if err != nil {
			return fmt.Errorf("build pprof request: %w", err)
		}
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			return fmt.Errorf("get pprof: %w", err)
		}
		status = resp.StatusCode
		if err := resp.Body.Close(); err != nil {
			return fmt.Errorf("close pprof response: %w", err)
		}
		return nil
	}}
	// The role ends on its own, which roles.Run reports as an error: only the listener matters here.
	err := runProfiled(t.Context(), addr, []roles.Role{role}, quiet())
	if status != http.StatusOK {
		t.Fatalf("pprof while the roles run = %d (%v), want 200", status, err)
	}
	if listening(t, addr) {
		t.Error("the diagnostics listener is still open after the roles stopped")
	}
}

func TestRunProfiledStartsNoListenerWithoutAnAddress(t *testing.T) {
	before := runtime.SetMutexProfileFraction(-1)
	during := -1
	// diag.Start switches mutex sampling on, so an unchanged fraction means no listener was started.
	role := roles.Role{Name: "fake", Run: func(context.Context) error {
		during = runtime.SetMutexProfileFraction(-1)
		return nil
	}}
	_ = runProfiled(t.Context(), "", []roles.Role{role}, quiet())
	if during != before {
		t.Errorf("mutex sampling while the roles run = %d, want %d: a diagnostics listener was started", during, before)
	}
}

func TestBuildRefusesADiagnosticsAddressThatIsNotLoopback(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:6060", ":6060", "192.0.2.1:6060", "nonsense"} {
		_, _, err := build(env(map[string]string{"ROBOTELOS_CONTROLPLANE_DIAG_ADDR": addr}), quiet())
		if !isConfigError(err) || !strings.Contains(err.Error(), "ROBOTELOS_CONTROLPLANE_DIAG_ADDR") {
			t.Errorf("%q: got %v, want a ConfigError naming ROBOTELOS_CONTROLPLANE_DIAG_ADDR", addr, err)
		}
	}
	if _, _, err := build(env(map[string]string{"ROBOTELOS_CONTROLPLANE_DIAG_ADDR": "127.0.0.1:6060"}), quiet()); err != nil {
		t.Errorf("a loopback address: %v", err)
	}
}

// Run must take the address from the environment: with the port taken, it cannot start.
func TestRunStartsTheDiagnosticsListenerOfTheEnvironment(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	flush, err := Run(ctx, env(map[string]string{"ROBOTELOS_CONTROLPLANE_DIAG_ADDR": ln.Addr().String(), ShutdownTelemetryVar: "3s"}), quiet())
	if err == nil || !strings.Contains(err.Error(), "start diagnostics") {
		t.Fatalf("got %v, want the diagnostics listener to fail on the taken port", err)
	}
	// A failure while running is not a configuration failure: the configured flush bound is returned.
	if flush != 3*time.Second {
		t.Errorf("flush bound = %v, want the configured 3s", flush)
	}
}
