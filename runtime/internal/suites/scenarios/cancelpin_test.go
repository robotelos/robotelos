//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/providerstub"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A cancel that waits for a yes shows the person the booking it would cancel, from the ledger and never by its id, and the booking resolved
// when the question was opened is the one bound after the yes (design-cancel-with-approval.md, 3.2 and gate 6).

// askedToCancel books one table and asks to cancel it; the approval is left open. It returns the id of the booking. configure changes the
// world before the engine starts.
func askedToCancel(t *testing.T, name string, configure ...func(*world)) (*world, *talk, *providerstub.Server, string) {
	t.Helper()
	w, stub := supersedeWorld(t, realCancel(t), true)
	for _, f := range configure {
		f(w)
	}
	w.start(w.engine(name, engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 1 {
		t.Fatalf("%d bookings, want 1", len(booked))
	}
	w.appendAnswers(cancelProposal(`{"reservation_id": "R-invented"}`))
	c.say(cancelTable, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	return w, c, stub, reservationIDOf(t, booked[0])
}

// approvalFacts is the data of the last "approval.requested" fact the narrator was given.
func (w *world) approvalFacts() map[string]any {
	var out map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindApprovalRequested {
				out = f.Data
			}
		}
	}
	return out
}

// landAs records a step of capability in the state under a separate, finished run of the account, in the lineage of the run that asked
// to cancel. An empty account is that run's account.
func (w *world) landAs(ctx context.Context, account, capability, input, state, result string) error {
	tx, err := w.admin.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("land: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	const runID = "run_landed_1"
	reportKey := cancelQuestion
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status, fact_seq, lineage_root, owner_environment, owner_agent, owner_principal)
		SELECT $1, COALESCE(NULLIF($3, ''), r.account_id), r.conversation_id, r.request, 'CANCELLED', 1, COALESCE(r.lineage_root, r.conversation_id), r.owner_environment, r.owner_agent, r.owner_principal
		FROM robotelos_engine_runs r JOIN robotelos_engine_operations o ON o.run_id = r.run_id
		WHERE o.op_key = $2`, runID, reportKey, account); err != nil {
		return fmt.Errorf("land: insert the run: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_operations
		  (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, attempt, result, result_digest)
		SELECT run_id, 'c/landed00/step', account_id, 'capability', $2, $3::json, 'sha256:0123456789abcdef',
		  conversation_id || '/c/landed00/step/0123456789ab', $4, 1,
		  CASE WHEN $4 = 'SUCCEEDED' THEN $5::json END, CASE WHEN $4 = 'SUCCEEDED' THEN 'sha256:landed' END
		FROM robotelos_engine_runs WHERE run_id = $1`, runID, capability, input, state, result); err != nil {
		return fmt.Errorf("land: insert the step: %w", err)
	}
	if capability == capabilities.RestaurantReserve && state == "SUCCEEDED" {
		if err := w.keepLanded(ctx, tx, runID, input, result); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("land: commit: %w", err)
	}
	return nil
}

const (
	cancelQuestion = "r/approval/cancel"
	landedBooking  = `{"date": "2030-06-15", "party_size": 2, "time": "19:00"}`
)

func (w *world) cancelsOfTheRun() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel' AND run_id NOT LIKE 'run_landed%'`)
}

// rewritePin sets the booking pinned in the open approval, as a writer of the waits table could; an empty id removes it.
func (w *world) rewritePin(id string) {
	w.t.Helper()
	q := `UPDATE robotelos_engine_waits SET payload = (payload::jsonb - 'pinned_booking')::json WHERE kind = 'APPROVAL' AND status = 'OPEN'`
	args := []any{}
	if id != "" {
		q = `UPDATE robotelos_engine_waits SET payload = jsonb_set(payload::jsonb, '{pinned_booking}', to_jsonb($1::text))::json WHERE kind = 'APPROVAL' AND status = 'OPEN'`
		args = append(args, id)
	}
	if _, err := w.admin.ExecContext(w.ctx, q, args...); err != nil {
		w.t.Fatal(err)
	}
}

