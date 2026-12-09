//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/providerstub"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/reservation"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Booking, cancelling and booking again (docs/architecture/design-superseding-capabilities.md), through the whole engine with the provider
// stub as the world.

const (
	cancelTable = "Cancel that table"
	bookAgain   = "Book the same table again"
)

func cancelProposal(reservationID string) string {
	return `{
  "planFormat": "semantic-v1", "intent": "GOAL",
  "goal": {"statement": "Cancel the table", "successCriteria": [{"key": "cancelled", "fact": "cancel.status", "op": "equals", "value": "cancelled"}]},
  "steps": [{"key": "cancel", "capability": "restaurant.cancel", "input": {"reservation_id": "` + reservationID + `"},
             "dependsOn": [], "produces": {"cancel.status": "status"}}]
}`
}

// failingCancel is a provider whose answer never arrives: what happened is not known.
type failingCancel struct{}

func (failingCancel) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	return nil, errors.New("the connection broke")
}

func (failingCancel) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (w *world) appendAnswers(answers ...string) {
	w.model.mu.Lock()
	defer w.model.mu.Unlock()
	for _, a := range answers {
		w.model.answers = append(w.model.answers, json.RawMessage(a))
	}
}

func supersedeWorld(t *testing.T, cancel func(remote *httptest.Server) engine.Provider, cancelRetrySafe bool) (w *world, stub *providerstub.Server) {
	t.Helper()
	stub = providerstub.NewServer()
	if err := providerstub.RegisterRestaurant(stub, providerstub.RestaurantConfirm); err != nil {
		t.Fatal(err)
	}
	remote := httptest.NewServer(stub)
	t.Cleanup(remote.Close)
	reserve, err := reservation.New(remote.URL, remote.Client())
	if err != nil {
		t.Fatal(err)
	}
	w = newWorld(t, ReserveProposal)
	w.providers = map[string]engine.Provider{"restaurant.reserve": reserve, "restaurant.cancel": cancel(remote), "taxi.book": w.taxi}
	cat := RestaurantCatalog()
	def := cat["restaurant.cancel"]
	def.RetrySafe = cancelRetrySafe
	cat["restaurant.cancel"] = def
	w.catalog = cat
	w.interp.On(cancelTable, InterpretWork).On(bookAgain, InterpretWork)
	return w, stub
}

func effectsOf(stub *providerstub.Server, capability string) []providerstub.Effect {
	var out []providerstub.Effect
	for _, e := range stub.Effects() {
		if e.Capability == capability {
			out = append(out, e)
		}
	}
	return out
}

func reservationIDOf(t *testing.T, e providerstub.Effect) string {
	t.Helper()
	var r struct {
		ID string `json:"reservation_id"`
	}
	if err := json.Unmarshal(e.Result, &r); err != nil || r.ID == "" {
		t.Fatalf("no reservation id in %s: %v", e.Result, err)
	}
	return r.ID
}

// Book X, cancel X, book X again: the provider holds two bookings and one cancel, the second booking is on a new key, and when the engine
// crashes after the provider took the second booking, the retry finds it on that key: it stays one booking.
func TestBookCancelBookIsTwoBookingsAndOneCancelAndARetryKeepsTheNewKey(t *testing.T) {
	w, stub := supersedeWorld(t, func(remote *httptest.Server) engine.Provider {
		p, err := reservation.NewFor("restaurant.cancel", remote.URL, remote.Client())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}, true)
	var dispatches atomic.Int32
	var crashed sync.Once
	first := w.start(w.engine("engine-supersede-a", engine.Hooks{AfterDispatch: func(key string) error {
		if !strings.HasPrefix(key, "c/") || dispatches.Add(1) != 3 {
			return nil
		}
		var crash error
		crashed.Do(func() { crash = engine.ErrCrash }) // after the provider took the second booking
		return crash
	}}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 1 {
		t.Fatalf("%d bookings after the first request, want 1", len(booked))
	}
	w.appendAnswers(cancelProposal(reservationIDOf(t, booked[0])), ReserveProposal)
	c.say(cancelTable, "Done:")
	if got := len(effectsOf(stub, "restaurant.cancel")); got != 1 {
		t.Fatalf("%d cancels, want 1", got)
	}
	if err := c.conv.Send(w.ctx, bookAgain); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if !errors.Is(err, engine.ErrCrash) {
			t.Fatalf("the first engine stopped with %v, want the simulated crash", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the first engine did not stop after the second booking")
	}
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 2 {
		t.Fatalf("%d bookings after the crash, want 2: the second booking is a new one", got)
	}
	w.start(w.engine("engine-supersede-b", engine.Hooks{}))
	c.hear("Done:")

	reserves := effectsOf(stub, "restaurant.reserve")
	if len(reserves) != 2 || len(effectsOf(stub, "restaurant.cancel")) != 1 {
		t.Fatalf("effects: %d bookings and %d cancels, want 2 and 1", len(reserves), len(effectsOf(stub, "restaurant.cancel")))
	}
	if reserves[0].IdempotencyKey == reserves[1].IdempotencyKey {
		t.Fatalf("both bookings are on the key %q", reserves[0].IdempotencyKey)
	}
	keys := w.str(`SELECT string_agg(idempotency_key, ',' ORDER BY created_at) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`)
	parts := strings.Split(keys, ",")
	if len(parts) != 2 || parts[1] != parts[0]+"/1" {
		t.Errorf("the ledger keys of the bookings are %q, want the second to be the first and /1", keys)
	}
	for _, e := range reserves {
		if !strings.Contains(keys, e.IdempotencyKey) {
			t.Errorf("the provider holds a booking on %q, which the ledger does not", e.IdempotencyKey)
		}
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND state = 'SUCCEEDED'`); got != 2 {
		t.Errorf("%d bookings succeeded in the ledger, want 2", got)
	}
}

// A cancel whose outcome is not known neither releases the key nor lets the rebooking go out under the old key: the run that would send it
// stops as for any outcome that is not known, and the provider holds one booking.
func TestARebookingAfterACancelWithAnUnknownOutcomeIsHeldBackAndTheRunStops(t *testing.T) {
	w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return failingCancel{} }, false)
	w.start(w.engine("engine-supersede-u", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 1 {
		t.Fatalf("%d bookings, want 1", len(booked))
	}
	w.appendAnswers(cancelProposal(reservationIDOf(t, booked[0])), ReserveProposal)
	if err := c.conv.Send(w.ctx, cancelTable); err != nil {
		t.Fatal(err)
	}
	w.eventually("the cancel to be unknown and its run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel' AND state = 'UNKNOWN'`) == 1 &&
			w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%unknown%'`) == 1
	})
	if err := c.conv.Send(w.ctx, bookAgain); err != nil {
		t.Fatal(err)
	}
	w.eventually("the rebooking run to stop, held back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%'`) == 1
	})
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 1 {
		t.Errorf("%d bookings at the provider, want 1: the rebooking was not sent", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got != 1 {
		t.Errorf("%d booking operations in the ledger, want 1: the rebooking left no intent", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%' AND pause_reason LIKE '%c/%'`); got != 1 {
		t.Errorf("the stop does not name the held back step")
	}
}
