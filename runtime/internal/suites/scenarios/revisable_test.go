//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// Issue #293, part B-i: a paused run is marked revisable only when it stopped for a business reason a revised plan could take up, after
// the person was told. Nothing resumes from the mark yet.

// revisableOf reads the mark of the only run.
func (w *world) revisableOf() string {
	return w.str(`SELECT revisable::text FROM robotelos_engine_runs`)
}

// Every table at 19:00 is refused with evidence that nothing was done: the run pauses revisable, after the person was told.
func TestARunRefusedWithEvidenceIsPausedRevisableAfterThePersonWasTold(t *testing.T) {
	w, p := evidenceTableWorld(t, map[int]bool{2: true, 3: true}, nil)
	o := obstest.New(t)
	w.telemetry = o.Providers
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if got := w.revisableOf(); got != "true" {
		t.Errorf("a refusal with evidence is revisable: %s", got)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key = 'r/stop/refused'`); got != "SUCCEEDED" {
		t.Errorf("the person was told before the mark was set: %s", got)
	}
	if got := w.codeOf("try_two") + "," + w.codeOf("try_three"); got != "FAILED/NOT_APPLIED,FAILED/NOT_APPLIED" {
		t.Errorf("both refusals carry their evidence: %s", got)
	}
	if p.seen(p.invoked, 2) != 1 || p.seen(p.invoked, 3) != 1 {
		t.Errorf("each branch was sent once: two %d, three %d", p.seen(p.invoked, 2), p.seen(p.invoked, 3))
	}
	if n := o.Count("robotelos.engine.pauses", "robotelos.pause.class", "revisable"); n != 1 {
		t.Errorf("one revisable pause is counted: %d", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("an attribute of a metric is not on the list: %v", bad)
	}
}

// waitlistRestaurant carries out every reservation, and the table is only on the waiting list: the step succeeded, the goal's criterion
// (a confirmed table) is not met.
type waitlistRestaurant struct{ *Restaurant }

func (r waitlistRestaurant) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	return json.RawMessage(`{"status":"waitlisted","reservation_id":"W-1"}`), nil
}

func (r waitlistRestaurant) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return json.RawMessage(`{"status":"waitlisted","reservation_id":"W-1"}`), true, nil
}

// The steps were carried out and the criteria are not met: the run stops as UNMET, not as a fault of ours, is revisable, and the person
// hears the fixed sentence when the model cannot write it.
func TestARunWhoseCriteriaAreUnmetIsPausedRevisableAndSaysSo(t *testing.T) {
	w := plannerWorld(t, TableForTwoOrThree)
	w.interp.On(askTable, InterpretWork)
	w.providers = map[string]engine.Provider{"restaurant.reserve": waitlistRestaurant{w.rest}, "taxi.book": w.taxi}
	w.narr.FailFor(narrator.KindWorkStopped)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask(askTable, "did not reach what you asked for")
	if !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "I did what was planned") }) {
		t.Errorf("the fixed sentence of UNMET was posted: %q", said)
	}
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key = 'r/stop/unmet'`); got != "SUCCEEDED" {
		t.Errorf("the stop is reported as UNMET: %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = 'r/stop/internal'`); n != 0 {
		t.Errorf("unmet criteria are not an internal fault: %d", n)
	}
	if got := w.str(`SELECT pause_reason FROM robotelos_engine_runs`); !strings.Contains(got, "criteria") {
		t.Errorf("the pause says that the criteria are not met: %q", got)
	}
	if got := w.revisableOf(); got != "true" {
		t.Errorf("unmet criteria with nothing in doubt are revisable: %s", got)
	}
}
