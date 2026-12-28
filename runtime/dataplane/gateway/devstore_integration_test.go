//go:build integration && devtools

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// The variable reaches the store of a running gateway: the named operation takes at least that
// long, and the log says at start that it does.
func TestAGatewayStartedWithAStoreDelayIsSlowedAndSaysSo(t *testing.T) {
	const delay = 700 * time.Millisecond
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	var err error
	if cfg.devStore, err = loadDevStore(env(map[string]string{"ROBOTELOS_DEVTOOLS_STORE_DELAY": "create=700ms"})); err != nil {
		t.Fatal(err)
	}
	var log logBuffer
	g, err := Start(ctx(t), cfg, slog.New(slog.NewTextHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if got := log.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "operation=create") || !strings.Contains(got, "delay=700ms") {
		t.Errorf("log: %s", got)
	}
	c := connect(t, g, "alice-secret-token")
	started := time.Now()
	if _, err := c.CreateConversation(ctx(t), protocol.NewID("cmd"), "mock", "slow"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took < delay {
		t.Errorf("create took %s, want at least %s", took, delay)
	}
}
