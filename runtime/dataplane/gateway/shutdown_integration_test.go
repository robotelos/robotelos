//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// A query that never returns holds a connection of the data pool, so the pool's Close waits for it. The gateway close
// abandons that close within the close bound, counted from the end of the server phases, and names the pool in its
// error and its log (issue #216).
func TestGatewayCloseAbandonsADataPoolHeldByAStuckQuery(t *testing.T) {
	data := platformtest.NewDataDB(t)
	pool, err := openDataPool(t.Context(), data.AppURL, 2)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The stuck query: it holds the acquired connection until the test ends it. Registered after NewDataDB, so it
	// runs before the database is dropped.
	queryCtx, endQuery := context.WithCancel(context.Background())
	queryDone := make(chan struct{})
	go func() {
		defer close(queryDone)
		_, _ = conn.Exec(queryCtx, `SELECT pg_sleep(600)`)
		conn.Release()
	}()
	t.Cleanup(func() { endQuery(); <-queryDone })

	var logs bytes.Buffer
	const server, closing = 3 * time.Second, time.Second
	g := &Gateway{logger: slog.New(slog.NewTextHandler(&logs, nil)), dataPool: pool, shutdownServer: server, shutdownClose: closing}
	start := time.Now()
	err = g.Close()
	elapsed := time.Since(start)
	if elapsed >= server {
		t.Fatalf("the gateway close took %v, want about the close bound of %v, not the server bound plus it", elapsed, closing)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "data database pool") {
		t.Fatalf("Close = %v, want a deadline error naming the data database pool", err)
	}
	if !strings.Contains(logs.String(), "data database pool") {
		t.Errorf("log %q, want the abandoned pool close named", logs.String())
	}
}