func TestACancelApprovalShowsTheBookingsFactsAndNoID(t *testing.T) {
	w, _, _, id := askedToCancel(t, "engine-pin-facts")
	facts := w.approvalFacts()
	details, _ := facts["details"].(map[string]any)
	values, _ := details["values"].(map[string]any)
	if details["starts"] != "2030-06-15T19:00" || details["type"] != "reservation" || values["party_size"] != float64(2) {
		t.Errorf("the approval details are %v, want the booking's day, time and party size", facts["details"])
	}
	seen := map[string]string{}
	b, _ := json.Marshal(facts)
	seen["narrator facts"] = string(b)
	seen["report input"] = w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key = $1`, cancelQuestion)
	account, conversation := w.ids()
	ap, err := engine.OpenApproval(w.ctx, w.appDB(), account, conversation)
	if err != nil || ap == nil {
		t.Fatalf("open approval: %v, %v", ap, err)
	}
	seen["descriptions"] = strings.Join(ap.Descriptions(), " ")
	seen["payload"] = string(ap.Payload)
	fb, _ := narrator.Fallback(narrator.Fact{ID: "f2", Kind: narrator.KindApprovalRequested, Data: facts})
	seen["fallback"] = fb
	for where, text := range seen {
		if strings.Contains(text, id) || strings.Contains(text, "R-invented") {
			t.Errorf("the %s shows an id: %s", where, text)
		}
	}
	if !strings.Contains(fb, "19:00") {
		t.Errorf("the fallback question does not state the booking: %q", fb)
	}
	if !strings.Contains(w.str(`SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`), id) {
		t.Error("the wait does not pin the booking")
	}
	if err := w.decideAs("par_somebody_else", "APPROVE", "evt_other_yes"); !errors.Is(err, engine.ErrNotYourWork) {
		t.Errorf("a yes from another person: %v, want ErrNotYourWork", err)
	}
}

// A booking with the same facts that lands after the question would make a new resolution ambiguous: the pinned one is cancelled.
func TestThePinnedBookingIsCancelledWhenAnotherLandsAfterTheQuestion(t *testing.T) {
	w, c, stub, id := askedToCancel(t, "engine-pin-second")
	if err := w.landAs(w.ctx, "", "restaurant.reserve", landedBooking, "SUCCEEDED", `{"status": "confirmed", "reservation_id": "R-landed"}`); err != nil {
		t.Fatal(err)
	}
	if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
		t.Fatal(err)
	}
	c.hear("Done:")
	if got := len(effectsOf(stub, "restaurant.cancel")); got != 1 {
		t.Fatalf("%d cancels at the provider, want 1", got)
	}
	input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`)
	if !strings.Contains(input, id) {
		t.Errorf("the cancel was sent %s, want the pinned booking %s", input, id)
	}
}

// The pin is checked at the yes: a pin that is missing, names another live booking with other facts, names another account's booking with
// the same facts, or names a booking cancelled meanwhile, cancels nothing and the run ends CANCELLED with BOOKING_CHANGED.
func TestAPinThatNoLongerHoldsCancelsNothing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(w *world, id string) error
	}{
		{"missing", func(w *world, _ string) error { w.rewritePin(""); return nil }},
		{"another booking of the lineage", func(w *world, _ string) error {
			w.rewritePin("R-landed")
			return w.landAs(w.ctx, "", "restaurant.reserve", `{"date": "2030-06-16", "party_size": 4, "time": "20:00"}`, "SUCCEEDED", `{"status": "confirmed", "reservation_id": "R-landed"}`)
		}},
		{"another account's booking", func(w *world, _ string) error {
			w.rewritePin("R-landed")
			return w.landAs(w.ctx, "acct_other", "restaurant.reserve", landedBooking, "SUCCEEDED", `{"status": "confirmed", "reservation_id": "R-landed"}`)
		}},
		{"cancelled meanwhile", func(w *world, id string) error {
			return w.landAs(w.ctx, "", "restaurant.cancel", `{"reservation_id": "`+id+`"}`, "SUCCEEDED", `{"status": "cancelled"}`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c, stub, id := askedToCancel(t, "engine-pin-changed")
			if err := tc.prepare(w, id); err != nil {
				t.Fatal(err)
			}
			if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
				t.Fatal(err)
			}
			c.hear("I had to stop")
			w.eventually("the run to end CANCELLED", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED' AND run_id NOT LIKE 'run_landed%'`) == 1
			})
			if got := w.stopReason(); got != "BOOKING_CHANGED" {
				t.Errorf("the stop reason is %q, want BOOKING_CHANGED", got)
			}
			if n := w.cancelsOfTheRun(); n != 0 {
				t.Errorf("%d cancel operations, want none", n)
			}
			if got := len(effectsOf(stub, "restaurant.cancel")); got != 0 {
				t.Errorf("%d cancels at the provider, want none", got)
			}
		})
	}
}

