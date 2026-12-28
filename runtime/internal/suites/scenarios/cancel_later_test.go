// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package scenarios

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A cancel is a request too (ADR 0061 decisions 2 and 3, robotelos/robotelos#1035): the restaurant may accept it, answer later or
// refuse it, and it may charge.

// fixed is a provider that answers every call with the same result.
type fixed struct {
	calls  atomic.Int32
	result atomic.Value // string
}

func fixedAnswer(result string) *fixed {
	p := &fixed{}
	p.result.Store(result)
	return p
}

func (p *fixed) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	p.calls.Add(1)
	return json.RawMessage(p.result.Load().(string)), nil
}

func (p *fixed) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func standing(status string) string {
	return `{"status":"` + status + `","reservation_id":"R-1"}`
}

// laterCancelWorld is a restaurant whose booking, cancel and reading answer as given. within is how long an answer may take, in seconds.
func laterCancelWorld(t *testing.T, booked, cancelled, read string, within int) (w *world, cancel, status *fixed) {
	t.Helper()
	booking := fixedAnswer(booked)
	cancel, status = fixedAnswer(cancelled), fixedAnswer(read)
	w, _ = supersedeWorld(t, realCancel(t), true)
	w.providers["restaurant.reserve"] = sameSource{booking, "fake"}
	w.providers["restaurant.cancel"] = sameSource{cancel, "fake"}
	w.providers["restaurant.status"] = status
	cat := w.catalog.(Catalog)
	later := func(value string) *taskplanner.AnsweredLater {
		return &taskplanner.AnsweredLater{
			Requested: taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"` + value + `"`)},
			Read:      "restaurant.status", EverySeconds: 1, WithinSeconds: within,
		}
	}
	reserve := cat[capabilities.RestaurantReserve]
	reserve.Outputs = append(slices.Clone(reserve.Outputs), "cancel_fee", "cancel_free_until")
	reserve.OptionalOutputs = []string{"cancel_fee", "cancel_free_until"}
	makes := *reserve.Makes
	makes.CancelTerms = &taskplanner.CancelTerms{Fee: "cancel_fee", FreeUntil: "cancel_free_until"}
	reserve.Makes = &makes
	reserve.AnsweredLater = later("requested")
	cat[capabilities.RestaurantReserve] = reserve
	ends := cat[capabilities.RestaurantCancel]
	ends.AnsweredLater = later("cancel_requested")
	cat[capabilities.RestaurantCancel] = ends
	cat[capabilities.RestaurantStatus] = taskplanner.CapabilityDef{
		ID: capabilities.RestaurantStatus, Version: "1", Kind: taskplanner.KindQuery, RetrySafe: true,
		Description: "Reads how a table stands.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"reservation_id"},
			"properties": map[string]any{"reservation_id": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 100.0}},
		},
		Outputs: []string{"status", "reservation_id"},
		Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
	}
	return w, cancel, status
}

// askToCancel books the table, asks to cancel it and leaves the question open.
func askToCancel(t *testing.T, w *world, name string) *talk {
	t.Helper()
	w.start(w.engine(name, engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	w.appendAnswers(cancelProposal(`{}`))
	c.say(cancelTable, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	return c
}

// cancelTerms is what the question said about what the cancel costs.
func (w *world) cancelTerms() map[string]any {
	details, _ := w.approvalFacts()["details"].(map[string]any)
	terms, _ := details["cancel"].(map[string]any)
	return terms
}

func TestTheQuestionForACancelNamesTheFee(t *testing.T) {
	w, _, _ := laterCancelWorld(t, `{"status":"confirmed","reservation_id":"R-1","cancel_fee":"10 EUR"}`, standing("cancelled"), standing("confirmed"), 3600)
	askToCancel(t, w, "engine-fee")
	if terms := w.cancelTerms(); terms["fee"] != "10 EUR" {
		t.Errorf("the question states the fee: %v", w.approvalFacts())
	}
	text, _ := narrator.Fallback(narrator.Fact{ID: "f1", Kind: narrator.KindApprovalRequested, Data: w.approvalFacts()})
	if !strings.Contains(text, "10 EUR") {
		t.Errorf("the fallback question names the fee: %q", text)
	}
}

func TestACancelWhoseCostNobodyStatedIsNeverCalledFree(t *testing.T) {
	w, _, _ := laterCancelWorld(t, standing("confirmed"), standing("cancelled"), standing("confirmed"), 3600)
	askToCancel(t, w, "engine-fee-unknown")
	if terms := w.cancelTerms(); terms["fee"] != "unknown" {
		t.Errorf("the question says that the cost is unknown: %v", w.approvalFacts())
	}
}

func TestACancelThatIsOnlyRequestedEndsTheBookingWhenTheRestaurantSaysSo(t *testing.T) {
	w, cancel, status := laterCancelWorld(t, standing("confirmed"), standing("cancel_requested"), standing("cancel_requested"), 3600)
	c := askToCancel(t, w, "engine-cancel-later")
	w.yesToTheCancel()
	w.eventually("the person to hear that the cancel is only sent", func() bool { return w.factsGiven(narrator.KindWorkRequested) == 1 })
	w.eventually("the restaurant to be asked twice", func() bool { return status.calls.Load() >= 2 })
	if asked := w.factData(narrator.KindWorkRequested); asked["cancel"] != true {
		t.Errorf("the person is told that it is a cancel: %v", asked)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE undone_at IS NULL AND valid_until > now()`); n != 1 {
		t.Errorf("the booking still stands: %d", n)
	}
	status.result.Store(standing("cancelled"))
	c.hear("Done:")
	if n := cancel.calls.Load(); n != 1 {
		t.Errorf("the cancel is sent once: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE undone_at IS NULL AND valid_until > now()`); n != 0 {
		t.Errorf("the booking has ended: %d", n)
	}
	w.appendAnswers(cancelProposal(`{}`))
	if err := c.conv.Send(w.ctx, cancelTable); err != nil {
		t.Fatal(err)
	}
	w.eventually("the person to hear that there is nothing to cancel", func() bool { return w.stopReason() == "BOOKING_UNKNOWN" })
}

func TestACancelThatTheRestaurantRefusesLaterLeavesTheBooking(t *testing.T) {
	w, cancel, _ := laterCancelWorld(t, standing("confirmed"), standing("cancel_requested"), standing("confirmed"), 3600)
	askToCancel(t, w, "engine-cancel-refused")
	w.yesToTheCancel()
	w.eventually("the person to be told", func() bool { return w.stopData() != nil })
	data := w.stopData()
	if data["reason"] != narrator.StopRefused || data[narrator.DataCancelRefused] != true {
		t.Errorf("the person hears that it was not cancelled: %v", data)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE undone_at IS NULL AND valid_until > now()`); n != 1 {
		t.Errorf("the booking stands: %d", n)
	}
	if n := cancel.calls.Load(); n != 1 {
		t.Errorf("the cancel is not sent again: %d", n)
	}
}

func TestACancelNobodyAnswersLeavesTheBookingPossiblyStanding(t *testing.T) {
	w, cancel, _ := laterCancelWorld(t, standing("confirmed"), standing("cancel_requested"), standing("cancel_requested"), 3)
	askToCancel(t, w, "engine-cancel-silent")
	w.yesToTheCancel()
	w.eventually("the person to be told", func() bool { return w.stopData() != nil })
	data := w.stopData()
	if uncertain, _ := data["uncertain"].([]any); data["reason"] != narrator.StopUnanswered || len(uncertain) != 1 {
		t.Errorf("the cancel is still open: %v", data)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE undone_at IS NULL AND valid_until > now()`); n != 1 {
		t.Errorf("the booking may still stand: %d", n)
	}
	if n := cancel.calls.Load(); n != 1 {
		t.Errorf("the cancel is not sent again: %d", n)
	}
}

func TestARequestNobodyAnswersIsOfferedForCancel(t *testing.T) {
	w, cancel, _ := laterCancelWorld(t, standing("requested"), standing("cancelled"), standing("requested"), 3)
	w.start(w.engine("engine-offer-cancel", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "not confirmed yet")
	w.eventually("the person to be told", func() bool { return w.stopData() != nil })
	if data := w.stopData(); data["canCancel"] != true {
		t.Errorf("the person is offered to cancel it: %v", data)
	}
	if n := cancel.calls.Load(); n != 0 {
		t.Errorf("nothing is cancelled without a yes: %d", n)
	}
	w.appendAnswers(cancelProposal(`{}`))
	c.say(cancelTable, "yes or no")
	if terms := w.cancelTerms(); terms["fee"] != "unknown" {
		t.Errorf("the question states the terms: %v", w.approvalFacts())
	}
}

func TestADeclinedBookingIsNothingToCancel(t *testing.T) {
	w, cancel, _ := laterCancelWorld(t, standing("requested"), standing("cancelled"), standing("declined"), 3600)
	w.start(w.engine("engine-declined-cancel", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "not confirmed yet")
	w.eventually("the person to be told", func() bool { return w.stopData() != nil })
	w.appendAnswers(cancelProposal(`{}`))
	if err := c.conv.Send(w.ctx, cancelTable); err != nil {
		t.Fatal(err)
	}
	w.eventually("the person to hear that there is nothing to cancel", func() bool { return w.stopReason() == "BOOKING_UNKNOWN" })
	if n := cancel.calls.Load(); n != 0 {
		t.Errorf("there is nothing to cancel: %d", n)
	}
}

// cancelledWhileRequested books a table that is only requested, cancels it with a yes and hears that the cancel is accepted.
func cancelledWhileRequested(t *testing.T, name string) (w *world, status *fixed) {
	t.Helper()
	w, _, status = laterCancelWorld(t, standing("requested"), standing("cancelled"), standing("requested"), 3600)
	w.start(w.engine(name, engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "not confirmed yet")
	w.appendAnswers(cancelProposal(`{}`))
	c.say(cancelTable, "yes or no")
	w.yesToTheCancel()
	c.hear("Done:")
	return w, status
}

func TestAConfirmationAfterAnAcceptedCancelIsToldAndNeverDone(t *testing.T) {
	w, status := cancelledWhileRequested(t, "engine-late-yes")
	status.result.Store(standing("confirmed"))
	w.eventually("the person to be told", func() bool { return w.stopData() != nil })
	data := w.stopData()
	if uncertain, _ := data["uncertain"].([]any); data["reason"] != narrator.StopDisputed || len(uncertain) != 1 {
		t.Errorf("the booking may still stand: %v", data)
	}
}

func TestARequestThatWasCancelledEndsWithoutCallingItRefused(t *testing.T) {
	w, status := cancelledWhileRequested(t, "engine-cancelled-wait")
	status.result.Store(standing("cancelled"))
	w.eventually("the person to be told", func() bool { return w.stopData() != nil })
	data := w.stopData()
	if uncertain, _ := data["uncertain"].([]any); data["reason"] != narrator.StopCancelledWait || len(uncertain) != 0 {
		t.Errorf("the person hears that it was cancelled: %v", data)
	}
}
