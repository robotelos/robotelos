//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// When a day that the person's words gave is asked back before anything is sent (DESIGN-TYPED-DATE-ANSWERS.md).

var answeredAt = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

// reminderOf is the restaurant catalog with the reminder as the test wants it.
func reminderOf(t *testing.T, change func(*taskplanner.CapabilityDef)) *taskplanner.Registry {
	t.Helper()
	defs := RestaurantRegistry().List()
	for i := range defs {
		if defs[i].ID == "reminder.create" {
			change(&defs[i])
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// costly is a reminder of which a wrong date is not cheap, as of every capability that does not say otherwise.
func costly(d *taskplanner.CapabilityDef) { d.WrongDateIsCheap = false }

// TomorrowNamed is a reminder whose request names the day ("tomorrow"), so that the engine knows it, and whose time is asked.
const TomorrowNamed = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a reminder"},"steps":[` +
	`{"key":"remind","capability":"reminder.create","input":{"text":"call Anna","at":"2030-06-15T00:00:00"},` +
	`"provenance":{"text":{"source":"user","confidence":1,"quote":"call Anna"},"at":{"source":"default","confidence":0,"quote":"tomorrow","day":{"in_days":1}}}}]}`

type dateRun struct {
	*world
	account, conversation, starter string
	o                              engine.Obligation
}

// planDate plans the reminder, stops the planning process and leaves its question open: nothing runs but what the test runs.
func planDate(t *testing.T, catalog *taskplanner.Registry, request string, plans ...string) *dateRun {
	t.Helper()
	w := plannerWorld(t, plans...)
	if catalog != nil {
		w.catalog = catalog
	}
	w.providers = map[string]engine.Provider{"reminder.create": reminderStub{}}
	w.interp.On(request, InterpretWork)
	w.zone, w.now = "Europe/Berlin", func() time.Time { return answeredAt }
	e := w.engine("engine-planner", engine.Hooks{})
	conv, err := w.client.Start(w.ctx, "concierge", "Reminder")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, request); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the question", func() bool { return w.openObligations() > 0 })
	r := &dateRun{world: w}
	r.account, r.conversation, r.starter, r.o = w.waiting()
	return r
}

func (r *dateRun) say(value string) engine.ObligationAnswerReceipt {
	r.t.Helper()
	values := map[string]string{}
	for _, a := range r.o.Asks {
		values[a.Field] = value
		if a.Field == "text" {
			values[a.Field] = `"call Anna"`
		}
	}
	return r.answerAt(answeredAt, r.account, r.conversation, r.o, r.starter, "evt_a1", values)
}

func (r *dateRun) approvals() int {
	return r.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)
}

func (r *dateRun) sent() int {
	return r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`)
}

// asksBack runs the engine until the date is asked back, and a while longer: one question, and nothing sent.
func (r *dateRun) asksBack(e *engine.Engine, date string) {
	r.t.Helper()
	r.runUntil(e, "the date to be asked back", func() bool { return r.approvals() > 0 || r.sent() > 0 })
	for range 10 {
		if _, err := e.RunOnce(r.ctx); err != nil {
			r.t.Fatal(err)
		}
	}
	if r.sent() != 0 {
		r.t.Fatalf("sent before the yes: %s", r.opInput("remind"))
	}
	if n := r.approvals(); n != 1 {
		r.t.Fatalf("%d approvals, want 1", n)
	}
	var payload struct {
		Details map[string]any `json:"details"`
	}
	if err := json.Unmarshal([]byte(r.str(`SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)), &payload); err != nil {
		r.t.Fatal(err)
	}
	if payload.Details["at"] != date {
		r.t.Errorf("the question names %v, want %s", payload.Details, date)
	}
}

