//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A change of the work may keep the key of the step whose question it cancels. The new step is asked about with a question of its own,
// and the old one stays closed: a yes given for it counts for nothing.
func TestAChangedStepWithTheSameKeyIsAskedAgain(t *testing.T) {
	const saturday = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a reminder"},"steps":[` +
		`{"key":"remind","capability":"reminder.create","input":{"text":"call Anna","at":"2026-11-28T09:00:00"},"provenance":{"at":{"source":"derived","confidence":1,"quote":"Saturday at 9"}}}]}`
	r := planDate(t, reminderOf(t, func(d *taskplanner.CapabilityDef) { d.Approval, d.WrongDateIsCheap = taskplanner.AskAlways, false }), "remind me", RemindOpen, saturday)
	r.say(`{"day":{"in_days":3},"time":"09:00"}`)
	e := r.engine("engine-2", engine.Hooks{})
	r.asksBack(e, "2026-11-29T09:00:00")
	old := r.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)
	firstQuestion := r.openQuestion(1)
	if err := r.amend("no, Saturday at 9", "evt_saturday"); err != nil {
		t.Fatal(err)
	}
	r.runUntil(e, "the second question", func() bool {
		return r.approvals() == 2 || r.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status <> 'RUNNING' AND status <> 'WAITING'`) == 1
	})
	for range 10 {
		if _, err := e.RunOnce(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.approvals(); n != 2 {
		t.Fatalf("%d approvals, want the old one and one new; run %s", n, r.str(`SELECT status FROM robotelos_engine_runs`))
	}
	if n := r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/approval/%'`); n != 2 {
		t.Errorf("%d questions sent, want 2", n)
	}
	if got := r.str(`SELECT status FROM robotelos_engine_waits WHERE wait_id = $1`, old); got != "CANCELLED" {
		t.Errorf("the old question is %s", got)
	}
	_, err := engine.RequestApproval(r.ctx, r.appDB(), engine.ApprovalDecision{
		AccountID: r.account, ConversationID: r.conversation, TriggerEventID: "evt_late", Decision: engine.DecisionApprove, WaitID: old, By: r.starter,
	})
	if !errors.Is(err, engine.ErrNothingToApprove) {
		t.Errorf("a late yes for the old question: %v", err)
	}
	if r.sent() != 0 {
		t.Fatalf("sent without a yes: %s", r.opInput("remind"))
	}
	if again := r.openQuestion(2); again == firstQuestion {
		t.Errorf("the question asked again names the event of the first one, %s", again)
	}
	if err := r.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	r.completes(e, "2026-11-28T09:00:00")
}

// openQuestion returns the event of the question the open approval names, and checks that it is the newest of the asked questions the
// Reporter posted, the asked-th, flagged as asking for an approval (robotelos/robotelos#522).
func (r *dateRun) openQuestion(asked int) string {
	r.t.Helper()
	open, err := engine.OpenApprovals(r.ctx, r.appDB(), r.account, r.conversation)
	if err != nil || len(open) != 1 {
		r.t.Fatalf("open approvals: %+v, %v", open, err)
	}
	if n := r.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message'
		AND (event::jsonb)->'content'->>'asks_approval' = 'true'`); n != asked {
		r.t.Fatalf("%d questions posted, want %d", n, asked)
	}
	posted := r.str(`SELECT event_id FROM robotelos_conversation_events WHERE event_type = 'robotelos.message'
		AND (event::jsonb)->'content'->>'asks_approval' = 'true' ORDER BY seq DESC LIMIT 1`)
	if open[0].QuestionEventID != posted {
		r.t.Fatalf("the open approval names the question %q, the Reporter posted %q", open[0].QuestionEventID, posted)
	}
	return posted
}

// A change of the work after an approved step was sent pins the capabilities anew. A new version gives the step another
// fingerprint, but the yes was used: the person is not asked again and the step is not sent a second time. The run stops.
func TestAnExecutedStepIsNotAskedAgainWhenAChangePinsANewVersion(t *testing.T) {
	catalog := func(version string) *taskplanner.Registry {
		defs := transportCatalog(t).List()
		for i := range defs {
			switch defs[i].ID {
			case "restaurant.reserve":
				defs[i].Approval, defs[i].Version = taskplanner.AskAlways, version
			case "taxi.book":
				defs[i].Approval = taskplanner.AskAlways
			}
		}
		reg, err := taskplanner.NewRegistry(defs...)
		if err != nil {
			t.Fatal(err)
		}
		return reg
	}
	w, _, _ := replanWorld(t, TableThenTaxi, OnFootInstead)
	asked := func() int { return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) }
	w.catalog = catalog("1")
	e := w.engine("engine-1", engine.Hooks{})
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, askToGo); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the question about the table", func() bool { return asked() == 1 })
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the question about the taxi", func() bool { return asked() == 2 })

	w.catalog = catalog("2")
	e = w.engine("engine-2", engine.Hooks{})
	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the run to stop or a new question", func() bool {
		return asked() > 2 || w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status <> 'RUNNING' AND status <> 'WAITING'`) == 1
	})
	for range 10 {
		if _, err := e.RunOnce(w.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := asked(); n != 2 {
		t.Errorf("%d approvals, want no new question", n)
	}
	if r, inv := w.rest.Counts(); r != 1 || inv != 1 {
		t.Errorf("the table was reserved %d, invoked %d times", r, inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); n != 1 {
		t.Errorf("%d operations for the table", n)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got == "COMPLETED" || got == "RUNNING" {
		t.Errorf("the run is %s, want it stopped", got)
	}
}
