// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The two ways to get somewhere that exist for tests only. The ride costs money, so it waits for the
// person's yes; the walk is free. They serve the same purpose, so a person who does not want the
// ride can be offered the walk (ADR 0002, approvals and alternatives).
const (
	TestRide = "test.ride"
	TestWalk = "test.walk"
)

func testTrip(id, description string, approval taskplanner.ApprovalRule, status string) taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: id, Version: "1", Description: description, Kind: taskplanner.KindAction, Serves: []string{"transport"},
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"to"},
				"properties": map[string]any{"to": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 80.0, "description": "Where the person wants to get."}},
			},
		},
		Result: taskplanner.Result{
			Outputs: []string{"status"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"` + status + `"`)},
		},
		Rules: taskplanner.Rules{
			RetrySafe: true,
			Approval:  approval,
		},
	}
}

func testRide() taskplanner.CapabilityDef {
	return testTrip(TestRide, "For tests only: books a taxi to a place. It costs money, so the person must say yes before it is booked.", taskplanner.AskAlways, "booked")
}

func testWalk() taskplanner.CapabilityDef {
	return testTrip(TestWalk, "For tests only: plans the way on foot to a place. It is free and needs no yes.", taskplanner.AskUnattended, "planned")
}

// Trip is the provider of test.ride and test.walk. Neither has an effect in the world; the ledger
// of the engine is what shows that one was sent, so the provider keeps no record.
type Trip struct{}

var _ engine.Provider = Trip{}

// Invoke implements engine.Provider.
func (Trip) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		To string `json:"to"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil || in.To == "" {
		return nil, fmt.Errorf("capabilities: %s needs a destination", c.Capability)
	}
	switch c.Capability {
	case TestRide:
		return json.RawMessage(`{"status":"booked"}`), nil
	case TestWalk:
		return json.RawMessage(`{"status":"planned"}`), nil
	}
	return nil, fmt.Errorf("capabilities: %s is not a trip", c.Capability)
}

// Lookup implements engine.Provider: there is no evidence, because nothing happened.
func (Trip) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}
