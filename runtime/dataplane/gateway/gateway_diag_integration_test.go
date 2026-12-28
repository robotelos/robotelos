//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func status(t *testing.T, url string) int {
	t.Helper()
	c := http.Client{Timeout: 10 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// With a diagnostics address the gateway serves pprof there and only there: the public port
// answers 404 for the same path, and the listener ends with the gateway.
func TestGatewayServesProfilesOnItsOwnListenerOnly(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.DiagAddr = "127.0.0.1:0"
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = g.Close()
		}
	})
	if g.DiagAddr == "" {
		t.Fatal("the gateway did not report the diagnostics address")
	}
	if code := status(t, "http://"+g.DiagAddr+"/debug/pprof/heap"); code != http.StatusOK {
		t.Fatalf("pprof on the diagnostics listener: %d", code)
	}
	if code := status(t, g.SSEURL+"/debug/pprof/heap"); code != http.StatusNotFound {
		t.Fatalf("pprof on the public port: %d, want 404", code)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	if c, err := net.DialTimeout("tcp", g.DiagAddr, time.Second); err == nil {
		_ = c.Close()
		t.Fatal("the diagnostics listener outlived the gateway")
	}
}

// Without an address there is no profiler at all.
func TestGatewayHasNoProfilerByDefault(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, err := Start(ctx(t), config(t, sd), logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if g.DiagAddr != "" {
		t.Fatalf("diagnostics address %q without a configuration", g.DiagAddr)
	}
	if code := status(t, g.SSEURL+"/debug/pprof/heap"); code != http.StatusNotFound {
		t.Fatalf("pprof on the public port: %d, want 404", code)
	}
}
