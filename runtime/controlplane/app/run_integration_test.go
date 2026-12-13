//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controlplaneapp

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// logSink is a log sink the running role writes to while the test reads it.
type logSink struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *logSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *logSink) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A role that runs until its context ends stops cleanly: run returns 0 and logs no failure.
func TestRunExitsZeroAfterTheReconcilerStopsCleanly(t *testing.T) {
	env := platformtest.New(t)
	t.Setenv("ROBOTELOS_CONTROLPLANE_ROLES", "reconciler")
	t.Setenv("ROBOTELOS_CONTROL_DATABASE_URL", env.Schema.Control)
	t.Setenv("ROBOTELOS_SHUTDOWN_TELEMETRY_TIMEOUT", "3s")
	logs := &logSink{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type result struct {
		code  int
		flush time.Duration
	}
	done := make(chan result, 1)
	go func() {
		code, flush := run(ctx, slog.New(slog.NewJSONHandler(logs, nil)))
		done <- result{code, flush}
	}()
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(logs.String(), "reconciler role running") {
		select {
		case r := <-done:
			t.Fatalf("run ended with %d before the reconciler ran; log %q", r.code, logs.String())
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("the reconciler did not start within 30s; log %q", logs.String())
		}
	}
	cancel()
	select {
	case r := <-done:
		if r.code != 0 || r.flush != 3*time.Second {
			t.Fatalf("run() = %d, %v; want 0 and the configured 3s flush; log %q", r.code, r.flush, logs.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("run did not return within 30s of the cancel")
	}
	if strings.Contains(logs.String(), "control plane stopped") {
		t.Errorf("a clean stop logged a failure: %q", logs.String())
	}
}
