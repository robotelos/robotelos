// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// Issue #49: a run that went on past a refusal and then stops for another reason (an outcome that is not known, a binding that cannot be
// resolved) still names the steps it passed over in its stop report. The list is only extra data of the report: it never blocks the stop.
func TestStopSkippedNamesThePassedOverStepsOnEveryStopAfterARefusal(t *testing.T) {
	e := &Engine{cfg: Config{Catalog: noCatalog{}}}
	marked := func(key string) taskplanner.Step {
		return taskplanner.Step{Key: key, Capability: key + ".do", Input: []byte(`{}`), AfterRefusal: true}
	}
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "table", Capability: "table.do", Input: []byte(`{}`)},
		{Key: "taxi", Capability: "taxi.do", Input: []byte(`{}`)},
		marked("note"),
		{Key: "late", Capability: "late.do", Input: []byte(`{}`)},
	}}
	run := func(p *taskplanner.Plan, strategy string, states map[string]op) *runState {
		st := &runState{Plan: p, Ops: map[string]op{}}
		st.Request.Strategy = strategy
		for k, o := range states {
			o.Key = opKeyFor(p, "cap:"+k)
			st.Ops[o.Key] = o
		}
		return st
	}
	refused := op{Kind: "capability", State: steps.StateFailed, OutcomeCode: codeNotApplied}
	unknown := op{Kind: "capability", State: steps.StateUnknown, Attempt: 1}

	got := e.stopSkipped(run(plan, "", map[string]op{"table": refused, "note": unknown}))
	want := map[string]any{"skipped": []map[string]any{{"step": "taxi", "what": "taxi.do"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("an unknown outcome after a refusal: %v, want %v (never the unreached later step)", got, want)
	}
	if got := e.stopSkipped(run(plan, "", map[string]op{"table": unknown})); got != nil {
		t.Errorf("no refusal, nothing passed over: %v", got)
	}
	if got := e.stopSkipped(run(plan, steps.StrategyReact, map[string]op{"table": refused, "note": unknown})); got != nil {
		t.Errorf("a ReAct run has no plan steps to skip: %v", got)
	}
	if got := e.stopSkipped(&runState{Ops: map[string]op{}}); got != nil {
		t.Errorf("a run without a plan: %v", got)
	}
	open := &taskplanner.Plan{Steps: []taskplanner.Step{{Key: "ask", Capability: "ask.do", Input: []byte(`{}`), Open: []string{"x"}, AfterRefusal: true}}}
	if _, err := nextDecision(run(open, "", map[string]op{"ask": unknown})); err == nil {
		t.Fatal("the case must make the evaluation fail")
	}
	if got := e.stopSkipped(run(open, "", map[string]op{"ask": unknown})); got != nil {
		t.Errorf("an error of the evaluation omits the list and does not block the stop: %v", got)
	}
}

// Issue #49: every stop report of a run that went on past a refusal names the steps it passed over, whatever the reason of the stop, the
// refused booking references of resolve.go included, because stopWith adds the list itself; a plan with no marked step has no such key.
func TestStopReportDataCarriesTheSkippedStepsForEveryReason(t *testing.T) {
	e := &Engine{cfg: Config{Catalog: noCatalog{}}}
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "table", Capability: "table.do", Input: []byte(`{}`)},
		{Key: "taxi", Capability: "taxi.do", Input: []byte(`{}`)},
		{Key: "cancel", Capability: "cancel.do", Input: []byte(`{}`), AfterRefusal: true},
	}}
	run := func(p *taskplanner.Plan) *runState {
		st := &runState{Plan: p, Ops: map[string]op{}}
		k := opKeyFor(p, "cap:table")
		st.Ops[k] = op{Key: k, Kind: "capability", State: steps.StateFailed, OutcomeCode: codeNotApplied}
		return st
	}
	want := []map[string]any{{"step": "taxi", "what": "taxi.do"}}
	for _, why := range []string{stopBookingUnknown, stopBookingAmbiguous, stopBookingChanged, stopInternal} {
		data := e.stopData(context.Background(), run(plan), why, map[string]any{"bookings": []string{"b1"}})
		if !reflect.DeepEqual(data["skipped"], want) {
			t.Errorf("%s after a refusal: skipped = %v, want %v", why, data["skipped"], want)
		}
		if data["reason"] != why || data["bookings"] == nil {
			t.Errorf("%s: the reason and the extra data stay: %v", why, data)
		}
	}
	unmarked := &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "table", Capability: "table.do", Input: []byte(`{}`)},
		{Key: "taxi", Capability: "taxi.do", Input: []byte(`{}`)},
	}}
	if data := e.stopData(context.Background(), run(unmarked), stopBookingUnknown, nil); data["skipped"] != nil {
		t.Errorf("a plan without a marked step has no skipped key: %v", data)
	}
	if _, ok := e.stopData(context.Background(), run(unmarked), stopBookingUnknown, nil)["skipped"]; ok {
		t.Error("a plan without a marked step has no skipped key, not even an empty one")
	}
}
