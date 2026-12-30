// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package scenarios

import (
	"context"
	"encoding/json"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A restaurant that has only received the request (ADR 0061, robotelos/robotelos#1033).

type taking struct{ calls atomic.Int32 }

func (p *taking) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	p.calls.Add(1)
	return json.RawMessage(`{"status":"requested","reservation_id":"R-1"}`), nil
}

func (p *taking) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// reading is what the restaurant says when it is asked how the booking stands.
type reading struct {
	calls  atomic.Int32
	status atomic.Value // string
}

func (p *reading) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	p.calls.Add(1)
	return json.RawMessage(`{"status":"` + p.status.Load().(string) + `","reservation_id":"R-1"}`), nil
}

func (p *reading) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// requestedWorld is a table that is only requested and a taxi that depends on it, until the request is sent and the person was told.
func requestedWorld(t *testing.T, within int) (*world, *taking, *reading) {
	t.Helper()
	w, _, _ := replanWorld(t, TableThenTaxi)
	w.catalog = laterCatalog(t, within)
	restaurant, status := &taking{}, &reading{}
	status.status.Store("requested")
	w.providers["restaurant.reserve"], w.providers["restaurant.status"] = restaurant, status
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "On it")
	w.eventually("the person to hear that the table is only requested", func() bool { return w.factsGiven(narrator.KindWorkRequested) == 1 })
	w.eventually("the restaurant to be asked how it stands", func() bool { return status.calls.Load() > 0 })
	return w, restaurant, status
}

// factsGiven is how often the narrator was given a fact of the kind.
func (w *world) factsGiven(kind string) int {
	n := 0
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == kind {
				n++
			}
		}
	}
	return n
}

// factData is the data of the last fact of the kind that the narrator was given.
func (w *world) factData(kind string) map[string]any {
	var out map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == kind {
				out = f.Data
			}
		}
	}
	return out
}

// laterCatalog is the transport catalog with a restaurant that may answer later, and the capability that reads one booking.
func laterCatalog(t *testing.T, within int) *taskplanner.Registry {
	t.Helper()
	defs := transportCatalog(t).List()
	for i := range defs {
		if defs[i].ID == "restaurant.reserve" {
			defs[i].AnsweredLater = &taskplanner.AnsweredLater{
				Requested:     taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"requested"`)},
				Read:          "restaurant.status",
				EverySeconds:  1,
				WithinSeconds: within,
			}
		}
	}
	defs = append(defs, taskplanner.CapabilityDef{
		ID: "restaurant.status", Version: "1", Kind: taskplanner.KindQuery, RetrySafe: true,
		Description: "Reads how a table that was asked for stands.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"reservation_id"},
			"properties": map[string]any{"reservation_id": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 100.0}},
		},
		Outputs: []string{"status", "reservation_id"},
		Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
	})
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestABookingThatIsOnlyRequestedIsKeptAndHoldsWhatDependsOnIt(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi)
	w.catalog = laterCatalog(t, 3600)
	restaurant, status := &taking{}, &reading{}
	status.status.Store("requested")
	w.providers["restaurant.reserve"], w.providers["restaurant.status"] = restaurant, status
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "On it")
	w.eventually("the request to be answered", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND state = 'SUCCEEDED'`) == 1
	})
	w.eventually("the restaurant to be asked twice", func() bool { return status.calls.Load() >= 2 })
	if n := w.count(`SELECT count(*) FROM robotelos_things WHERE external_id = 'R-1'`); n != 1 {
		t.Errorf("the booking is kept as a thing: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = 'booking/R-1' AND undone_at IS NULL`); n != 1 {
		t.Errorf("the restaurant's report about it is waited for: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 0 {
		t.Errorf("requested is not booked: %d goals achieved", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'taxi.book'`); n != 0 {
		t.Errorf("what depends on the table is not sent: %d", n)
	}
	// Asked how it goes, the table is not called done.
	views, err := engine.GoalViews(w.ctx, w.appDB(), alice.Account, w.str(`SELECT conversation_id FROM robotelos_engine_runs`), alice.ID, engine.Owner{})
	if err != nil || len(views) != 1 || slices.Contains(views[0].Done, "table") {
		t.Errorf("the goal as it stands: %+v, %v", views, err)
	}
	if calls := restaurant.calls.Load(); calls != 1 {
		t.Errorf("the request was sent once: %d", calls)
	}
}

func TestAConfirmationLetsTheRestOfTheWorkGoOn(t *testing.T) {
	w, restaurant, status := requestedWorld(t, 3600)
	status.status.Store("confirmed")
	w.eventually("the taxi to be asked about", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	if err := w.decide("APPROVE", "evt_taxi"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
	if calls := restaurant.calls.Load(); calls != 1 {
		t.Errorf("the request was sent once: %d", calls)
	}
	if n := w.factsGiven(narrator.KindWorkRequested); n != 1 {
		t.Errorf("the person heard once that it was only requested: %d", n)
	}
}

func TestADeclinedRequestSendsNothingThatDependsOnIt(t *testing.T) {
	w, _, status := requestedWorld(t, 3600)
	status.status.Store("declined")
	w.eventually("the person to be told", func() bool { return w.stopData() != nil })
	data := w.stopData()
	if data["reason"] != narrator.StopRefused {
		t.Errorf("reason %v", data["reason"])
	}
	if effects, _ := data["effects"].([]any); len(effects) != 0 {
		t.Errorf("a declined table is nothing that was done: %v", effects)
	}
	if _, n := w.taxi.Counts(); n != 0 {
		t.Errorf("the taxi was sent %d times", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = 'booking/R-1' AND undone_at IS NULL`); n != 0 {
		t.Errorf("nothing is waited for about a declined table: %d", n)
	}
}

func TestARequestNobodyAnswersEndsWithoutCancellingOrBookingElsewhere(t *testing.T) {
	w, restaurant, _ := requestedWorld(t, 3)
	w.eventually("the person to be told", func() bool { return w.stopData() != nil })
	data := w.stopData()
	if data["reason"] != narrator.StopUnanswered {
		t.Errorf("reason %v", data["reason"])
	}
	if effects, _ := data["effects"].([]any); len(effects) != 0 {
		t.Errorf("a request is not a booking: %v", effects)
	}
	if uncertain, _ := data["uncertain"].([]any); len(uncertain) != 1 {
		t.Errorf("the request may still be confirmed: %v", uncertain)
	}
	if _, n := w.taxi.Counts(); n != 0 || restaurant.calls.Load() != 1 {
		t.Errorf("something else was sent: taxi %d, restaurant %d", n, restaurant.calls.Load())
	}
}

// An event only wakes (ADR 0052 decision 2): the reading answers.
func TestAnEventThatSaysConfirmedDoesNotConfirm(t *testing.T) {
	w, _, status := requestedWorld(t, 3600)
	before := status.calls.Load()
	got := w.observe(engine.Observation{Key: "booking/R-1", Version: 1, Value: []byte(`{"status":"confirmed"}`), Source: "provider"})
	if !got.Applied || got.Woken != 1 {
		t.Fatalf("the event: %+v, want kept and the run woken", got)
	}
	w.eventually("the restaurant to be asked again", func() bool { return status.calls.Load() > before })
	if _, n := w.taxi.Counts(); n != 0 || w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) != 0 {
		t.Errorf("an event confirmed the table: taxi %d", n)
	}
}
