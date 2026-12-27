//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// TaxiOrWalk gets the person to the restaurant by taxi, which they have to approve, or on foot.
const TaxiOrWalk = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to the restaurant"},
  "steps":[{"key":"by_taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"}},
           {"key":"on_foot","capability":"route.walk","input":{"to":"the restaurant"}}],
  "alternatives":[{"key":"ride","branches":["by_taxi","on_foot"]}]}`

// The check asks back a time nobody said: the request names both times the scripted plans use (table 19:00, taxi 18:30).
const askToGo = "Get me to the restaurant by 19:00 with a taxi at 18:30"

// walker shows the way on foot; it only reads.
type walker struct{ calls atomic.Int32 }

func (w *walker) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	w.calls.Add(1)
	return json.RawMessage(`{"status":"found","route":"Down the street, then left."}`), nil
}

func (w *walker) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// transportCatalog is the restaurant catalog with a taxi that needs a yes and the way on foot, which
// the owner of the catalog says serve the same purpose.
func transportCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := RestaurantRegistry().List()
	for i := range defs {
		if defs[i].ID == "taxi.book" {
			defs[i].Approval = taskplanner.AskAlways
			defs[i].Serves = []string{"transport"}
		}
	}
	defs = append(defs, taskplanner.CapabilityDef{
		ID: "route.walk", Version: "1", Kind: taskplanner.KindQuery, RetrySafe: true,
		Description: "Shows the way on foot.", Serves: []string{"transport"},
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"to"},
			"properties": map[string]any{"to": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 100.0}},
		},
		Outputs: []string{"status", "route"},
		Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"found"`)},
	})
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func transportWorld(t *testing.T) (*world, *walker, *obstest.Observer) {
	t.Helper()
	o := obstest.New(t)
	w := plannerWorld(t, TaxiOrWalk)
	w.catalog = transportCatalog(t)
	w.interp.On(askToGo, InterpretWork)
	walk := &walker{}
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "route.walk": walk}
	w.telemetry = o.Providers
	return w, walk, o
}

// The person says no to the taxi, and the way on foot, which serves the same purpose, takes over:
// the goal is reached, and the taxi was never called.
func TestANoToTheTaxiLetsTheWayOnFootTakeOverAndTheGoalIsReached(t *testing.T) {
	w, walk, o := transportWorld(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Errorf("the taxi was never called: %d, %d", r, inv)
	}
	if walk.calls.Load() != 1 {
		t.Errorf("the way on foot was asked for once: %d", walk.calls.Load())
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("the goal is reached by the other means: %s", got)
	}
	if got := w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'ride.satisfied'`); got != "true" {
		t.Errorf("the set is satisfied: %s", got)
	}
	if n := o.Count("robotelos.engine.fallbacks", "robotelos.capability", "route.walk"); n != 1 {
		t.Errorf("one fallback, to the way on foot: %d", n)
	}
}

// If the person says yes, the taxi is the means and the way on foot is never asked for.
func TestAYesToTheTaxiLeavesTheWayOnFootAlone(t *testing.T) {
	w, walk, _ := transportWorld(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, _ := w.taxi.Counts(); r != 1 {
		t.Errorf("the taxi was booked: %d", r)
	}
	if walk.calls.Load() != 0 {
		t.Errorf("the other means is not used: %d", walk.calls.Load())
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("goal %s", got)
	}
	time.Sleep(300 * time.Millisecond)
	if !strings.Contains(w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'ride.satisfied'`), "true") {
		t.Error("the taxi satisfied the set as well")
	}
}
