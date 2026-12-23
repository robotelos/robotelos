//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Issue #49, step one: after a refused step, a later step still runs when its plan step is marked (Step.AfterRefusal), every step it
// depends on succeeded and it needs no approval. Nothing in production sets the mark yet, so the plan is marked by hand here, after it
// was adopted and before its first step is sent: the run is crashed at the plan's progress line, which comes before any step.

// tripNoEdge is TripProposal without the taxi's dependency on the table.
var tripNoEdge = strings.Replace(TripProposal, `"dependsOn": ["reserve"]`, `"dependsOn": []`, 1)

// markedTrip starts a trip whose table is refused with evidence, crashes the engine before the first step, marks the taxi to run
// after a refusal and starts a second engine with the given hooks.
func markedTrip(t *testing.T, proposal string, hooks engine.Hooks) (*world, *evidenceRestaurantByParty) {
	t.Helper()
	w := newWorld(t, proposal)
	w.interp.On(tripTurn, InterpretWork)
	p := &evidenceRestaurantByParty{Restaurant: w.rest, refuse: map[int]bool{2: true}}
	w.providers = map[string]engine.Provider{"restaurant.reserve": p, "taxi.book": w.taxi}
	a := w.start(w.engine("engine-A", crashAt("p/", false)))
	conv, err := w.client.Start(w.ctx, "concierge", "Trip")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for range conv.Ephemeral() {
		}
	}()
	w.eventually("the listener to be recorded", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_presence WHERE ephemeral`) >= 1
	})
	if err := conv.Send(w.ctx, tripTurn); err != nil {
		t.Fatal(err)
	}
	w.crashed(a)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); n != 0 {
		t.Fatalf("a step was made before the plan was marked: %d", n)
	}
	var raw string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT plan::text FROM robotelos_engine_runs`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var plan taskplanner.Plan
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		t.Fatal(err)
	}
	if plan, err = plan.WithStepAfterRefusal("taxi"); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(plan)
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET plan = $1::json`, string(out)); err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-B", hooks))
	return w, p
}

// stopData is the data of the first work.stopped fact the narrator was given.
func (w *world) stopData() map[string]any {
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindWorkStopped {
				return f.Data
			}
		}
	}
	return nil
}

func (w *world) pausedRefused() {
	w.t.Helper()
	w.eventually("the run to stop as refused", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason <> ''`) == 1
	})
}

func TestAfterRefusal_AMarkedStepWithoutTheEdgeRunsAndTheReportListsWhatWasDone(t *testing.T) {
	w, p := markedTrip(t, tripNoEdge, engine.Hooks{})
	w.pausedRefused()
	if got := w.codeOf("reserve"); got != "FAILED/NOT_APPLIED" {
		t.Errorf("the table was refused with evidence: %s", got)
	}
	if _, inv := w.taxi.Counts(); inv != 1 {
		t.Errorf("the marked taxi was sent once: %d", inv)
	}
	if p.seen(p.invoked, 2) != 1 {
		t.Errorf("the refused table was sent once: %d", p.seen(p.invoked, 2))
	}
	d := w.stopData()
	if d == nil || d["reason"] != "REFUSED" || d["skipped"] != nil {
		t.Errorf("the report is a refusal and skips nothing: %v", d)
	}
	if effects, _ := d["effects"].([]any); len(effects) != 1 {
		t.Errorf("the report lists the taxi as done: %v", d["effects"])
	}
}

func TestAfterRefusal_AMarkedStepThatDependsOnTheRefusedOneIsSkippedAndListed(t *testing.T) {
	w, _ := markedTrip(t, TripProposal, engine.Hooks{})
	w.pausedRefused()
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("the taxi waits for the table and was sent: %d", inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/taxi'`); n != 0 {
		t.Errorf("an Operation was made for the skipped taxi: %d", n)
	}
	d := w.stopData()
	skipped, _ := d["skipped"].([]any)
	if len(skipped) != 1 || !strings.Contains(string(mustJSON(t, skipped)), `"step":"taxi"`) {
		t.Errorf("the report lists the skipped taxi: %v", d)
	}
}

// A crash after the marked step was sent and before its result was recorded: the second engine looks it up, sends nothing twice and
// makes the same Operations.
func TestAfterRefusal_ARestartInTheMiddleSendsNothingTwice(t *testing.T) {
	w, p := markedTrip(t, tripNoEdge, crashAt("c/", true))
	w.eventually("the second engine to crash after the first step", func() bool { return p.seen(p.invoked, 2) == 1 })
	w.start(w.engine("engine-C", engine.Hooks{}))
	w.pausedRefused()
	if _, inv := w.taxi.Counts(); inv != 1 {
		t.Errorf("the taxi was sent %d times", inv)
	}
	if p.seen(p.invoked, 2) != 1 {
		t.Errorf("the table was sent %d times", p.seen(p.invoked, 2))
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); n != 2 {
		t.Errorf("%d step Operations, want 2", n)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
