// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A cancel refused because the request was not processed yet is sent again once the booking is confirmed, under the yes the person gave,
// and only at terms that are the same (ADR 0061 decision 3, robotelos/robotelos#1035).

// refusesOnce is a restaurant that does not know the booking yet when it is first asked to cancel it.
type refusesOnce struct{ calls atomic.Int32 }

func (p *refusesOnce) Source() string { return "fake" }

func (p *refusesOnce) InvokeOutcome(context.Context, engine.Call) (engine.ProviderOutcome, error) {
	if p.calls.Add(1) == 1 {
		return engine.ProviderOutcome{Status: engine.OutcomeNotApplied, Reason: "not processed yet"}, nil
	}
	return engine.ProviderOutcome{Status: engine.OutcomeApplied, Result: json.RawMessage(standing("cancelled")), EvidenceReference: "R-1"}, nil
}

func (p *refusesOnce) LookupOutcome(context.Context, engine.Call) (engine.ProviderOutcome, bool, error) {
	return engine.ProviderOutcome{}, false, nil
}

func (p *refusesOnce) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	return nil, errors.New("the engine asks for the outcome")
}

func (p *refusesOnce) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func atFee(status, fee string) string {
	return `{"status":"` + status + `","reservation_id":"R-1","cancel_fee":"` + fee + `"}`
}

// cancelledTooEarly books a table that is only requested, at a fee of 10 EUR, and has the yes to its cancel refused.
func cancelledTooEarly(t *testing.T, name string) (w *world, c *talk, cancel *refusesOnce, status *fixed) {
	t.Helper()
	w, _, status = laterCancelWorld(t, atFee("requested", "10 EUR"), standing("cancelled"), atFee("requested", "10 EUR"), 3600)
	cancel = &refusesOnce{}
	w.providers["restaurant.cancel"] = cancel
	w.start(w.engine(name, engine.Hooks{}))
	c = w.converse()
	c.say("Book a table for two at 19:00", "not confirmed yet")
	w.appendAnswers(cancelProposal(`{}`))
	c.say(cancelTable, "yes or no")
	w.yesToTheCancel()
	w.eventually("the cancel to be refused", func() bool { return cancel.calls.Load() == 1 })
	w.eventually("the person to hear that it is sent again later", func() bool {
		d := w.factData(narrator.KindWorkRequested)
		return d["early"] == true
	})
	return w, c, cancel, status
}

// stoppedFor is the data of the stop that names the reason.
func (w *world) stoppedFor(reason string) map[string]any {
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindWorkStopped && f.Data["reason"] == reason {
				return f.Data
			}
		}
	}
	return nil
}

func TestACancelRefusedTooEarlyIsSentAgainOnceTheBookingIsConfirmed(t *testing.T) {
	w, _, cancel, status := cancelledTooEarly(t, "engine-again")
	status.result.Store(atFee("confirmed", "10 EUR"))
	w.eventually("the cancel to be sent again", func() bool { return cancel.calls.Load() == 2 })
	w.eventually("the booking to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE undone_at IS NULL AND valid_until > now()`) == 0
	})
	if n := w.approvalWaits(); n != 1 {
		t.Errorf("the person is not asked again: %d questions", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); n != 2 {
		t.Errorf("the second cancel is an Operation of its own: %d", n)
	}
}

func TestWorseTermsSendNothingBeforeANewYes(t *testing.T) {
	w, c, cancel, status := cancelledTooEarly(t, "engine-again-terms")
	status.result.Store(atFee("confirmed", "20 EUR"))
	w.eventually("the person to hear the new terms", func() bool { return w.stoppedFor(narrator.StopTermsChanged) != nil })
	terms, _ := w.stoppedFor(narrator.StopTermsChanged)["terms"].(map[string]any)
	if terms["fee"] != "20 EUR" || cancel.calls.Load() != 1 {
		t.Errorf("nothing is sent at %v: %d cancels", terms, cancel.calls.Load())
	}
	w.appendAnswers(cancelProposal(`{}`))
	c.say(cancelTable, "yes or no")
	if terms := w.cancelTerms(); terms["fee"] != "20 EUR" {
		t.Errorf("the new question names the new fee: %v", terms)
	}
	w.yesToTheCancel()
	w.eventually("the cancel to be sent after the new yes", func() bool { return cancel.calls.Load() == 2 })
}

func TestNoSecondCancelForABookingThatIsDeclined(t *testing.T) {
	w, _, cancel, status := cancelledTooEarly(t, "engine-again-declined")
	status.result.Store(atFee("declined", "10 EUR"))
	w.eventually("the person to hear that there is nothing to cancel", func() bool { return w.stoppedFor(narrator.StopNothingToCancel) != nil })
	if n := cancel.calls.Load(); n != 1 {
		t.Errorf("nothing is sent again: %d", n)
	}
}
