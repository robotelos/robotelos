//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voicecatalog_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/voicecatalog"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

const syncLockKey = `hashtextextended('robotelos.voice-catalog.' || $1, 0)`

// advisoryElsewhere counts advisory lock entries (granted or waiting) of sessions other than holderPID, seen from the
// owner pool while the control pool still holds its idle connections. A backend that was waiting when its client went
// away only notices later, so the count is given two seconds to reach zero.
func advisoryElsewhere(t *testing.T, s *stack.Stack, holderPID int32) int {
	t.Helper()
	var n int
	for deadline := time.Now().Add(2 * time.Second); ; {
		if err := s.Env.Admin.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND pid <> $1`, holderPID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 || time.Now().After(deadline) {
			return n
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestACancelledWaitForTheSyncLockLeavesNoLockOnAPooledConnection(t *testing.T) {
	s := stack.New(t)
	svc, err := voicecatalog.New(s.Env.App, s.Env.Control, func(id string) bool { return id == adminID }, "")
	if err != nil {
		t.Fatal(err)
	}
	holder, err := s.Env.Admin.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	const name = "elevenlabs"
	if _, err := holder.Exec(context.Background(), `SELECT pg_advisory_lock(`+syncLockKey+`)`, name); err != nil {
		t.Fatal(err)
	}
	holderPID := int32(holder.Conn().PgConn().PID())

	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		_, err := svc.SyncProvider(ctx, voicecatalog.Admin{UserID: adminID}, partialProvider{})
		cancel()
		if err == nil {
			t.Fatal("the lock is held by another session: the sync must fail when its context ends")
		}
		if n := advisoryElsewhere(t, s, holderPID); n != 0 {
			t.Fatalf("round %d: %d advisory lock entries remain on control pool sessions after the cancelled wait", i, n)
		}
	}

	if _, err := holder.Exec(context.Background(), `SELECT pg_advisory_unlock(`+syncLockKey+`)`, name); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SyncProvider(s.Env.Ctx(), voicecatalog.Admin{UserID: adminID}, partialProvider{}); err != nil {
		t.Fatalf("with the lock free the sync must succeed: %v", err)
	}
	if n := advisoryElsewhere(t, s, holderPID); n != 0 {
		t.Fatalf("%d advisory locks remain after a successful sync", n)
	}
}

func TestASyncWaitingForTheSyncLockPastThePoolBoundFailsWithALockTimeout(t *testing.T) {
	s := stack.New(t)
	const bound = 300 * time.Millisecond
	svc, err := voicecatalog.New(s.Env.App, s.Env.Bounded(s.Env.Schema.Control, bound), func(id string) bool { return id == adminID }, "")
	if err != nil {
		t.Fatal(err)
	}
	holder, err := s.Env.Admin.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(context.Background(), `SELECT pg_advisory_lock(`+syncLockKey+`)`, "elevenlabs"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = holder.Exec(context.Background(), `SELECT pg_advisory_unlock(`+syncLockKey+`)`, "elevenlabs")
	}()
	start := time.Now()
	_, err = svc.SyncProvider(s.Env.Ctx(), voicecatalog.Admin{UserID: adminID}, partialProvider{})
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want a classified lock timeout (platformapi maps it to Unavailable)", err)
	}
	if d := time.Since(start); d < bound || d > bound+3*time.Second {
		t.Fatalf("returned after %v, want about %v", d, bound)
	}
}
