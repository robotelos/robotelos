//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// What commits the person waits for their yes in the product's own catalog (robotelos/robotelos#874). Each case is a booking of another
// kind; the press of a button is TestPAJ02_TheChosenPlaceIsBookedOnlyAfterAYesToExactlyIt, on the same catalog.

type bookingCase struct {
	name, asks, plan, capability string
	made                         func(w *world) (effects, calls int)
}

var bookingCases = []bookingCase{
	{"table", "Book a table for two at 19:00", ReserveAnswer, capabilities.RestaurantReserve, func(w *world) (int, int) { return w.rest.Counts() }},
	{"taxi", askToGo, JustATaxi, capabilities.TaxiBook, func(w *world) (int, int) { return w.taxi.Counts() }},
}

func eachBooking(t *testing.T, run func(t *testing.T, w *world, b bookingCase)) {
	t.Helper()
	for _, b := range bookingCases {
		t.Run(b.name, func(t *testing.T) {
			w := plannerWorld(t, b.plan)
			w.catalog = capabilities.Registry()
			w.interp.On(b.asks, InterpretWork)
			run(t, w, b)
		})
	}
}

func TestBY1_AProductBookingIsMadeOnlyAfterTheYes(t *testing.T) {
	eachBooking(t, func(t *testing.T, w *world, b bookingCase) {
		t.Helper()
		w.start(w.engine("engine-1", engine.Hooks{}))
		w.ask(b.asks, "yes or no")
		w.eventually("the booking to wait for the yes", func() bool { return w.openApprovals() == 1 })
		time.Sleep(500 * time.Millisecond) // long enough for a booking sent too early
		if n, calls := b.made(w); n != 0 || calls != 0 {
			t.Fatalf("booked before the yes: %d effects, %d calls", n, calls)
		}
		if err := w.decide("APPROVE", "evt_yes"); err != nil {
			t.Fatal(err)
		}
		w.eventually("the goal to be achieved", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
		})
		if n, calls := b.made(w); n != 1 || calls != 1 {
			t.Errorf("after the yes: %d effects, %d calls, want one", n, calls)
		}
	})
}

func TestBY2_AProductBookingIsNotMadeAfterANo(t *testing.T) {
	eachBooking(t, func(t *testing.T, w *world, b bookingCase) {
		t.Helper()
		w.start(w.engine("engine-1", engine.Hooks{}))
		w.ask(b.asks, "yes or no")
		w.eventually("the booking to wait for the yes", func() bool { return w.openApprovals() == 1 })
		if err := w.decide("REJECT", "evt_no"); err != nil {
			t.Fatal(err)
		}
		w.eventually("the run to end", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
		})
		if n, calls := b.made(w); n != 0 || calls != 0 {
			t.Errorf("after the no: %d effects, %d calls", n, calls)
		}
	})
}

// A plan can be older than the rule: it was admitted when the capability asked for no yes, and its Operation was written but not sent
// before the process ended. The next process has the rule. What the plan says does not count: nothing is sent, and the person is told.
func TestBY3_AStoredPlanWithoutTheMarkSendsNothing(t *testing.T) {
	eachBooking(t, func(t *testing.T, w *world, b bookingCase) {
		t.Helper()
		w.catalog = RestaurantRegistry() // bookings on request, as before the rule
		crashed := w.start(w.engine("engine-old", engine.Hooks{AfterIntent: func(key string) error {
			if strings.HasPrefix(key, "c/") {
				return engine.ErrCrash
			}
			return nil
		}}))
		conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
		if err != nil {
			t.Fatal(err)
		}
		if err := conv.Send(w.ctx, b.asks); err != nil {
			t.Fatal(err)
		}
		select {
		case <-crashed:
		case <-time.After(30 * time.Second):
			t.Fatal("the first engine did not stop")
		}
		if s := w.str(`SELECT state FROM robotelos_engine_operations WHERE capability = $1`, b.capability); s != "AUTHORIZED" {
			t.Fatalf("the booking is %s, want written and not sent", s)
		}
		var plan taskplanner.Plan
		if err := json.Unmarshal([]byte(w.str(`SELECT plan::text FROM robotelos_engine_runs`)), &plan); err != nil || len(plan.Steps) != 1 || plan.Steps[0].Approval {
			t.Fatalf("the stored plan: %+v, %v", plan, err)
		}

		w.catalog = capabilities.Registry()
		w.start(w.engine("engine-new", engine.Hooks{}))
		w.eventually("the booking to be refused", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state = 'FAILED' AND outcome_code = 'CAPABILITY_CHANGED' AND attempt = 0`, b.capability) == 1
		})
		w.eventually("the person to be told", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'conversation.post' AND state = 'SUCCEEDED' AND input::text LIKE '%CAPABILITY_CHANGED%'`) == 1
		})
		if n, calls := b.made(w); n != 0 || calls != 0 {
			t.Errorf("sent without a yes: %d effects, %d calls", n, calls)
		}
	})
}