// A cancel of the pinned booking whose outcome is not known, made elsewhere during the question, holds the cancel back as an unknown outcome.
func TestAnOpenCancelOfThePinnedBookingStopsAsUncertain(t *testing.T) {
	w, _, stub, id := askedToCancel(t, "engine-pin-open")
	if err := w.landAs(w.ctx, "", "restaurant.cancel", `{"reservation_id": "`+id+`"}`, "UNKNOWN", `{}`); err != nil {
		t.Fatal(err)
	}
	if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to stop, held back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%'`) == 1
	})
	if got := w.stopReason(); got != "UNCERTAIN" {
		t.Errorf("the stop reason is %q, want UNCERTAIN", got)
	}
	if n := w.cancelsOfTheRun(); n != 0 || len(effectsOf(stub, "restaurant.cancel")) != 0 {
		t.Errorf("%d cancel operations, want none", n)
	}
}

// A no leaves the pin unused: nothing is cancelled.
func TestANoLeavesThePinnedBookingAlone(t *testing.T) {
	w, c, stub, _ := askedToCancel(t, "engine-pin-no")
	if err := w.decide("REJECT", "evt_no_cancel"); err != nil {
		t.Fatal(err)
	}
	c.hear("you said no")
	if got := w.stopReason(); got != "DECLINED" {
		t.Errorf("the stop reason is %q, want DECLINED", got)
	}
	if n := w.cancelsOfTheRun(); n != 0 || len(effectsOf(stub, "restaurant.cancel")) != 0 {
		t.Errorf("%d cancel operations, want none", n)
	}
}

// exec runs a statement as the administrator, as a writer of the tables could.
func (w *world) exec(q string, args ...any) {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, q, args...); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
}

// confirmAsked is askedToCancel for a cancel that needs no yes, whose step waits for one only because it is marked Confirm, as an answer
// with a day in doubt marks it (taskplanner.Step.Confirm). A first engine opens the question and stops; the plan is then marked Confirm
// and not Approval, and a second engine, whose catalog asks no yes for a cancel, goes on.
func confirmAsked(t *testing.T, name string) (*world, *providerstub.Server, string) {
	t.Helper()
	w, stub := supersedeWorld(t, realCancel(t), true)
	var crashed sync.Once
	first := w.start(w.engine(name+"-a", engine.Hooks{AfterIntent: func(key string) error {
		var crash error
		if key == cancelQuestion {
			crashed.Do(func() { crash = engine.ErrCrash })
		}
		return crash
	}}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 1 {
		t.Fatalf("%d bookings, want 1", len(booked))
	}
	w.appendAnswers(cancelProposal(`{"reservation_id": "R-invented"}`))
	if err := c.conv.Send(w.ctx, cancelTable); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if !errors.Is(err, engine.ErrCrash) {
			t.Fatalf("the first engine stopped with %v, want the simulated crash", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the first engine did not stop after the question")
	}
	cancelRun := `(SELECT run_id FROM robotelos_engine_operations WHERE op_key = $1)`
	var plan taskplanner.Plan
	if err := json.Unmarshal([]byte(w.str(`SELECT plan::text FROM robotelos_engine_runs WHERE run_id = `+cancelRun, cancelQuestion)), &plan); err != nil || len(plan.Steps) != 1 {
		t.Fatalf("the plan of the cancel: %v", err)
	}
	plan.Steps[0].Approval = false
	plan, err := plan.WithStepConfirm(plan.Steps[0].Key) // the digest is computed anew
	if err != nil {
		t.Fatal(err)
	}
	w.exec(`UPDATE robotelos_engine_runs SET plan = $2::json WHERE run_id = `+cancelRun, cancelQuestion, string(mustJSONOf(t, plan)))
	cat := RestaurantCatalog()
	def := cat["restaurant.cancel"]
	def.RetrySafe, def.Approval = true, taskplanner.AskUnattended
	cat["restaurant.cancel"] = def
	w.catalog = cat
	w.start(w.engine(name+"-b", engine.Hooks{}))
	c.hear("yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	return w, stub, reservationIDOf(t, booked[0])
}

// runEnded waits for the run that asked to cancel to end, whichever way.
func (w *world) runEnded() {
	w.t.Helper()
	w.eventually("the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status IN ('CANCELLED', 'COMPLETED') AND run_id NOT LIKE 'run_landed%'`) == 2
	})
}

// requireBookingChanged asserts that the run ended CANCELLED with BOOKING_CHANGED and that nothing was cancelled.
func (w *world) requireBookingChanged(stub *providerstub.Server) {
	w.t.Helper()
	w.runEnded()
	if got := w.stopReason(); got != "BOOKING_CHANGED" {
		w.t.Errorf("the stop reason is %q, want BOOKING_CHANGED", got)
	}
	if n := w.cancelsOfTheRun(); n != 0 {
		w.t.Errorf("%d cancel operations, want none: %s", n, w.str(`SELECT string_agg(input::text, ',') FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`))
	}
	if got := len(effectsOf(stub, "restaurant.cancel")); got != 0 {
		w.t.Errorf("%d cancels at the provider, want none", got)
	}
}

// A step that waits for a yes only because it is marked Confirm binds the pinned booking as a capability that needs a yes does: a booking
// with the same facts that lands after the question does not make the cancel ambiguous, and a pin that no longer holds cancels nothing.
func TestAConfirmOnlyCancelBindsThePinnedBookingAndNoOther(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(w *world) error
		cancels bool
	}{
		{"a booking with the same facts lands", func(w *world) error {
			return w.landAs(w.ctx, "", "restaurant.reserve", landedBooking, "SUCCEEDED", `{"status": "confirmed", "reservation_id": "R-landed"}`)
		}, true},
		{"the pin is missing", func(w *world) error { w.rewritePin(""); return nil }, false},
		{"the pin names another booking", func(w *world) error {
			w.rewritePin("R-landed")
			return w.landAs(w.ctx, "", "restaurant.reserve", `{"date": "2030-06-16", "party_size": 4, "time": "20:00"}`, "SUCCEEDED", `{"status": "confirmed", "reservation_id": "R-landed"}`)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, stub, id := confirmAsked(t, "engine-pin-confirm")
			if err := tc.prepare(w); err != nil {
				t.Fatal(err)
			}
			if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
				t.Fatal(err)
			}
			if !tc.cancels {
				w.requireBookingChanged(stub)
				return
			}
			w.runEnded()
			sent := effectsOf(stub, "restaurant.cancel")
			if len(sent) != 1 {
				t.Fatalf("%d cancels at the provider, want 1; the stop reason is %q", len(sent), w.stopReason())
			}
			if input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); !strings.Contains(input, id) {
				t.Errorf("the cancel was sent %s, want the pinned booking %s", input, id)
			}
		})
	}
}

