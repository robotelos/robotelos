// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testkit"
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
