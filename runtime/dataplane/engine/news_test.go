// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func newsCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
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
	return reg
}

func newsPlan() *taskplanner.Plan {
	return &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "read", Capability: "letters.dates", Produces: map[string]string{"week.items": "items", "week.timed": "timed", "week.count": "count"}},
		{Key: "shifts", Capability: "shifts.list", Produces: map[string]string{"week.shifts": "shifts"}},
	}}
}

// An entry is the same entry when the members that make it the same are equal, in whichever output it is; another value of one of them
// makes another entry, and members that are not named change nothing.
func TestAnEntryOfTheNewsIsTheSameByItsDeclaredMembers(t *testing.T) {
	e := &Engine{cfg: Config{Catalog: newsCatalog(t)}}
	plan := newsPlan()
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

// What was told before is left out of the facts and of the overlaps and counted once; what is new, a fact that loses nothing and an entry
// that is no object stay as they were recorded.
func TestARoundLeavesOutWhatItsGoalToldBefore(t *testing.T) {
	e := &Engine{cfg: Config{Catalog: newsCatalog(t)}}
	plan := newsPlan()
	recorded := map[string]json.RawMessage{
		"week.items":  json.RawMessage(`[{"title":"Zoo","when":{"day":"2027-01-14"}},{"title":"Fest","when":{"day":"2027-01-15"}},"no object"]`),
		"week.timed":  json.RawMessage(`[{"title":"Zoo","when":{"day":"2027-01-14"}}]`),
		"week.count":  json.RawMessage(`3`),
		"week.shifts": json.RawMessage(` [ {"title":"Early","when":{"day":"2027-01-14"}} ] `),
	}
	news := e.newsOf(plan, recorded)
	zoo := news["week.items"].keys[0]
	clash := map[string]any{"a": map[string]any{"fact": "week.timed", "label": "Zoo", "start": "s", "end": "e"}, "b": map[string]any{"fact": "cal", "label": "Dentist", "start": "s", "end": "e"}, "from": "s", "until": "e"}
	other := map[string]any{"a": map[string]any{"fact": "week.timed", "label": "Zoo", "start": "s", "end": "e"}, "b": map[string]any{"fact": "cal", "label": "Gym", "start": "s", "end": "e"}, "from": "s", "until": "e"}
	found := overlapReport{list: []map[string]any{clash, other}, more: 2}
	keys := toldKeys(news, found)
	if len(keys) != 6 { // three entries with a hash in two facts, one in another, and two overlaps
		t.Fatalf("keys %d", len(keys))
	}
	told := map[string]bool{zoo: true, entryKey("overlap", clash, overlapMembers): true}
	out, left, before, err := dropTold(recorded, news, found, told)
	if err != nil {
		t.Fatal(err)
	}
	if string(out["week.items"]) != `[{"title":"Fest","when":{"day":"2027-01-15"}},"no object"]` || string(out["week.timed"]) != `[]` {
		t.Errorf("items %s, timed %s", out["week.items"], out["week.timed"])
	}
	if string(out["week.shifts"]) != string(recorded["week.shifts"]) || string(out["week.count"]) != "3" {
		t.Errorf("a fact that lost nothing was rewritten: %s %s", out["week.shifts"], out["week.count"])
	}
	if before != 1 {
		t.Errorf("told before %d, want the zoo once though it is in two facts", before)
	}
	if len(left.list) != 1 || left.list[0]["b"].(map[string]any)["label"] != "Gym" || left.more != 2 {
		t.Errorf("overlaps %+v: the clash told before is left out, a new one with the same item is told", left)
	}
	if string(recorded["week.items"]) == string(out["week.items"]) {
		t.Error("the recorded facts were changed in place")
	}
	same, _, n, _ := dropTold(recorded, news, found, map[string]bool{})
	if n != 0 || string(same["week.items"]) != string(recorded["week.items"]) {
		t.Errorf("nothing told before: %d, %s", n, same["week.items"])
	}
	if !e.hasNews(plan) || e.hasNews(nil) || e.hasNews(&taskplanner.Plan{}) {
		t.Error("hasNews")
	}
	big1 := e.newsOf(plan, map[string]json.RawMessage{"week.items": json.RawMessage(`[{"title":9007199254740993,"when":{"day":"d"}}]`)})
	big2 := e.newsOf(plan, map[string]json.RawMessage{"week.items": json.RawMessage(`[{"title":9007199254740992,"when":{"day":"d"}}]`)})
	if big1["week.items"].keys[0] == big2["week.items"].keys[0] {
		t.Error("two large numbers are the same entry")
	}
}
