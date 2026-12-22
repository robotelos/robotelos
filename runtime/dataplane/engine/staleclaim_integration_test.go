//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"strconv"
	"testing"
)

// A lease that was never given back makes a running run claimable once it ends, whatever its wake time (robotelos/robotelos#781): the
// engine died in it after a command woke it. Nothing else becomes claimable: not a lease that still holds, not a run that was released,
// not a paused run without a stop, and not a run parked for an operator.
func TestAStaleLeaseIsClaimedOnceAndNothingElseWithIt(t *testing.T) {
	r := newClassRig(t)
	set := func(id, sql string) {
		t.Helper()
		if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_runs SET `+sql+` WHERE run_id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	later := `wake_at = now() + interval '30 minutes'`
	dead := r.run("dead", ClassInteractive, 0)
	set(dead, later+`, owner = 'engine-gone', lease_until = now() - interval '1 second'`)
	never := r.run("never", ClassInteractive, 0)
	set(never, `wake_at = NULL, owner = 'engine-gone', lease_until = now() - interval '1 second'`)
	held := r.run("held", ClassInteractive, 0)
	set(held, later+`, owner = 'engine-live', lease_until = now() + interval '1 minute'`)
	released := r.run("released", ClassInteractive, 0)
	set(released, later+`, owner = '', lease_until = NULL`)
	paused := r.run("paused", ClassInteractive, 0)
	set(paused, `status = 'PAUSED', wake_at = NULL, owner = 'engine-gone', lease_until = now() - interval '1 second'`)
	parked := r.run("parked", ClassInteractive, 0)
	set(parked, later+`, owner = 'engine-gone', lease_until = now() - interval '1 second', crash_streak = `+strconv.Itoa(parkAfter(0)))

	e := r.engine("engine-A")
	all := []string{dead, never, held, released, paused, parked}
	got := map[string]bool{}
	for range 4 {
		if id := r.claimOne(e, all...); id != "" {
			if got[id] {
				t.Errorf("%s was claimed twice", id)
			}
			got[id] = true
		}
	}
	if len(got) != 2 || !got[dead] || !got[never] {
		t.Fatalf("claimed %v, want the two runs whose engine died (%s, %s) and nothing else", got, dead, never)
	}
}
