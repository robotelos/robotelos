// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/testkit"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func status(t *testing.T, url string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func waitFor(t *testing.T, url string) {
	t.Helper()
	testkit.WaitFor(t, 20*time.Second, func() bool { return status(t, url) == http.StatusOK }, url, " did not answer 200 in time")
}

// Without a database the executions role serves liveness only, as the program did before roles
// existed, and it ends cleanly when the context ends.
func TestExecutionsRoleWithoutADatabaseServesLivenessOnly(t *testing.T) {
	addr := freeAddr(t)
	runCtx, stop := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- runErr(Run(runCtx, env(map[string]string{"ROBOTELOS_HTTP_ADDR": addr}), quiet())) }()
	waitFor(t, "http://"+addr+"/healthz")
	stop()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("a clean stop returned %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal(errors.New("the control plane did not stop"))
	}
	if status(t, "http://"+addr+"/healthz") != 0 {
		t.Fatal("liveness still answers after the stop")
	}
}

// The liveness-only executions role stops its HTTP server within ROBOTELOS_SHUTDOWN_EXECUTIONS_HTTP_TIMEOUT: a
// connection that never sends a request holds http.Server.Shutdown for about 5 s, and the role must not wait that out.
func TestExecutionsRoleBoundsItsLivenessShutdown(t *testing.T) {
	addr := freeAddr(t)
	runCtx, stop := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() {
		errc <- runErr(Run(runCtx, env(map[string]string{
			"ROBOTELOS_HTTP_ADDR": addr, "ROBOTELOS_SHUTDOWN_EXECUTIONS_HTTP_TIMEOUT": "300ms",
		}), quiet()))
	}()
	waitFor(t, "http://"+addr+"/healthz")
	silent, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = silent.Close() }()
	started := time.Now()
	stop()
	select {
	case err := <-errc:
		if took := time.Since(started); took > 3*time.Second {
			t.Fatalf("the role stopped after %s, want about its 300ms HTTP bound", took)
		}
		if err == nil || !strings.Contains(err.Error(), "executions HTTP") {
			t.Fatalf("got %v, want the overrun of the executions HTTP Shutdown as an error", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the control plane did not stop")
	}
}