// losing is a provider whose first request never arrives: nothing took effect and there is no record of it.
type losing struct {
	engine.Provider
	mu    sync.Mutex
	calls int
}

func (l *losing) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	l.mu.Lock()
	l.calls++
	first := l.calls == 1
	l.mu.Unlock()
	if first {
		return nil, errors.New("the connection was lost")
	}
	return l.Provider.Invoke(ctx, c)
}

func (l *losing) sent() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

// lostBooking is the world of a booking whose first request is lost in an engine that ends right after it. The run stands where the next
// engine finds it.
func lostBooking(t *testing.T, w *world, b bookingCase, approve bool) *losing {
	t.Helper()
	inner := map[string]engine.Provider{capabilities.RestaurantReserve: w.rest, capabilities.TaxiBook: w.taxi}[b.capability]
	l := &losing{Provider: inner}
	w.providers = map[string]engine.Provider{b.capability: l}
	crashed := w.start(w.engine("engine-old", engine.Hooks{AfterDispatch: func(key string) error {
		if strings.HasPrefix(key, "c/") {
			return engine.ErrCrash
		}
		return nil
	}}))
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, b.asks); err != nil {
		t.Fatal(err)
	}
	if approve {
		w.eventually("the booking to wait for the yes", func() bool { return w.openApprovals() == 1 })
		if err := w.decide("APPROVE", "evt_yes"); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-crashed:
	case <-time.After(30 * time.Second):
		t.Fatal("the first engine did not stop")
	}
	if n := l.sent(); n != 1 {
		t.Fatalf("sent %d times before the crash, want once", n)
	}
	return l
}

// The booking was sent when its capability asked for no yes, and the answer was lost. The next engine has the rule: it does not send the
// booking again, and it does not say that nothing was sent, because nobody knows.
func TestBY4_ABookingSentBeforeTheRuleIsNeitherRepeatedNorToldAsNotSent(t *testing.T) {
	eachBooking(t, func(t *testing.T, w *world, b bookingCase) {
		t.Helper()
		w.catalog = RestaurantRegistry()
		l := lostBooking(t, w, b, false)
		w.catalog = capabilities.Registry()
		w.start(w.engine("engine-new", engine.Hooks{}))
		w.eventually("the person to be told", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'conversation.post' AND state = 'SUCCEEDED' AND input::text LIKE '%UNCERTAIN%'`) == 1
		})
		if n := l.sent(); n != 1 {
			t.Errorf("sent %d times, want no second time without a yes", n)
		}
		if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE outcome_code = 'CAPABILITY_CHANGED' OR input::text LIKE '%CAPABILITY_CHANGED%'`); n != 0 {
			t.Error("it is told as not sent")
		}
	})
}

// A yes holds for the booking it was given for, also when the first request was lost: it is sent again and nobody is asked twice.
func TestBY5_AnApprovedBookingThatGotLostIsSentAgainUnderTheSameYes(t *testing.T) {
	eachBooking(t, func(t *testing.T, w *world, b bookingCase) {
		t.Helper()
		l := lostBooking(t, w, b, true)
		w.start(w.engine("engine-new", engine.Hooks{}))
		w.eventually("the goal to be achieved", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
		})
		if n, _ := b.made(w); n != 1 || l.sent() != 2 {
			t.Errorf("%d bookings in %d requests, want one in two", n, l.sent())
		}
		if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 1 {
			t.Errorf("asked %d times, want once", n)
		}
	})
}
