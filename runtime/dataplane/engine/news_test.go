// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// An entry is the same entry when the members that make it the same are equal, in whichever output it is; another value of one of them
// makes another entry, and members that are not named change nothing.
func TestAnEntryOfTheNewsIsTheSameByItsDeclaredMembers(t *testing.T) {
	reg, err := taskplanner.NewRegistry(
		taskplanner.CapabilityDef{
			ID: "letters.dates", Version: "1", Description: "Reads dates.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			Outputs:     []string{"items", "timed", "count"}, Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
			News: &taskplanner.News{Outputs: []string{"items", "timed"}, Key: []string{"title", "when.day"}},
		},
		taskplanner.CapabilityDef{
			ID: "shifts.list", Version: "1", Description: "Lists shifts.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			Outputs:     []string{"shifts"}, Outcome: &taskplanner.Outcome{Field: "shifts", Op: "exists"},
			News: &taskplanner.News{Outputs: []string{"shifts"}, Key: []string{"title", "when.day"}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{cfg: Config{Catalog: reg}}
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "read", Capability: "letters.dates", Produces: map[string]string{"week.items": "items", "week.timed": "timed", "week.count": "count"}},
		{Key: "shifts", Capability: "shifts.list", Produces: map[string]string{"week.shifts": "shifts"}},
	}}
	recorded := map[string]json.RawMessage{
		"week.items":  json.RawMessage(`[{"title":"Zoo","when":{"day":"2027-01-14"},"quote":"a"},{"title":"Zoo","when":{"day":"2027-01-15"}},"no object"]`),
		"week.timed":  json.RawMessage(`[{"title":"Zoo","when":{"day":"2027-01-14"},"quote":"another quote"}]`),
		"week.count":  json.RawMessage(`3`),
		"week.shifts": json.RawMessage(`[{"title":"Zoo","when":{"day":"2027-01-14"}}]`),
	}
	news := e.newsOf(plan, recorded)
	if len(news) != 3 || news["week.count"].keys != nil {
		t.Fatalf("news of %v", news)
	}
	items, timed, shifts := news["week.items"].keys, news["week.timed"].keys, news["week.shifts"].keys
	switch {
	case len(items) != 3 || items[2] != "":
		t.Errorf("an entry that is no object has no hash and is always told: %v", items)
	case items[0] != timed[0]:
		t.Error("one entry in two outputs of one capability has two hashes: a member that is not named changed it")
	case items[0] == items[1]:
		t.Error("another day is the same entry")
	case items[0] == shifts[0]:
		t.Error("an entry of another capability is the same entry")
	}
	if e.newsOf(nil, recorded) != nil {
		t.Error("news without a plan")
	}
}
