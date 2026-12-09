//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// dueAndLocked makes one canary due and holds its deployment target lock in a second session.
func dueAndLocked(t *testing.T) (f fixture, release func()) {
	t.Helper()
	f = newFixture(t)
	a, _ := f.stableAndNext(t)
	f.applyStrategy(t, a, "dev", 2, timed(10*time.Minute, 0), false, nil)
	f.age(t, a, 11*time.Minute)
	ctx := f.env.Ctx()
	var envID string
	if err := f.env.Admin.QueryRow(ctx, `SELECT environment_id::text FROM agent_rollouts WHERE agent_id = $1`, a.ID).Scan(&envID); err != nil {
		t.Fatal(err)
	}
	holder, err := f.env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, a.ID, envID); err != nil {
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
	return f, release
}

func TestAdvancingACanaryWaitingForTheTargetLockTimesOutWithinTheBound(t *testing.T) {
	const bound = 400 * time.Millisecond
	f, _ := dueAndLocked(t)
	start := time.Now()
	res, err := deploy.AdvanceDue(f.env.Ctx(), f.env.Bounded(f.env.Schema.Control, bound), time.Now(), 100)
	elapsed := time.Since(start)
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if res.Advanced != 0 {
		t.Fatalf("advanced %d although the target was locked", res.Advanced)
	}
	if elapsed < bound/2 || elapsed > bound+3*time.Second {
		t.Fatalf("returned after %v, want about %v", elapsed, bound)
	}
}

func TestAdvancingACanarySucceedsWhenTheHolderReleasesBeforeTheBound(t *testing.T) {
	const bound = 3 * time.Second
	f, release := dueAndLocked(t)
	time.AfterFunc(bound-time.Second, release)
	res, err := deploy.AdvanceDue(f.env.Ctx(), f.env.Bounded(f.env.Schema.Control, bound), time.Now(), 100)
	if err != nil || res.Advanced != 1 {
		t.Fatalf("res = %+v, err = %v, want one step advanced", res, err)
	}
}
