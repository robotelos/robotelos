//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// lockedSession opens the fleet's observation session, locks its row in a second session and returns what a report needs.
func lockedSession(t *testing.T, bound time.Duration) (report func() error, release func()) {
	t.Helper()
	s, tn, fleet, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	first := []fleetsync.StatusReport{status(tn.Account.ID, agents[0], 1, "Ready", digests[0])}
	if _, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "epoch-a", 1, first); err != nil {
		t.Fatal(err)
	}
	holder, err := s.Env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT 1 FROM fleet_observation_sessions WHERE fleet_id = $1 FOR UPDATE`, fleet); err != nil {
		t.Fatal(err)
	}
	done := false
	release = func() {
		if !done {
			done = true
			_ = holder.Rollback(ctx)
		}
	}
	t.Cleanup(release)
	next := []fleetsync.StatusReport{status(tn.Account.ID, agents[0], 1, "Degraded", digests[0])}
	co, err := fleetsync.New(s.Env.Bounded(s.Env.Schema.Control, bound), s.Env.Bounded(s.Env.Schema.Fleet, bound))
	if err != nil {
		t.Fatal(err)
	}
	return func() error {
		_, err := co.ReportStatusSeq(ctx, fleet, "epoch-a", 2, next)
		return err
	}, release
}

func TestAReportWaitingForTheSessionRowTimesOutWithinTheBound(t *testing.T) {
	const bound = 400 * time.Millisecond
	report, _ := lockedSession(t, bound)
	start := time.Now()
	err := report()
	elapsed := time.Since(start)
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if elapsed < bound/2 || elapsed > bound+3*time.Second {
		t.Fatalf("returned after %v, want about %v", elapsed, bound)
	}
}

func TestAReportSucceedsWhenTheHolderReleasesBeforeTheBound(t *testing.T) {
	const bound = 3 * time.Second
	report, release := lockedSession(t, bound)
	time.AfterFunc(bound-time.Second, release)
	if err := report(); err != nil {
		t.Fatalf("err = %v, want success: the holder released 1s before the bound", err)
	}
}
