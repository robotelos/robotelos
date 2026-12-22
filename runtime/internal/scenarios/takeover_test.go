//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Two gaps that the dinner journey (PA-J02, robotelos/robotelos#781) found, shown here with a second, unrelated source: a taxi.

// crashAfterFirst is an engine hook that dies once, right after the provider took the first effect.
func crashAfterFirst(p *Restaurant) engine.Hooks {
	var once sync.Once
	return engine.Hooks{AfterDispatch: func(string) error {
		var crash error
		if n, _ := p.Counts(); n == 1 {
			once.Do(func() { crash = engine.ErrCrash })
		}
		return crash
	}}
}

// An engine dies right after it sent a step the person said yes to. The run was woken by the yes, so its wake time is still the end of the
// question; the next engine takes it up as soon as the lease ends, finds the taxi under the same key, and books nothing again.
func TestACrashAfterAnApprovedStepWasSentIsTakenUpWhenTheLeaseEnds(t *testing.T) {
	w := plannerWorld(t, JustATaxi)
	w.catalog = withApproval(t)
	w.interp.On(askToGo, InterpretWork)
	first := w.start(w.engine("engine-1", crashAfterFirst(w.taxi)))
	go func() {
		if err := <-first; !errors.Is(err, engine.ErrCrash) {
			t.Errorf("the first engine ended with %v, want the crash", err)
		}
		w.start(w.engine("engine-2", engine.Hooks{}))
	}()
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if n, inv := w.taxi.Counts(); n != 1 || inv != 1 {
		t.Errorf("%d taxis in %d calls, want one that the next engine looked up", n, inv)
	}
	if n := w.saidTimes(nil, "Done:"); n != 1 {
		t.Errorf("Done was said %d times, want once", n)
	}
}

// ridesOffered lists the taxis free at a time, each with a button that books it.
func ridesOffered() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: "rides.offered", Version: "1", Kind: taskplanner.KindQuery, RetrySafe: true,
		Description: "Lists the taxis free at a time.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"time"},
			"properties": map[string]any{"time": map[string]any{"type": "string", "format": "local-time"}},
		},
		Outputs: []string{"rides", "count"},
		Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
		Presents: &taskplanner.Presentation{
			Widget: taskplanner.WidgetList, From: "rides", Title: "company", Details: []string{"time"},
			Actions: []taskplanner.WidgetAction{{ID: "book", Icon: "check", Capability: capabilities.TaxiBook, Input: map[string]string{"date": "date", "time": "time"}}},
		},
	}
}

type rides struct{}

func (rides) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	return json.RawMessage(`{"rides":[{"company":"City Cabs","date":"2030-06-15","time":"18:30"}],"count":1}`), nil
}

func (rides) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// A taxi booked with a widget's button is cancelled by the company before its time. The successor does the press again, planned from the
// same report without a model: after the person's yes the same taxi is booked anew, and the first goal stays achieved.
func TestTheSuccessorOfAPressDoesThePressAgain(t *testing.T) {
	const which = "Which taxis are free at 18:30?"
	list := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + which + `",
	  "successCriteria":[{"key":"listed","fact":"rides.count","op":"exists"}]},
	  "steps":[{"key":"list","capability":"rides.offered","input":{"time":"18:30"},"dependsOn":[],"produces":{"rides.list":"rides","rides.count":"count"}}]}`
	w := newWorld(t, list)
	reg, err := taskplanner.NewRegistry(append(RestaurantRegistry().List(), ridesOffered())...)
	if err != nil {
		t.Fatal(err)
	}
	w.catalog = reg
	w.providers = map[string]engine.Provider{"rides.offered": rides{}, capabilities.TaxiBook: w.taxi}
	w.interp.On(which, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.Start(w.ctx, "concierge", "Rides")
	if err != nil {
		t.Fatal(err)
	}
	id := "srf_list:rides.offered"
	w.widgetOf(conv, id, w.askIn(conv, which))
	if err := conv.Act(w.ctx, id, "book-r0"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the taxi to be kept", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = 'taxi/R-1' AND undone_at IS NULL`) == 1
	})
	if got := w.observe(cancelled("taxi/R-1", 1)); !got.Applied || got.Followed != 1 {
		t.Fatalf("the cancel: %+v, want kept and one successor", got)
	}
	w.yesToTheSuccessor(successorCase{provider: func(w *world) *Restaurant { return w.taxi }})
	w.eventually("the successor to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED' AND follows_goal_id IS NOT NULL`) == 1
	})
	if n, _ := w.taxi.Counts(); n != 2 {
		t.Errorf("%d taxis, want the first and the new one", n)
	}
	if n := planned(w); n != 1 {
		t.Errorf("%d planning calls, want the list only: a press and its successor are planned without the model", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = 'taxi/R-2' AND undone_at IS NULL`); n != 1 {
		t.Error("the new taxi is not kept as an effect")
	}
}