// keepTheCancel is a revision that keeps the cancel step as it is: the same key and the same input, so the same identity. A capability that
// needs no yes and a revision that carries no Confirm leave the step without its question.
const keepTheCancel = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Cancel the table"},
  "steps":[{"key":"cancel","capability":"restaurant.cancel","input":{}}]}`

// A change of the work while a Confirm question is open drops the mark: the step stays the same step, its question stays open, and the step
// no longer waits for it. The cancel is not sent without the yes: the bind finds the open question and refuses.
func TestAChangeThatDropsTheConfirmOfAnAskedCancelSendsNothing(t *testing.T) {
	w, stub, _ := confirmAsked(t, "engine-pin-replan")
	w.appendAnswers(keepTheCancel)
	if err := w.amend("Cancel it, as I said", "evt_change"); err != nil {
		t.Fatal(err)
	}
	w.requireBookingChanged(stub)
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs WHERE run_id = (SELECT run_id FROM robotelos_engine_operations WHERE op_key = $1)`, cancelQuestion); got != "2" {
		t.Errorf("the plan revision is %s, want 2: the change was not applied", got)
	}
}

// An approval whose details are empty shows the person nothing: it is not opened, and a question whose details were emptied does not bind.
func TestAnApprovalThatShowsNothingIsNeitherOpenedNorBound(t *testing.T) {
	t.Run("at the open", func(t *testing.T) {
		w, stub := supersedeWorld(t, realCancel(t), true)
		w.start(w.engine("engine-pin-empty-open", engine.Hooks{}))
		c := w.converse()
		c.say("Book a table for two at 19:00", "Done:")
		w.forgetTheTable()
		w.appendAnswers(cancelProposal(`{}`))
		if err := c.conv.Send(w.ctx, cancelTable); err != nil {
			t.Fatal(err)
		}
		w.eventually("the run to ask or end", func() bool {
			return w.approvalWaits() > 0 || w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status IN ('CANCELLED', 'COMPLETED')`) == 2
		})
		if n := w.approvalWaits(); n != 0 {
			t.Errorf("%d approvals were opened with %s, want none", n, w.str(`SELECT string_agg(payload::text, ',') FROM robotelos_engine_waits`))
		}
		w.runEnded()
		if got := w.stopReason(); got != "BOOKING_UNKNOWN" {
			t.Errorf("the stop reason is %q, want BOOKING_UNKNOWN", got)
		}
		if n := w.cancelsOfTheRun(); n != 0 || len(effectsOf(stub, "restaurant.cancel")) != 0 {
			t.Errorf("%d cancel operations, want none", n)
		}
	})
	t.Run("at the bind", func(t *testing.T) {
		w, _, stub, _ := askedToCancel(t, "engine-pin-empty-bind")
		w.forgetTheTable()
		w.exec(`UPDATE robotelos_engine_operations SET input = jsonb_set(input::jsonb, '{facts}', (
			SELECT jsonb_agg(CASE WHEN f->>'kind' = 'approval.requested' THEN jsonb_set(f, '{data,details}', '{}'::jsonb) ELSE f END)
			FROM jsonb_array_elements(input::jsonb->'facts') f))::json WHERE op_key = $1`, cancelQuestion)
		if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
			t.Fatal(err)
		}
		w.requireBookingChanged(stub)
	})
}

// A question asked again, after a change of the step, pins the booking anew, and the yes binds against what the new question showed: the
// first question, whatever it says now, is not what the yes was given to.
func TestAReAskedCancelBindsAgainstTheNewQuestion(t *testing.T) {
	w, c, stub, id := askedToCancel(t, "engine-pin-again")
	w.appendAnswers(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Cancel the table"},
  "steps":[{"key":"cancel","capability":"restaurant.cancel","input":{"time":"19:00"}}]}`)
	if err := w.amend("The one at seven", "evt_seven"); err != nil {
		t.Fatal(err)
	}
	c.hear("yes or no")
	w.eventually("the second question to be open", func() bool {
		return w.approvalWaits() == 2 && w.approvalStatus() == "OPEN/" &&
			w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = $1`, cancelQuestion+"/1") == 1
	})
	if !strings.Contains(w.str(`SELECT payload::text FROM robotelos_engine_waits WHERE status = 'OPEN'`), id) {
		t.Error("the second question does not pin the booking")
	}
	// The first question is made to show another booking: a bind that read it would refuse.
	w.exec(`UPDATE robotelos_engine_operations SET input = jsonb_set(input::jsonb, '{facts}', (
		SELECT jsonb_agg(CASE WHEN f->>'kind' = 'approval.requested' THEN jsonb_set(f, '{data,details}', '{"starts": "2030-06-15T23:00"}'::jsonb) ELSE f END)
		FROM jsonb_array_elements(input::jsonb->'facts') f))::json WHERE op_key = $1`, cancelQuestion)
	if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
		t.Fatal(err)
	}
	w.runEnded()
	if got := len(effectsOf(stub, "restaurant.cancel")); got != 1 {
		t.Fatalf("%d cancels at the provider, want 1; the stop reason is %q", got, w.stopReason())
	}
	if input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); !strings.Contains(input, id) {
		t.Errorf("the cancel was sent %s, want the pinned booking %s", input, id)
	}
}

// A question that lapsed binds nothing: a yes after it is not taken, and the run ends without a cancel.
func TestAnExpiredCancelQuestionBindsNothing(t *testing.T) {
	w, _, stub, _ := askedToCancel(t, "engine-pin-expired", func(w *world) { w.approvalTTL = 1500 * time.Millisecond })
	time.Sleep(2 * time.Second)
	_ = w.decide("APPROVE", "evt_late_yes") // refused or not taken: what counts is that nothing is cancelled
	w.runEnded()
	if got := w.stopReason(); got != "EXPIRED" {
		t.Errorf("the stop reason is %q, want EXPIRED", got)
	}
	if n := w.cancelsOfTheRun(); n != 0 || len(effectsOf(stub, "restaurant.cancel")) != 0 {
		t.Errorf("%d cancel operations, want none", n)
	}
}

// forgetTheTable takes from the kept table what a person would recognise it by.
func (w *world) forgetTheTable() {
	w.t.Helper()
	w.exec(`UPDATE robotelos_things SET starts_at = NULL, ends_at = NULL`)
	w.exec(`DELETE FROM robotelos_facts WHERE scope_kind = 'resource'`)
}

func mustJSONOf(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
