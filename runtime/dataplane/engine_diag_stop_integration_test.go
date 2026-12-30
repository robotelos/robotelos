//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// syncBuffer is a log sink the closes left behind may still write to.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// hangingDiag replaces the profiler start with one whose close hangs until the test ends, and returns how many times the
// close was started.
func hangingDiag(t *testing.T) func() int {
	t.Helper()
	release := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	orig := engineDiagStart
	engineDiagStart = func(string, *slog.Logger) (func(), error) {
		return func() {
			mu.Lock()
			calls++
			mu.Unlock()
			<-release
		}, nil
	}
	t.Cleanup(func() { engineDiagStart = orig; close(release) })
	return func() int { mu.Lock(); defer mu.Unlock(); return calls }
}

// A profiler close that the bounded stop left behind is not waited for a second time: the role returns after the one close
// bound and logs the profiler once, on the failed start as on the normal stop. No t.Parallel: the test replaces a package
// variable.
func TestAProfilerCloseLeftBehindIsNotWaitedForAgain(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	for name, healthAddr := range map[string]func(*testing.T) string{
		"health start fails": takenAddr,
		"normal stop":        freeAddr,
	} {
		t.Run(name, func(t *testing.T) {
			calls := hangingDiag(t)
			addr := healthAddr(t)
			cfg, _ := taggedEngineConfig(t, sd.Engine, sd.App, map[string]string{
				"ROBOTELOS_ENGINE_HTTP_ADDR":              addr,
				"ROBOTELOS_ENGINE_SHUTDOWN_CLOSE_TIMEOUT": "400ms",
			})
			logs := &syncBuffer{}
			logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			errc := make(chan error, 1)
			go func() { errc <- runEngine(ctx, cfg, logger) }()
			if name == "normal stop" {
				waitFor(t, "http://"+addr+"/readyz")
				cancel()
			}
			select {
			case err := <-errc:
				if err == nil || !strings.Contains(err.Error(), "profiler listener") {
					t.Fatalf("runEngine = %v, want the profiler close named", err)
				}
			case <-time.After(30 * time.Second):
				t.Fatal("the engine role did not return")
			}
			if n := strings.Count(logs.String(), "step=\"profiler listener\""); n != 1 {
				t.Errorf("the profiler close was logged as left behind %d times, want once:\n%s", n, logs.String())
			}
			if n := calls(); n != 1 {
				t.Errorf("the profiler close started %d times, want once", n)
			}
		})
	}
}
