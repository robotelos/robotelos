// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package scenarios

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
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

// laterCatalog is the transport catalog with a restaurant that may answer later, and the capability that reads one booking.
func laterCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := transportCatalog(t).List()
	for i := range defs {
		if defs[i].ID == "restaurant.reserve" {
			defs[i].AnsweredLater = &taskplanner.AnsweredLater{
				Requested:     taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"requested"`)},
				Read:          "restaurant.status",
				WithinSeconds: 3600,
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
	w.catalog = laterCatalog(t)
	restaurant := &taking{}
	w.providers["restaurant.reserve"] = restaurant
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "On it")
	w.eventually("the request to be answered", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND state = 'SUCCEEDED'`) == 1
	})
	w.eventually("the run to come to rest", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING' AND lease_until IS NULL AND wake_at IS NULL`) == 1
	})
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
	if calls := restaurant.calls.Load(); calls != 1 {
		t.Errorf("the request was sent once: %d", calls)
	}
}
