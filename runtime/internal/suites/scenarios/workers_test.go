//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// slowFirst answers the first booking only after release is closed, and every other one at once.
func (w *world) slowFirst() (release chan struct{}, calls *atomic.Int32) {
	release, calls = make(chan struct{}), &atomic.Int32{}
	w.providers = map[string]engine.Provider{"restaurant.reserve": providerFunc(func(ctx context.Context, c engine.Call) (json.RawMessage, error) {
		if calls.Add(1) == 1 {
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return w.rest.Invoke(ctx, c)
	})}
	return release, calls
}

// A provider that is slow holds up the goal that waits for it and no other (robotelos/robotelos#1054): while the first person's booking
// is under way, a second conversation asks for a table and gets it. The slow booking stays with the worker that sent it.
func TestASlowBookingHoldsUpNobodyElse(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	w.workers = 2
	release, calls := w.slowFirst()
	w.start(w.engine("engine-1", engine.Hooks{}))
	first := w.converse()
	first.send("Book a table for two at 19:00")
	w.eventually("the slow booking to be under way", func() bool { return calls.Load() == 1 })

	w.converse().say("Book a table for two at 19:00", "Done:")
	// The slow call outlives the lease of its run. The other worker looks for work meanwhile, and does not take the run for one whose
	// engine died.
	w.eventually("the lease to run out", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE conversation_id = $1 AND lease_until < now() - interval '200 milliseconds'`, first.conv.ID()) == 1
	})
	w.converse().say("Book a table for two at 19:00", "Done:")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE conversation_id = $1 AND status = 'RUNNING' AND epoch = 1`, first.conv.ID()); n != 1 {
		t.Error("the slow booking was taken over or has ended")
	}
	close(release)
	first.hear("Done:")
	if n, calls := w.rest.Counts(); n != 3 || calls != 3 {
		t.Errorf("%d bookings in %d calls, want each made once", n, calls)
	}
}

// A schedule is on time while every worker is busy: its round is started, and waits for a worker only.
func TestABusyEngineStartsARoundOnTime(t *testing.T) {
	w := cancelWorld(t, ReserveAnswer)
	release, calls := w.slowFirst()
	defer close(release)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send("Book a table for two at 19:00")
	w.eventually("the slow booking to be under way", func() bool { return calls.Load() == 1 })

	w.standOn("std_busy", c.conv.ID(), "Book a table for two at 19:00", []string{"table/free"}, nil)
	w.observe(event("table/free", 1))
	w.eventually("the round to be started", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = 'std_busy' AND run_id IS NOT NULL`) == 1
	})
}
