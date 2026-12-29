// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package scenarios

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A stop that finds a booking which went through anyway offers to cancel exactly that booking, and cancels it only after the person's yes
// (robotelos/robotelos#1007). Only the test catalog can cancel (robotelos/robotelos#300).

// bookedThenSilent books with the provider and then does not come back until the call is ended: the person says stop meanwhile.
type bookedThenSilent struct {
	engine.Provider
	source  string
	entered chan struct{}
}

func (b *bookedThenSilent) Source() string { return b.source }

func (b *bookedThenSilent) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	if _, err := b.Provider.Invoke(ctx, c); err != nil {
		return nil, err
	}
	close(b.entered)
	<-ctx.Done()
	return nil, ctx.Err()
}

func stoppedWhileBooking(t *testing.T, without ...string) (*world, func() int) {
	t.Helper()
	w, stub := supersedeWorld(t, realCancel(t), true)
	reserve := w.providers["restaurant.reserve"]
	held := &bookedThenSilent{Provider: reserve, source: reserve.(engine.Sourced).Source(), entered: make(chan struct{})}
	w.providers["restaurant.reserve"] = held
	for _, capability := range without {
		delete(w.providers, capability)
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	select {
	case <-held.entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the booking never reached the provider")
	}
	account, conversation := w.ids()
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{AccountID: account, ConversationID: conversation,
		TriggerEventID: "evt_stop", Reason: "forget it", By: w.starter()}); err != nil {
		t.Fatal(err)
	}
	return w, func() int { return len(effectsOf(stub, "restaurant.cancel")) }
}

func (w *world) asksToCancelWhatStayed() {
	w.t.Helper()
	w.eventually("the question whether to cancel the booking that stayed", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
}

func TestAStopThatFindsTheBookingAsksWhetherToCancelItAndCancelsAfterAYes(t *testing.T) {
	w, cancels := stoppedWhileBooking(t)
	w.asksToCancelWhatStayed()
	w.eventually("the question to name the booking that stayed", func() bool { return w.approvalFacts()["booking"] == true })
	if n := cancels(); n != 0 {
		t.Fatalf("%d cancels before the yes, want none", n)
	}
	w.yesToTheCancel()
	w.eventually("the cancel to reach the provider", func() bool { return cancels() == 1 })
	w.eventually("the runs to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING'`) == 0
	})
	if n := cancels(); n != 1 {
		t.Errorf("%d cancels, want one", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`); n != 1 {
		t.Errorf("%d completed runs, want the one that cancelled", n)
	}
}

func TestANoAfterAStopLeavesTheBooking(t *testing.T) {
	w, cancels := stoppedWhileBooking(t)
	w.asksToCancelWhatStayed()
	if err := w.decide("REJECT", "evt_keep"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the runs to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING'`) == 0
	})
	if n := cancels(); n != 0 {
		t.Errorf("%d cancels after a no, want none", n)
	}
}

func TestAStopBeforeAnythingWasSentOffersNoCancel(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval of the taxi to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	before := w.approvalWaits()
	account, conversation := w.ids()
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{AccountID: account, ConversationID: conversation,
		TriggerEventID: "evt_stop", Reason: "forget it", By: w.starter()}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to be stopped", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	time.Sleep(500 * time.Millisecond)
	if n := w.approvalWaits(); n != before {
		t.Errorf("%d questions, want %d: nothing was sent, so nothing is offered", n, before)
	}
}

// Where nothing can cancel, as in the product catalog today (robotelos/robotelos#300), the person is told what stayed and asked nothing.
func TestAStopOffersNothingWhereNothingCanCancel(t *testing.T) {
	w, _ := stoppedWhileBooking(t, "restaurant.cancel")
	w.eventually("the run to be stopped", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 1 {
		t.Errorf("%d runs, want the stopped one only", n)
	}
}
