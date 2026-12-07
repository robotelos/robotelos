// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestTheNarratorIsNotShownTheModelsQuestionsWhenTheAsksCarryTheMeaning(t *testing.T) {
	d := taskplanner.Decision{
		Kind:      taskplanner.DecideClarify,
		Questions: []string{"Wann soll ich dich erinnern?"}, // the planner's language, not the person's
		Asks:      []taskplanner.Ask{{Capability: "reminder.create", Field: "at", Reason: "MISSING"}},
	}
	data := needsInput(d, emptyCatalog(t))
	if _, shown := data["questions"]; shown {
		t.Errorf("the model's own question would be copied in its language: %v", data["questions"])
	}
	if asks, _ := data["ask"].([]map[string]any); len(asks) != 1 {
		t.Errorf("the asks stay: %v", data["ask"])
	}
}

func TestAnInvalidValueTellsTheNarratorTheSupportedConstraint(t *testing.T) {
	reg, err := taskplanner.NewRegistry(taskplanner.CapabilityDef{
		ID: "test.hold", Version: "1", Kind: taskplanner.KindQuery, Description: "Wait for a number of seconds.",
		Outputs: []string{"status"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"seconds"},
			"properties": map[string]any{"seconds": map[string]any{"type": "integer", "minimum": 0.0, "maximum": 60.0, "description": "How many seconds to wait."}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := taskplanner.Decision{Kind: taskplanner.DecideClarify, Asks: []taskplanner.Ask{{Capability: "test.hold", Field: "seconds", Reason: taskplanner.AskInvalid}}}
	data := needsInput(d, reg)
	asks, _ := data["ask"].([]map[string]any)
	if len(asks) != 1 {
		t.Fatalf("the narrator needs the invalid reason and the supported limit: %+v", data)
	}
	constraint, _ := asks[0]["constraint"].(string)
	if asks[0]["reason"] != taskplanner.AskInvalid || !strings.Contains(constraint, "60") {
		t.Fatalf("the narrator needs the invalid reason and the supported limit: %+v", data)
	}
}

type noCatalog struct{}

func (noCatalog) Lookup(string) (taskplanner.CapabilityDef, bool) {
	return taskplanner.CapabilityDef{}, false
}
func (noCatalog) List() []taskplanner.CapabilityDef { return nil }

func emptyCatalog(*testing.T) taskplanner.Catalog { return noCatalog{} }

func TestTheModelsQuestionsAreTheFallbackWhenThereAreNoAsks(t *testing.T) {
	d := taskplanner.Decision{Kind: taskplanner.DecideClarify, Questions: []string{"At what time?"}}
	data := needsInput(d, emptyCatalog(t))
	if qs, _ := data["questions"].([]string); len(qs) != 1 {
		t.Errorf("without asks the question is all there is to say: %v", data)
	}
}
