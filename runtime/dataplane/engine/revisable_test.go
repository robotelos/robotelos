// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A run is revisable only after a business stop that a revised plan could take up: a refusal with evidence that nothing was done, or
// criteria that were not met, after the person was told, with no effect in doubt and no stop of the person (robotelos/robotelos#293).
func TestRevisableStopIsOnlyABusinessStopWithNothingInDoubt(t *testing.T) {
	refused := op{Key: "c/aaaaaaaa/book", Kind: "capability", State: steps.StateFailed, OutcomeCode: codeNotApplied, Attempt: 1}
	done := op{Key: "c/bbbbbbbb/search", Kind: "capability", State: steps.StateSucceeded, Attempt: 1}
	told := func(why string) op {
		return op{Key: "r/stop/" + lower(why), Kind: "capability", State: steps.StateSucceeded, Attempt: 1}
	}
	run := func(why string, ops ...op) *runState {
		st := &runState{Plan: &taskplanner.Plan{}, Ops: map[string]op{}, PlanRevision: 1}
		for _, o := range append(ops, told(why)) {
			st.Ops[o.Key] = o
		}
		return st
	}
	cases := []struct {
		name string
		st   *runState
		why  string
		want bool
	}{
		{"a refusal with evidence, reported", run(stopRefused, done, refused), stopRefused, true},
		{"criteria unmet after every step succeeded", run(stopUnmet, done), stopUnmet, true},
		{"a search found nothing", run(stopNothingFound, done), stopNothingFound, true},
		{"criteria unmet after a refused branch", run(stopUnmet, done, refused), stopUnmet, true},
		// engine.go: a failed plan sets stopRefused even when the failed step carries no NOT_APPLIED.
		{"a refused-class stop whose failed step has no evidence", run(stopRefused, done,
			op{Key: "c/cccccccc/book", Kind: "capability", State: steps.StateFailed, Attempt: 1}), stopRefused, false},
		// engine.go: operation_failed is also raised with stopInternal for a failed Operation outside the plan.
		{"operation_failed raised as internal", run(stopInternal, refused), stopInternal, false},
		{"a refused-class stop with no failed step", run(stopRefused, done), stopRefused, false},
		{"a failed Operation outside the plan", run(stopRefused, refused,
			op{Key: "r/progress-x", Kind: "capability", State: steps.StateFailed}), stopRefused, false},
		{"a failed progress line does not count", run(stopRefused, refused,
			op{Key: "p/1", Kind: "capability", State: steps.StateFailed}), stopRefused, true},
		{"an unknown outcome", run(stopRefused, refused,
			op{Key: "c/dddddddd/pay", Kind: "capability", State: steps.StateUnknown, Attempt: 1}), stopRefused, false},
		{"a step being sent", run(stopRefused, refused,
			op{Key: "c/dddddddd/pay", Kind: "capability", State: steps.StateDispatching, Attempt: 1}), stopRefused, false},
		{"a step authorized after an attempt", run(stopRefused, refused,
			op{Key: "c/dddddddd/pay", Kind: "capability", State: steps.StateAuthorized, Attempt: 1}), stopRefused, false},
		{"a step authorized and never sent", run(stopRefused, refused,
			op{Key: "c/dddddddd/pay", Kind: "capability", State: steps.StateAuthorized}), stopRefused, true},
		{"uncertain", run(stopUncertain, refused), stopUncertain, false},
		{"declined", run(stopDeclined, refused), stopDeclined, false},
		{"expired", run(stopExpired, refused), stopExpired, false},
		{"changed", run(stopChanged, refused), stopChanged, false},
		{"not allowed", run(stopNotAllowed, refused), stopNotAllowed, false},
	}
	for _, c := range cases {
		if got := revisableStop(c.st, c.why); got != c.want {
			t.Errorf("%s: revisableStop = %v, want %v", c.name, got, c.want)
		}
	}

	noPlan := run(stopRefused, refused)
	noPlan.Plan = nil
	react := run(stopRefused, refused)
	react.Request.Strategy = steps.StrategyReact
	abandoned := run(stopRefused, refused)
	abandoned.Abandon = &abandonCmd{ID: "x", Status: "APPLIED"}
	reportFailed := run(stopRefused, refused)
	reportFailed.Ops["r/stop/refused"] = op{Key: "r/stop/refused", Kind: "capability", State: steps.StateFailed}
	reportInFlight := run(stopRefused, refused)
	reportInFlight.Ops["r/stop/refused"] = op{Key: "r/stop/refused", Kind: "capability", State: steps.StateDispatching, Attempt: 1}
	notYetTold := run(stopRefused, refused)
	delete(notYetTold.Ops, "r/stop/refused")
	for name, st := range map[string]*runState{
		"no plan": noPlan, "a ReAct run": react, "after a stop of the person": abandoned,
		"the report failed": reportFailed, "the report is in flight": reportInFlight, "the report was not made": notYetTold,
	} {
		if revisableStop(st, stopRefused) {
			t.Errorf("%s: must not be revisable", name)
		}
	}
	if revisableStop(nil, stopRefused) {
		t.Error("no run is not revisable")
	}
}