func (r *dateRun) completes(e *engine.Engine, date string) {
	r.t.Helper()
	r.runUntil(e, "the run to complete", func() bool {
		return r.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := r.opInput("remind"); !strings.Contains(got, `"at":"`+date+`"`) || r.sent() != 1 {
		r.t.Errorf("%d sent, %s: want %s once", r.sent(), got, date)
	}
}

// A day that contradicts the day the person named, or the guess they were shown, is asked back for every capability, a reminder too.
func TestADayThatContradictsTheKnownDayIsAskedBack(t *testing.T) {
	for _, tc := range []struct{ name, request, plan string }{
		{"the named day", "remind me tomorrow, call Anna", TomorrowNamed},
		{"the guess to confirm", "remind me", RemindGuessedDay},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := planDate(t, nil, tc.request, tc.plan)
			if rec := r.say(`{"day":{"in_days":3},"time":"09:00"}`); rec.WillRefuse {
				t.Error("announced as refused")
			}
			e := r.engine("engine-2", engine.Hooks{})
			r.asksBack(e, "2026-11-29T09:00:00")
			if got := r.str(`SELECT status || ':' || outcome FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); got != "APPLIED:ANSWERED" {
				t.Errorf("the answer ended as %s", got)
			}
			if got := r.str(`SELECT plan->'steps'->0->>'confirm' FROM robotelos_engine_plan_revisions WHERE reason = 'answer'`); got != "true" {
				t.Errorf("the mark is not in the revision: %q", got)
			}
			var plan taskplanner.Plan
			if err := json.Unmarshal([]byte(r.str(`SELECT plan::text FROM robotelos_engine_runs`)), &plan); err != nil {
				t.Fatal(err)
			}
			if err := plan.Verify(); err != nil {
				t.Errorf("the marked plan does not verify: %v", err)
			}
			if err := r.decide("APPROVE", "evt_yes"); err != nil {
				t.Fatal(err)
			}
			r.completes(e, "2026-11-29T09:00:00")
		})
	}
}

func TestADayThatEqualsTheNamedDayIsNotAskedBack(t *testing.T) {
	r := planDate(t, reminderOf(t, costly), "remind me tomorrow, call Anna", TomorrowNamed)
	r.say(`{"day":{"in_days":1},"time":"09:00"}`)
	r.completes(r.engine("engine-2", engine.Hooks{}), "2026-11-27T09:00:00")
	if n := r.approvals(); n != 0 {
		t.Errorf("%d approvals", n)
	}
}

func TestATimeAloneWithAKnownDayIsNotAskedBack(t *testing.T) {
	r := planDate(t, reminderOf(t, costly), "remind me tomorrow, call Anna", TomorrowNamed)
	r.say(`{"time":"09:00"}`)
	r.completes(r.engine("engine-2", engine.Hooks{}), "2026-11-27T09:00:00")
	if n := r.approvals(); n != 0 {
		t.Errorf("%d approvals", n)
	}
}

// With no known day the capability decides. Only one that says a wrong date is cheap is set at once; an MCP tool, a platform operation
// or any capability that says nothing is asked back.
func TestADayWithNoKnownDay(t *testing.T) {
	t.Run("cheap to correct", func(t *testing.T) {
		r := planDate(t, nil, "remind me", RemindOpen)
		r.say(`{"day":{"in_days":3},"time":"09:00"}`)
		r.completes(r.engine("engine-2", engine.Hooks{}), "2026-11-29T09:00:00")
		if n := r.approvals(); n != 0 {
			t.Errorf("%d approvals", n)
		}
	})
	t.Run("a capability that says nothing", func(t *testing.T) {
		r := planDate(t, reminderOf(t, costly), "remind me", RemindOpen)
		if rec := r.say(`{"day":{"in_days":3},"time":"09:00"}`); rec.WillRefuse {
			t.Error("announced as refused")
		}
		r.asksBack(r.engine("engine-2", engine.Hooks{}), "2026-11-29T09:00:00")
	})
	t.Run("a capability that needs approval is asked once", func(t *testing.T) {
		r := planDate(t, reminderOf(t, func(d *taskplanner.CapabilityDef) { d.Approval, d.WrongDateIsCheap = taskplanner.AskAlways, false }), "remind me", RemindOpen)
		r.say(`{"day":{"in_days":3},"time":"09:00"}`)
		e := r.engine("engine-2", engine.Hooks{})
		r.asksBack(e, "2026-11-29T09:00:00")
		if got := r.str(`SELECT coalesce(plan->'steps'->0->>'confirm', 'unmarked') FROM robotelos_engine_runs`); got != "unmarked" {
			t.Errorf("the step has its own approval already: %q", got)
		}
		if err := r.decide("APPROVE", "evt_yes"); err != nil {
			t.Fatal(err)
		}
		r.completes(e, "2026-11-29T09:00:00")
		if n := r.approvals(); n != 1 {
			t.Errorf("%d approvals: never two questions", n)
		}
	})
}

func TestTheSameAnswerAppliedTwiceAsksBackOnce(t *testing.T) {
	r := planDate(t, reminderOf(t, costly), "remind me", RemindOpen)
	value := `{"day":{"in_days":3},"time":"09:00"}`
	r.say(value)
	e := r.engine("engine-2", engine.Hooks{})
	r.asksBack(e, "2026-11-29T09:00:00")
	if rec := r.say(value); rec.Created || rec.WillRefuse {
		t.Errorf("redelivered: %+v", rec)
	}
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_commands SET status = 'PENDING' WHERE kind = 'ANSWER'`); err != nil {
		t.Fatal(err)
	}
	r.runUntil(e, "the second application", func() bool {
		return r.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'ANSWER'`) != "PENDING"
	})
	r.asksBack(e, "2026-11-29T09:00:00")
	if n := r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/approval/%'`); n != 1 {
		t.Errorf("%d questions", n)
	}
}

func TestANoToTheDateSendsNothing(t *testing.T) {
	r := planDate(t, reminderOf(t, costly), "remind me", RemindOpen)
	r.say(`{"day":{"in_days":3},"time":"09:00"}`)
	e := r.engine("engine-2", engine.Hooks{})
	r.asksBack(e, "2026-11-29T09:00:00")
	if err := r.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	r.runUntil(e, "the run to end", func() bool {
		return r.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if r.sent() != 0 || r.approvalStatus() != "RESOLVED/REJECTED" {
		t.Errorf("sent %d, approval %s", r.sent(), r.approvalStatus())
	}
}

func TestAQuestionForTheDateThatLapsesSendsNothing(t *testing.T) {
	r := planDate(t, reminderOf(t, costly), "remind me", RemindOpen)
	r.say(`{"day":{"in_days":3},"time":"09:00"}`)
	r.approvalTTL = time.Second
	e := r.engine("engine-2", engine.Hooks{})
	r.runUntil(e, "the run to end", func() bool {
		return r.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := r.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); got != "EXPIRED" || r.sent() != 0 {
		t.Errorf("approval %s, sent %d", got, r.sent())
	}
	if err := r.decide("APPROVE", "evt_late"); !errors.Is(err, engine.ErrNothingToApprove) {
		t.Errorf("a late yes: %v", err)
	}
}

// "No, Saturday at 9" is a change of the work: the waiting step goes with its question, and the new one is sent.
func TestAChangeInsteadOfTheYesReplacesTheStep(t *testing.T) {
	const saturday = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a reminder"},"steps":[` +
		`{"key":"remind","capability":"reminder.create","input":{"text":"call Anna","at":"2026-11-28T09:00:00"},"provenance":{"at":{"source":"derived","confidence":1,"quote":"Saturday at 9"}}}]}`
	r := planDate(t, reminderOf(t, costly), "remind me", RemindOpen, saturday)
	r.say(`{"day":{"in_days":3},"time":"09:00"}`)
	e := r.engine("engine-2", engine.Hooks{})
	r.asksBack(e, "2026-11-29T09:00:00")
	if err := r.amend("no, Saturday at 9", "evt_saturday"); err != nil {
		t.Fatal(err)
	}
	r.completes(e, "2026-11-28T09:00:00")
	if got := r.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); got != "CANCELLED" {
		t.Errorf("the question of the step that went is %s", got)
	}
	if err := r.decide("APPROVE", "evt_late"); !errors.Is(err, engine.ErrNothingToApprove) {
		t.Errorf("a late yes: %v", err)
	}
}

// A change of another step that comes with the answer is made, and the date is still asked back.
func TestAnAnswerWithAChangeStillAsksBack(t *testing.T) {
	const two = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create two reminders"},"steps":[` +
		`{"key":"remind","capability":"reminder.create","input":{"text":"call Anna","at":"2030-06-15T00:00:00"},"provenance":{"at":{"source":"default","confidence":0,"quote":""}}},` +
		`{"key":"second","capability":"reminder.create","input":{"text":"call Bert","at":"2030-06-16T00:00:00"}}]}`
	// The check asks back a time nobody said: the request names the time of the second reminder (00:00).
	r := planDate(t, reminderOf(t, costly), "remind me, and Bert at 00:00", two)
	if len(r.o.Asks) != 1 {
		t.Fatalf("asks %+v", r.o.Asks)
	}
	rec, err := engine.AnswerObligation(r.ctx, r.appDB(), engine.ObligationAnswerRequest{
		AccountID: r.account, ConversationID: r.conversation, TriggerEventID: "evt_a1", ObligationID: r.o.ID, Version: r.o.Version, By: r.starter,
		Values:  map[string]json.RawMessage{"at": json.RawMessage(`{"day":{"in_days":3},"time":"09:00"}`)},
		Changes: map[string]json.RawMessage{"second.text": json.RawMessage(`"call Carl"`)},
		Now:     func() time.Time { return answeredAt },
	})
	if err != nil || rec.WillRefuse {
		t.Fatalf("%+v %v", rec, err)
	}
	e := r.engine("engine-2", engine.Hooks{})
	r.asksBack(e, "2026-11-29T09:00:00")
	if got := r.str(`SELECT plan->'steps'->1->'input'->>'text' FROM robotelos_engine_runs`); got != "call Carl" {
		t.Errorf("the change was not made: %s", got)
	}
	if got := r.str(`SELECT coalesce(plan->'steps'->1->>'confirm', 'unmarked') FROM robotelos_engine_runs`); got != "unmarked" {
		t.Errorf("the other step is marked: %s", got)
	}
}

// A date changed beside an answer, of a step that was not asked about, is judged like the answer's: against the day the person had
// named for that field, and without one by what a wrong date of the capability costs.
func TestAChangedDateBesideAnAnswerIsJudged(t *testing.T) {
	const two = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create two reminders"},"steps":[` +
		`{"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2030-06-15T00:00:00"},"provenance":{"text":{"source":"default","confidence":0,"quote":""}}},` +
		`{"key":"second","capability":"reminder.create","input":{"text":"call Bert","at":"2026-11-27T08:00:00"},` +
		`"provenance":{"at":{"source":"user","confidence":1,"quote":"tomorrow","day":{"in_days":1}}}}]}`
	const unnamed = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create two reminders"},"steps":[` +
		`{"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2030-06-15T00:00:00"},"provenance":{"text":{"source":"default","confidence":0,"quote":""}}},` +
		`{"key":"second","capability":"reminder.create","input":{"text":"call Bert","at":"2030-06-16T08:00:00"}}]}`
	cheap := func(*taskplanner.CapabilityDef) {}
	for _, tc := range []struct {
		name, plan, to, mark string
		catalog              func(*taskplanner.CapabilityDef)
	}{
		{"the named day", two, "2026-11-27T10:00:00", "unmarked", costly},
		{"against the named day", two, "2026-11-30T10:00:00", "true", cheap},
		{"no known day", unnamed, "2026-11-30T10:00:00", "true", costly},
		{"no known day, cheap", unnamed, "2026-11-30T10:00:00", "unmarked", cheap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The check asks back a time nobody said: the request names the 00:00 of the first and the 08:00 of the second reminder.
			r := planDate(t, reminderOf(t, tc.catalog), "remind me tomorrow at 00:00 and Bert at 8:00", tc.plan)
			rec, err := engine.AnswerObligation(r.ctx, r.appDB(), engine.ObligationAnswerRequest{
				AccountID: r.account, ConversationID: r.conversation, TriggerEventID: "evt_a1", ObligationID: r.o.ID, Version: r.o.Version, By: r.starter,
				Values:  map[string]json.RawMessage{"text": json.RawMessage(`"call Anna"`)},
				Changes: map[string]json.RawMessage{"second.at": json.RawMessage(`"` + tc.to + `"`)},
				Now:     func() time.Time { return answeredAt },
			})
			if err != nil || rec.WillRefuse {
				t.Fatalf("%+v %v", rec, err)
			}
			e := r.engine("engine-2", engine.Hooks{})
			r.runUntil(e, "the answer to be applied", func() bool {
				return r.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'ANSWER'`) != "PENDING"
			})
			if got := r.str(`SELECT coalesce(plan->'steps'->1->>'confirm', 'unmarked') FROM robotelos_engine_runs`); got != tc.mark {
				t.Errorf("the changed step is %s, want %s", got, tc.mark)
			}
		})
	}
}
