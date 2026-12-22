// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func spanCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	obj := func(id string, outs []string, spans map[string]taskplanner.Span) taskplanner.CapabilityDef {
		return taskplanner.CapabilityDef{
			ID: id, Version: "1", Description: "Reads " + id + ".", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			Outputs:     outs, Outcome: &taskplanner.Outcome{Field: outs[0], Op: "exists"}, Spans: spans,
		}
	}
	reg, err := taskplanner.NewRegistry(
		obj("calendar.events.list", []string{"events"}, map[string]taskplanner.Span{"events": {Start: "start", End: "end", Label: "title"}}),
		obj("parcel.status.get", []string{"window", "carrier"}, map[string]taskplanner.Span{"window": {Start: "from", End: "to"}}),
		obj("weather.get", []string{"forecast"}, nil),
		// Another domain: what takes up a machine, by the machine.
		obj("maintenance.windows.list", []string{"windows"}, map[string]taskplanner.Span{"windows": {Start: "when.from", End: "when.to", Label: "job", Holder: "machine"}}),
		obj("production.orders.list", []string{"orders"}, map[string]taskplanner.Span{"orders": {Start: "begin", End: "finish", Label: "order", Holder: "machine"}}),
		obj("tasks.deadlines.list", []string{"deadlines"}, map[string]taskplanner.Span{"deadlines": {Start: "due", Label: "task"}}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func spanPlan() *taskplanner.Plan {
	return &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "cal", Capability: "calendar.events.list", Produces: map[string]string{"day.events": "events"}},
		{Key: "parcel", Capability: "parcel.status.get", Produces: map[string]string{"parcel.window": "window", "parcel.carrier": "carrier"}},
		{Key: "weather", Capability: "weather.get", Produces: map[string]string{"day.weather": "forecast"}},
		{Key: "maint", Capability: "maintenance.windows.list", Produces: map[string]string{"plant.maintenance": "windows"}},
		{Key: "orders", Capability: "production.orders.list", Produces: map[string]string{"plant.orders": "orders"}},
		{Key: "tasks", Capability: "tasks.deadlines.list", Produces: map[string]string{"work.deadlines": "deadlines"}},
	}}
}

func engineFor(t *testing.T) *Engine {
	t.Helper()
	return &Engine{cfg: Config{Catalog: spanCatalog(t), Zone: "Europe/Berlin"}}
}

type spanPair struct{ a, b, from, until string }

func pairsOf(t *testing.T, r overlapReport) []spanPair {
	t.Helper()
	out := make([]spanPair, 0, len(r.list))
	for _, o := range r.list {
		a, b := o["a"].(map[string]any), o["b"].(map[string]any)
		la, _ := a["label"].(string)
		lb, _ := b["label"].(string)
		out = append(out, spanPair{la, lb, fmt.Sprint(o["from"]), fmt.Sprint(o["until"])})
	}
	return out
}