// The report of a stop keeps its key at the first plan, so a stop in flight across a deploy is not sent twice, and gets a key of its
// own after a revision, so a second refusal is reported.
func TestStopReportKeyIsStableAtTheFirstPlanAndNewAfterARevision(t *testing.T) {
	for _, c := range []struct {
		rev       int
		why, want string
	}{
		{0, stopRefused, "r/stop/refused"},
		{1, stopRefused, "r/stop/refused"},
		{1, stopUnmet, "r/stop/unmet"},
		{2, stopRefused, "r/stop/refused/2"},
		{3, stopInternal, "r/stop/internal/3"},
	} {
		if got := stopReportKey(&runState{PlanRevision: c.rev}, c.why); got != c.want {
			t.Errorf("stopReportKey(rev %d, %s) = %q, want %q", c.rev, c.why, got, c.want)
		}
	}
	if k := stopReportKey(&runState{PlanRevision: 2}, stopRefused); k[:len(stopReportRoot)] != stopReportRoot {
		t.Errorf("%q must keep the prefix of a stop report", k)
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// A run that stops while a question or an approval of its plan is open is not revisable: the questions of a plan are opened when the plan
// is adopted, and a resumed run would end at once as input_expired, while the person cannot answer a paused run (robotelos/robotelos#293).
// The limit: every plan with a later INPUT step is not revisable after an earlier refusal.
func TestARunWithAnOpenQuestionOrApprovalIsNotRevisable(t *testing.T) {
	base := func() *runState {
		st := &runState{Plan: &taskplanner.Plan{}, Ops: map[string]op{}, PlanRevision: 1}
		for _, o := range []op{
			{Key: "c/aaaaaaaa/book", Kind: "capability", State: steps.StateFailed, OutcomeCode: codeNotApplied, Attempt: 1},
			{Key: "r/stop/refused", Kind: "capability", State: steps.StateSucceeded, Attempt: 1},
		} {
			st.Ops[o.Key] = o
		}
		return st
	}
	question := base()
	question.OpenInputs = map[string]bool{"guests": true}
	approval := base()
	approval.Approvals = map[string]approvalRow{"await:pay": {NodeKey: "await:pay", Status: "OPEN"}}
	if revisableStop(question, stopRefused) {
		t.Error("an open question: must not be revisable")
	}
	if revisableStop(approval, stopRefused) {
		t.Error("an open approval: must not be revisable")
	}
	decided := base()
	decided.Approvals = map[string]approvalRow{"await:pay": {NodeKey: "await:pay", Status: "APPROVED"}}
	if !revisableStop(decided, stopRefused) {
		t.Error("an approval that was decided does not keep the run from being revisable")
	}
}
