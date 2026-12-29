//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// countingProvider counts every call that reaches a provider, a lookup of an earlier outcome included.
type countingProvider struct {
	next    engine.Provider
	invokes atomic.Int32
	lookups atomic.Int32
}

func (p *countingProvider) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	p.invokes.Add(1)
	return p.next.Invoke(ctx, c)
}

func (p *countingProvider) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	p.lookups.Add(1)
	return p.next.Lookup(ctx, c)
}

// lapsingApproval is a run that waits for the yes to its taxi, with the default time to live. No engine
// loop runs: nothing happens but the passes the test makes, so the test decides what comes before the cleanup.
func lapsingApproval(t *testing.T) (*world, *engine.Engine, *countingProvider) {
	t.Helper()
	w, _ := approvalWorld(t, RideAfterTable)
	taxi := &countingProvider{next: w.taxi}
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": taxi}
	e := w.engine("engine-1", engine.Hooks{})
	if err := w.converse().conv.Send(w.ctx, askRide); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	w.drain(e)
	return w, e, taxi
}

// drain makes passes until no run has anything to do.
func (w *world) drain(e *engine.Engine) {
	w.t.Helper()
	for range 50 {
		busy, err := e.RunOnce(w.ctx)
		if err != nil {
			w.t.Fatal(err)
		}
		if !busy {
			return
		}
	}
	w.t.Fatal("the run did not come to rest in 50 passes")
}

// lapse puts the end of the open approval an hour into the past, as if nobody had answered in time.
func (w *world) lapse() {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_waits SET expires_at = now() - interval '1 hour' WHERE kind = 'APPROVAL' AND status = 'OPEN'`); err != nil {
		w.t.Fatal(err)
	}
}

// requireNeverSent fails if the gated step reached its provider or got as far as an operation.
func (w *world) requireNeverSent(taxi *countingProvider) {
	w.t.Helper()
	if invokes, lookups := taxi.invokes.Load(), taxi.lookups.Load(); invokes != 0 || lookups != 0 {
		w.t.Errorf("the provider was called for the gated step: %d invocations, %d lookups", invokes, lookups)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'taxi.book'`); n != 0 {
		w.t.Errorf("the gated step was authorized: %d operations", n)
	}
}

func (w *world) lapseReports() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%did not get an answer in time%'`)
}

// Nobody answers: the cleanup lets the approval lapse, the conversation is told, and nothing is sent.
func TestALapsedApprovalIsReportedAndTheProviderIsNeverCalled(t *testing.T) {
	w, e, taxi := lapsingApproval(t)
	w.lapse()
	// A run that waits for a yes wakes when the approval ends, so that moves with it.
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET wake_at = now() - interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	w.drain(e)

	if got := w.approvalStatus(); got != "EXPIRED/" {
		t.Errorf("the approval lapsed: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "CANCELLED" {
		t.Errorf("the run ends: %s", got)
	}
	if n := w.lapseReports(); n != 1 {
		t.Errorf("the conversation reports the lapse once: %d", n)
	}
	w.requireNeverSent(taxi)
}

// A yes that arrives after the approval ended, and before the cleanup saw that, is refused at the door.
func TestAYesAfterTheApprovalEndedIsRefusedBeforeTheCleanup(t *testing.T) {
	w, e, taxi := lapsingApproval(t)
	account, conversation := w.ids()
	id := w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)
	w.lapse()
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Fatalf("the cleanup has not run yet: %s", got)
	}

	_, err := engine.RequestApproval(w.ctx, w.appDB(), engine.ApprovalDecision{
		AccountID: account, ConversationID: conversation, TriggerEventID: "evt_late", Decision: engine.DecisionApprove, WaitID: id, By: w.starter(),
	})
	if !errors.Is(err, engine.ErrNothingToApprove) {
		t.Errorf("a late yes is refused: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("no command is recorded: %d", n)
	}
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("the refusal leaves the approval to the cleanup: %s", got)
	}
	w.drain(e)
	w.requireNeverSent(taxi)
}

// A yes that was recorded in time and is applied after the approval ended is refused as expired by the
// engine, although no cleanup has closed the approval.
func TestAQueuedYesThatIsAppliedAfterTheApprovalEndedIsRefusedAsExpired(t *testing.T) {
	w, e, taxi := lapsingApproval(t)
	if err := w.decide(engine.DecisionApprove, "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.lapse()
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Fatalf("the cleanup has not run yet: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_commands`); got != "PENDING" {
		t.Fatalf("the yes waits to be applied: %s", got)
	}

	if _, err := e.RunOnce(w.ctx); err != nil {
		t.Fatal(err)
	}
	// Had the cleanup closed the approval first, the outcome would be ALREADY_DECIDED.
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands`); got != "REJECTED/EXPIRED" {
		t.Errorf("the yes is refused as expired: %s", got)
	}
	w.drain(e)
	if got := w.approvalStatus(); got != "EXPIRED/" {
		t.Errorf("the approval lapsed: %s", got)
	}
	w.requireNeverSent(taxi)
}