func samePairs(t *testing.T, got, want []spanPair) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d overlaps %v, want %d %v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("overlap %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// Two appointments that overlap, one inside another, and a delivery window during them are listed with both sides and the time they
// share, in the person's zone whatever zone a source wrote. What touches without overlapping and outputs that are no span are not.
func TestOverlapsListEveryPairThatSharesTimeAndNothingElse(t *testing.T) {
	recorded := map[string]json.RawMessage{
		"day.events": json.RawMessage(`[
			{"title":"Team meeting","start":"2027-01-11T08:00:00Z","end":"2027-01-11T09:00:00Z"},
			{"title":"Dentist","start":"2027-01-11T08:30:00Z","end":"2027-01-11T09:30:00Z"},
			{"title":"Lunch","start":"2027-01-11T12:00:00+01:00","end":"2027-01-11T13:00:00+01:00"},
			{"title":"Call","start":"2027-01-11T13:00:00+01:00","end":"2027-01-11T13:30:00+01:00"},
			{"title":"Stand-up","start":"2027-01-11T09:40:00+01:00","end":"2027-01-11T09:50:00+01:00"}]`),
		"parcel.window":  json.RawMessage(`{"from":"2027-01-11T12:30:00+01:00","to":"2027-01-11T14:00:00+01:00"}`),
		"parcel.carrier": json.RawMessage(`"Fast Parcels"`),
		"day.weather":    json.RawMessage(`{"start":"2027-01-11T00:00:00+01:00","end":"2027-01-12T00:00:00+01:00"}`),
	}
	r := engineFor(t).overlaps(spanPlan(), recorded)
	samePairs(t, pairsOf(t, r), []spanPair{
		{"Team meeting", "Dentist", "2027-01-11T09:30:00+01:00", "2027-01-11T10:00:00+01:00"},
		{"Team meeting", "Stand-up", "2027-01-11T09:40:00+01:00", "2027-01-11T09:50:00+01:00"},
		{"Dentist", "Stand-up", "2027-01-11T09:40:00+01:00", "2027-01-11T09:50:00+01:00"},
		{"Lunch", "", "2027-01-11T12:30:00+01:00", "2027-01-11T13:00:00+01:00"},
		{"", "Call", "2027-01-11T13:00:00+01:00", "2027-01-11T13:30:00+01:00"},
	})
	if a := r.list[0]["a"].(map[string]any); a["start"] != "2027-01-11T09:00:00+01:00" {
		t.Errorf("a side's time is in the person's zone: %v", a)
	}
	if b := r.list[3]["b"].(map[string]any); b["fact"] != "parcel.window" {
		t.Errorf("the window names its fact: %v", b)
	}
	if r.more != 0 || r.unreadable != 0 {
		t.Errorf("more %d, unreadable %d, want none", r.more, r.unreadable)
	}
}

// Spans with a holder overlap only spans with the same holder: maintenance of a machine clashes with an order on that machine, not with
// an order on another machine, and not with the person's own appointments.
func TestOverlapsAreBetweenSpansOfTheSameHolder(t *testing.T) {
	recorded := map[string]json.RawMessage{
		"plant.maintenance": json.RawMessage(`[{"machine":"press-2","job":"Oil change","when":{"from":"2027-01-11T06:00:00+01:00","to":"2027-01-11T08:00:00+01:00"}}]`),
		"plant.orders": json.RawMessage(`[
			{"machine":"press-2","order":"Order 17","begin":"2027-01-11T07:00:00+01:00","finish":"2027-01-11T11:00:00+01:00"},
			{"machine":"press-3","order":"Order 18","begin":"2027-01-11T06:00:00+01:00","finish":"2027-01-11T09:00:00+01:00"}]`),
		"day.events": json.RawMessage(`[{"title":"Shift meeting","start":"2027-01-11T06:30:00+01:00","end":"2027-01-11T07:30:00+01:00"}]`),
	}
	r := engineFor(t).overlaps(spanPlan(), recorded)
	samePairs(t, pairsOf(t, r), []spanPair{{"Oil change", "Order 17", "2027-01-11T07:00:00+01:00", "2027-01-11T08:00:00+01:00"}})
	if r.list[0]["holder"] != "press-2" {
		t.Errorf("the overlap names its holder: %v", r.list[0])
	}
}

// A deadline is a point in time: it clashes with what takes up the person at that moment, including what begins at it, and not with
// what ends at it, and two deadlines at one moment clash. A date is the whole day in the person's zone.
func TestOverlapsOfPointsInTimeAndWholeDays(t *testing.T) {
	recorded := map[string]json.RawMessage{
		"work.deadlines": json.RawMessage(`[{"task":"Report","due":"2027-01-11T10:00:00+01:00"},{"task":"Invoice","due":"2027-01-12T12:00:00+01:00"},{"task":"Tax","due":"2027-01-12T11:00:00Z"}]`),
		"day.events": json.RawMessage(`[
			{"title":"Workshop","start":"2027-01-11T10:00:00+01:00","end":"2027-01-11T12:00:00+01:00"},
			{"title":"Breakfast","start":"2027-01-11T09:00:00+01:00","end":"2027-01-11T10:00:00+01:00"},
			{"title":"Holiday","start":"2027-01-12","end":"2027-01-12"}]`),
	}
	samePairs(t, pairsOf(t, engineFor(t).overlaps(spanPlan(), recorded)), []spanPair{
		{"Workshop", "Report", "2027-01-11T10:00:00+01:00", "2027-01-11T10:00:00+01:00"},
		{"Holiday", "Invoice", "2027-01-12T12:00:00+01:00", "2027-01-12T12:00:00+01:00"},
		{"Holiday", "Tax", "2027-01-12T12:00:00+01:00", "2027-01-12T12:00:00+01:00"},
		{"Invoice", "Tax", "2027-01-12T12:00:00+01:00", "2027-01-12T12:00:00+01:00"},
	})
}

// One thing that two steps or two sources report is no clash with itself, and items that cannot be read are counted, not compared.
func TestOverlapsSkipTheSameThingAndCountWhatCannotBeRead(t *testing.T) {
	plan := spanPlan()
	plan.Steps = append(plan.Steps, taskplanner.Step{Key: "again", Capability: "calendar.events.list", Produces: map[string]string{"day.events": "events"}})
	recorded := map[string]json.RawMessage{
		"day.events": json.RawMessage(`[
			{"title":"Review","start":"2027-01-11T09:00:00+01:00","end":"2027-01-11T10:00:00+01:00"},
			{"title":"Review","start":"2027-01-11T09:00:00+01:00","end":"2027-01-11T10:00:00+01:00"},
			{"title":"No time","start":"soon","end":"later"},
			{"title":"Backwards","start":"2027-01-11T15:00:00+01:00","end":"2027-01-11T14:00:00+01:00"},
			"not an object",
			null]`),
		"plant.orders":  json.RawMessage(`[{"order":"No machine","begin":"2027-01-11T09:00:00+01:00","finish":"2027-01-11T10:00:00+01:00"}]`),
		"parcel.window": json.RawMessage(`null`),
	}
	r := engineFor(t).overlaps(plan, recorded)
	if len(r.list) != 0 {
		t.Errorf("got %v, want no overlap", r.list)
	}
	if r.unreadable != 6 {
		t.Errorf("%d unreadable, want 6: two times, a backwards span, two items that are no object, a missing holder, and a null output", r.unreadable)
	}
}

// Without a clash, or without a plan, nothing is listed.
func TestOverlapsAreEmptyWithoutAClash(t *testing.T) {
	recorded := map[string]json.RawMessage{"day.events": json.RawMessage(`[
		{"title":"A","start":"2027-01-11T09:00:00Z","end":"2027-01-11T10:00:00Z"},
		{"title":"B","start":"2027-01-11T10:00:00Z","end":"2027-01-11T11:00:00Z"}]`)}
	if r := engineFor(t).overlaps(spanPlan(), recorded); len(r.list) != 0 {
		t.Errorf("back to back is no overlap: %v", r.list)
	}
	if r := engineFor(t).overlaps(nil, recorded); len(r.list) != 0 || r.unreadable != 0 {
		t.Errorf("no plan, no overlaps: %+v", r)
	}
}

// A day with more clashes than a report lists is told in part, the earliest first, and the rest are counted.
func TestOverlapsAreBoundedAndTheRestCounted(t *testing.T) {
	items := make([]map[string]string, 0, 10)
	for i := range 10 {
		items = append(items, map[string]string{"title": fmt.Sprint("x", i), "start": "2027-01-11T09:00:00Z", "end": "2027-01-11T10:00:00Z"})
	}
	raw, _ := json.Marshal(items)
	r := engineFor(t).overlaps(spanPlan(), map[string]json.RawMessage{"day.events": raw})
	if len(r.list) != maxOverlaps || r.more != 45-maxOverlaps {
		t.Errorf("listed %d and counted %d more, want %d and %d", len(r.list), r.more, maxOverlaps, 45-maxOverlaps)
	}
}
