//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// TableAndWalk books a table, and then asks the way, which does not depend on the table (the steps run in the order they are written).
const TableAndWalk = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table at 19:00 or 20:00 and a way there"},
  "steps":[{"key":"table","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
           {"key":"walk","capability":"route.walk","input":{"to":"the restaurant"}}]}`

// repinned is the transport catalog with one capability at another version.
func repinned(t *testing.T, id, version string) *taskplanner.Registry {
	t.Helper()
	defs := transportCatalog(t).List()
	for i := range defs {
		if defs[i].ID == id {
			defs[i].Version = version
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// A change of the work pins the capabilities anew. A step that was sent without a question keeps its Operation, whatever the new
// version is: it is not sent a second time, and the run goes on as with an unchanged version.
func TestAnExecutedStepIsNotSentAgainWhenAChangePinsANewVersion(t *testing.T) {
	w, walk, _ := replanWorld(t, TableThenTaxi, OnFootInstead)
	w.catalog = repinned(t, "restaurant.reserve", "1")
	// The engines are driven pass by pass, so that the change is made by the one with the new catalog and no other.
	e := w.engine("engine-1", engine.Hooks{})
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, askToGo); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the question about the taxi", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 1
	})
	if r, inv := w.rest.Counts(); r != 1 || inv != 1 {
		t.Fatalf("the table was reserved before the question: %d, %d", r, inv)
	}

	w.catalog = repinned(t, "restaurant.reserve", "2")
	e = w.engine("engine-2", engine.Hooks{})
	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status NOT IN ('RUNNING', 'WAITING')`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "COMPLETED" {
		t.Errorf("the run is %s", got)
	}
	if r, inv := w.rest.Counts(); r != 1 || inv != 1 {
		t.Errorf("the table was reserved %d, invoked %d times, want once", r, inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); n != 1 {
		t.Errorf("%d Operations for the table, want one", n)
	}
	if n := walk.calls.Load(); n != 1 {
		t.Errorf("the way on foot once: %d", n)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("goal %s", got)
	}
}

// A change of a fact keeps a step that nobody has sent although its Operation exists. If the step is pinned anew, the old Operation
// is cancelled and never sent, and only the one of the new pin is.
func TestAStepNeverSentIsSentOnlyWithItsNewPinAfterAChange(t *testing.T) {
	w, walk, _ := replanWorld(t, TableAndWalk, LaterTable)
	w.catalog = repinned(t, "route.walk", "1")
	var once sync.Once
	a := w.start(w.engine("engine-A", engine.Hooks{AfterIntent: func(key string) error {
		var err error
		if strings.HasPrefix(key, "c/") && strings.HasSuffix(key, "/walk") {
			once.Do(func() { err = engine.ErrCrash })
		}
		return err
	}}))
	w.ask(askToGo, "On it")
	w.crashed(a)
	old := w.str(`SELECT op_key FROM robotelos_engine_operations WHERE capability = 'route.walk'`)
	if got := w.str(`SELECT state || '/' || attempt FROM robotelos_engine_operations WHERE op_key = $1`, old); got != "AUTHORIZED/0" {
		t.Fatalf("the way was to be recorded and never sent: %s", got)
	}
	// Recorded before another engine runs: an engine that ran first would send the step.
	if err := w.factChanged("table.status", "confirmed", "cancelled", "evt_gone"); err != nil {
		t.Fatal(err)
	}
	w.catalog = repinned(t, "route.walk", "2")
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT state || '/' || attempt FROM robotelos_engine_operations WHERE op_key = $1`, old); got != "CANCELLED/0" {
		t.Errorf("the Operation of the old pin is %s", got)
	}
	if n := walk.calls.Load(); n != 1 {
		t.Errorf("the way was asked for %d times, want once", n)
	}
	if got := w.str(`SELECT string_agg(state, ',' ORDER BY state) FROM robotelos_engine_operations WHERE capability = 'route.walk'`); got != "CANCELLED,SUCCEEDED" {
		t.Errorf("the Operations of the way: %s", got)
	}
}
