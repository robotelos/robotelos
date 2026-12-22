// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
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
	}}
}

// Two appointments that overlap in the calendar, and a delivery window during one of them, are listed with both sides and the time they
// share. What touches without overlapping, what has no readable time, and outputs that are no span are not.
func TestOverlapsListEveryPairThatSharesTimeAndNothingElse(t *testing.T) {
	e := &Engine{cfg: Config{Catalog: spanCatalog(t)}}
	recorded := map[string]json.RawMessage{
		"day.events": json.RawMessage(`[
			{"title":"Team meeting","start":"2027-01-11T09:00:00+01:00","end":"2027-01-11T10:00:00+01:00"},
			{"title":"Dentist","start":"2027-01-11T09:30:00+01:00","end":"2027-01-11T10:30:00+01:00"},
			{"title":"Lunch","start":"2027-01-11T12:00:00+01:00","end":"2027-01-11T13:00:00+01:00"},
			{"title":"Call","start":"2027-01-11T13:00:00+01:00","end":"2027-01-11T13:30:00+01:00"},
			{"title":"No time","start":"soon","end":"later"},
			{"title":"Backwards","start":"2027-01-11T15:00:00+01:00","end":"2027-01-11T14:00:00+01:00"}]`),
		"parcel.window":  json.RawMessage(`{"from":"2027-01-11T12:30:00+01:00","to":"2027-01-11T14:00:00+01:00"}`),
		"parcel.carrier": json.RawMessage(`"Fast Parcels"`),
		"day.weather":    json.RawMessage(`{"start":"2027-01-11T00:00:00+01:00","end":"2027-01-12T00:00:00+01:00"}`),
	}
	got := e.overlaps(spanPlan(), recorded)
	want := []struct{ a, b, from, until string }{
		{"Team meeting", "Dentist", "2027-01-11T09:30:00+01:00", "2027-01-11T10:00:00+01:00"},
		{"Lunch", "", "2027-01-11T12:30:00+01:00", "2027-01-11T13:00:00+01:00"},
		{"", "Call", "2027-01-11T13:00:00+01:00", "2027-01-11T13:30:00+01:00"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d overlaps, want %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		a, b := got[i]["a"].(map[string]any), got[i]["b"].(map[string]any)
		la, _ := a["label"].(string)
		lb, _ := b["label"].(string)
		if la != w.a || lb != w.b || got[i]["from"] != w.from || got[i]["until"] != w.until {
			t.Errorf("overlap %d = %v, want %+v", i, got[i], w)
		}
	}
	if b := got[1]["b"].(map[string]any); b["fact"] != "parcel.window" {
		t.Errorf("the delivery side names its fact: %v", b)
	}
}

// Nothing overlaps: nothing is listed, and a goal without a plan or without spans lists nothing.
func TestOverlapsAreEmptyWithoutAClash(t *testing.T) {
	e := &Engine{cfg: Config{Catalog: spanCatalog(t)}}
	recorded := map[string]json.RawMessage{"day.events": json.RawMessage(`[
		{"title":"A","start":"2027-01-11T09:00:00Z","end":"2027-01-11T10:00:00Z"},
		{"title":"B","start":"2027-01-11T10:00:00Z","end":"2027-01-11T11:00:00Z"}]`)}
	if got := e.overlaps(spanPlan(), recorded); len(got) != 0 {
		t.Errorf("back to back is no overlap: %v", got)
	}
	if got := e.overlaps(nil, recorded); got != nil {
		t.Errorf("no plan, no overlaps: %v", got)
	}
}

// A day with more clashes than a report lists is told in part, the earliest first.
func TestOverlapsAreBounded(t *testing.T) {
	e := &Engine{cfg: Config{Catalog: spanCatalog(t)}}
	items := make([]map[string]string, 0, 10)
	for range 10 {
		items = append(items, map[string]string{"title": "x", "start": "2027-01-11T09:00:00Z", "end": "2027-01-11T10:00:00Z"})
	}
	raw, _ := json.Marshal(items)
	got := e.overlaps(spanPlan(), map[string]json.RawMessage{"day.events": raw})
	if len(got) != maxOverlaps {
		t.Errorf("got %d, want %d", len(got), maxOverlaps)
	}
}
