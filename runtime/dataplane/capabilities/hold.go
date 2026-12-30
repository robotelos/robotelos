// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// TestHold is the id of the capability that exists for tests only: it waits for a number of
// seconds. A scenario that needs something to stop, such as a person who changes their mind while the
// work is running, plans it in front of a real step. It is not part of the product's catalog.
const TestHold = "test.hold"

// MaxHold is the longest wait a step may ask for, in seconds.
const MaxHold = 60

// RegistryWithTest is the product's catalog and the capabilities that exist for tests. A deployment
// uses it only when the operator asks for it (ROBOTELOS_ENGINE_TEST_CAPABILITIES).
func RegistryWithTest() *taskplanner.Registry {
	reg, err := taskplanner.NewRegistry(reminderCreate(), restaurantReserve(), taxiBook(), restaurantCancel(), scheduleList(), schedulePause(), scheduleResume(), scheduleEnd(), testHold(), testRide(), testWalk(), webSearch(), offersCompare(), restaurantSearch(), documentsDates(), documentsCorrect(), photosRead(), draftsWrite(), quotesRecord(), calendarBusy(), appointmentRecord())
	if err != nil {
		panic(err)
	}
	return reg
}

func testHold() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: TestHold, Version: "1",
		Description: "For tests only: waits for a number of seconds and then reports that it is done. Use it when the request asks to wait.",
		Kind:        taskplanner.KindQuery,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"seconds"},
				"properties": map[string]any{
					"seconds": map[string]any{"type": "integer", "minimum": 0.0, "maximum": float64(MaxHold), "description": "How many seconds to wait."},
				},
			},
		},
		Result: taskplanner.Result{
			Outputs: []string{"status"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"done"`)},
		},
		Rules: taskplanner.Rules{RetrySafe: true},
	}
}

// Hold is the provider of test.hold. It has no effect in the world, so it keeps no record: a call
// that was ended is simply not done, and asking again waits again.
type Hold struct {
	// Sleep waits for d or until ctx ends, and returns ctx's error in that case. Zero selects a real
	// wait; a test replaces it.
	Sleep func(ctx context.Context, d time.Duration) error
}

var _ engine.Provider = Hold{}

// Invoke implements engine.Provider.
func (h Hold) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		Seconds *int `json:"seconds"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil || in.Seconds == nil || *in.Seconds < 0 || *in.Seconds > MaxHold {
		return nil, fmt.Errorf("capabilities: test.hold needs a number of seconds from 0 to %d", MaxHold)
	}
	sleep := h.Sleep
	if sleep == nil {
		sleep = wait
	}
	if err := sleep(ctx, time.Duration(*in.Seconds)*time.Second); err != nil {
		return nil, fmt.Errorf("capabilities: the wait was ended: %w", err)
	}
	return json.RawMessage(`{"status":"done"}`), nil
}

// Lookup implements engine.Provider: there is no evidence, because nothing happened.
func (Hold) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
