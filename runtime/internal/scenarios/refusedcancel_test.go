//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A cancel that the provider refuses with evidence that nothing was done (design-cancel-with-approval.md, 3.8). Owner decision: the refusal
// unblocks nothing; it only lets the person be told the truth: the provider refused the cancellation, it was not carried out, and the
// earlier booking is therefore not released.

// refusingCancel is a provider that refuses every cancel: it says that nothing was done.
type refusingCancel struct{}

func (refusingCancel) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	return nil, fmt.Errorf("the restaurant does not cancel this booking: %w", engine.ErrRefused)
}

func (refusingCancel) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (w *world) cancelRefusedMark() bool {
	b, _ := w.stopFacts()[narrator.DataCancelRefused].(bool)
	return b
}

// The run's own cancel is refused: the person is told REFUSED with the mark. A rebooking after it is held back exactly as before (no new
// booking, no intent), and the person is told REFUSED with the mark, not that the outcome is unclear.
func TestARefusedCancelIsToldAsRefusedAndStillHoldsTheRebookingBack(t *testing.T) {
	w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return refusingCancel{} }, true)
	w.start(w.engine("engine-cancel-refused", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	w.appendAnswers(cancelProposal(`{}`), ReserveProposal)
	c.say(cancelTable, "refused")
	if got := w.str(`SELECT state || '/' || COALESCE(outcome_code, '') FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); got != "FAILED/NOT_APPLIED" {
		t.Fatalf("the cancel is %q, want FAILED/NOT_APPLIED", got)
	}
	if got := w.stopReason(); got != narrator.StopRefused || !w.cancelRefusedMark() {
		t.Errorf("the cancel's stop is %v, want REFUSED with the mark", w.stopFacts())
	}
	c.say(bookAgain, "refused")
	w.eventually("the rebooking run to stop, held back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%'`) == 1
	})
	if got := w.stopReason(); got != narrator.StopRefused || !w.cancelRefusedMark() {
		t.Errorf("the rebooking's stop is %v, want REFUSED with the mark", w.stopFacts())
	}
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 1 {
		t.Errorf("%d bookings at the provider, want 1: the rebooking was not sent", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got != 1 {
		t.Errorf("%d booking operations, want 1: the rebooking left no intent", got)
	}
}

// A cancel that failed without evidence (no provider: never sent, no code) holds the rebooking back as before, and the person is told
// that the outcome is not known (UNCERTAIN), without the mark.
func TestAFailedCancelWithoutEvidenceHoldsTheRebookingAndIsToldAsUncertain(t *testing.T) {
	w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return refusingCancel{} }, true)
	delete(w.providers, "restaurant.cancel")
	w.start(w.engine("engine-cancel-failed", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	w.appendAnswers(cancelProposal(`{}`), ReserveProposal)
	c.say(cancelTable, "refused")
	if got := w.str(`SELECT state || '/' || COALESCE(outcome_code, '') FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); got != "FAILED/" {
		t.Fatalf("the cancel is %q, want FAILED without a code", got)
	}
	if w.cancelRefusedMark() {
		t.Errorf("a failure without evidence carries the mark: %v", w.stopFacts())
	}
	c.say(bookAgain, "not sure")
	w.eventually("the rebooking run to stop, held back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%'`) == 1
	})
	if got := w.stopReason(); got != narrator.StopUncertain || w.cancelRefusedMark() {
		t.Errorf("the rebooking's stop is %v, want UNCERTAIN without the mark", w.stopFacts())
	}
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 1 {
		t.Errorf("%d bookings at the provider, want 1", got)
	}
}

// A second cancel of a booking whose first cancel was refused with evidence is held back before anything is written, and told REFUSED with
// the mark.
func TestASecondCancelAfterARefusedCancelIsToldAsRefused(t *testing.T) {
	w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return refusingCancel{} }, true)
	w.start(w.engine("engine-cancel-refused-twice", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	w.appendAnswers(cancelProposal(`{}`), cancelProposal(`{}`))
	c.say(cancelTable, "refused")
	c.say(cancelTable, "refused")
	w.eventually("the second cancel run to stop, held back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%'`) == 1
	})
	if got := w.stopReason(); got != narrator.StopRefused || !w.cancelRefusedMark() {
		t.Errorf("the second cancel's stop is %v, want REFUSED with the mark", w.stopFacts())
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); n != 1 {
		t.Errorf("%d cancel operations, want only the first", n)
	}
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 1 {
		t.Errorf("%d bookings, want 1", got)
	}
}
