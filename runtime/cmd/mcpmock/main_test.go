// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func env(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

func TestWithoutADatabaseTheMockServesItsDefaultTools(t *testing.T) {
	handler, closeFn, err := handlerFromEnv(t.Context(), env(nil))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health", http.NoBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("/health = %d, want 200", rec.Code)
	}
}

func TestTheDatabaseURLAndTheAccountGoTogether(t *testing.T) {
	for _, kv := range []map[string]string{
		{"MCP_MOCK_DATABASE_URL": "postgres://mock:secret@127.0.0.1:1/control"},
		{"MCP_MOCK_ACCOUNT": "00000000-0000-0000-0000-0000000000b1"},
	} {
		_, _, err := handlerFromEnv(t.Context(), env(kv))
		if err == nil || !strings.Contains(err.Error(), "MCP_MOCK_DATABASE_URL and MCP_MOCK_ACCOUNT") {
			t.Fatalf("env %v: err = %v, want both variables named", kv, err)
		}
	}
}

func TestTheDatabaseModeRefusesABadAccountAndAnUnreachableDatabaseWithoutThePassword(t *testing.T) {
	for name, c := range map[string]struct {
		kv   map[string]string
		want string
	}{
		"a bad account": {map[string]string{"MCP_MOCK_DATABASE_URL": "postgres://mock:secret@127.0.0.1:1/control", "MCP_MOCK_ACCOUNT": "b1"}, "not a UUID"},
		"no database": {map[string]string{
			"MCP_MOCK_DATABASE_URL": "postgres://mock:secret@127.0.0.1:1/control?connect_timeout=2",
			"MCP_MOCK_ACCOUNT":      "00000000-0000-0000-0000-0000000000b1",
		}, "cannot read the role"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := handlerFromEnv(t.Context(), env(c.kv))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("the error names the password: %v", err)
			}
		})
	}
}

func TestRunStopsWhenItsContextEndsAndReportsABadAddress(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, env(map[string]string{"MCP_MOCK_ADDR": "127.0.0.1:0"})) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run = %v, want a clean stop", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run did not stop with its context")
	}
	if err := run(t.Context(), env(map[string]string{"MCP_MOCK_ADDR": "256.0.0.1:bad"})); err == nil || !strings.Contains(err.Error(), "serve") {
		t.Fatalf("err = %v, want a serve error", err)
	}
	if err := run(t.Context(), env(map[string]string{"MCP_MOCK_ACCOUNT": "x"})); err == nil {
		t.Fatal("a half database setting was accepted")
	}
}
