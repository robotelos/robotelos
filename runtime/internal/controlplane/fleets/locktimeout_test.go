//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleets_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

var poolSpec = fleets.PoolSpec{Name: "default", Profile: json.RawMessage(`{"size":"small"}`), ReplicasMin: 1, ReplicasMax: 2}

// lockedPool creates a fleet with one pool, locks the pool's row in a second session and returns the fleet id and the release.
func lockedPool(t *testing.T, bound time.Duration) (*fleets.Service, string, func()) {
	t.Helper()
	s, svc := newService(t)
	ctx := s.Env.Ctx()
	f, err := svc.CreateFleet(ctx, admin, "nonprod-1", "nonprod")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PutRuntimePool(ctx, admin, f.ID, poolSpec); err != nil {
		t.Fatal(err)
	}
	holder, err := s.Env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT 1 FROM runtime_pool_intents WHERE fleet_id = $1 FOR UPDATE`, f.ID); err != nil {
		t.Fatal(err)
	}
	done := false
	release := func() {
		if !done {
			done = true
			_ = holder.Rollback(ctx)
		}
	}
	t.Cleanup(release)
	bounded, err := fleets.New(s.Env.Bounded(s.Env.Schema.Control, bound), func(userID string) bool { return userID == adminID })
	if err != nil {
		t.Fatal(err)
	}
	return bounded, f.ID, release
}

func TestAFleetTransactionWaitingForARowTimesOutWithinTheBound(t *testing.T) {
	const bound = 400 * time.Millisecond
	svc, fleetID, _ := lockedPool(t, bound)
	changed := poolSpec
	changed.ReplicasMax = 3
	start := time.Now()
	_, err := svc.PutRuntimePool(t.Context(), admin, fleetID, changed)
	elapsed := time.Since(start)
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if elapsed < bound/2 || elapsed > bound+3*time.Second {
		t.Fatalf("returned after %v, want about %v", elapsed, bound)
	}
}

func TestAFleetTransactionSucceedsWhenTheHolderReleasesBeforeTheBound(t *testing.T) {
	const bound = 3 * time.Second
	svc, fleetID, release := lockedPool(t, bound)
	time.AfterFunc(bound-time.Second, release)
	changed := poolSpec
	changed.ReplicasMax = 3
	if _, err := svc.PutRuntimePool(t.Context(), admin, fleetID, changed); err != nil {
		t.Fatalf("err = %v, want success: the holder released 1s before the bound", err)
	}
}
