// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestWhatThePersonGaveIsPutInTheFormTheEngineTakes(t *testing.T) {
	one := 1
	tomorrow := &taskplanner.DaySpec{InDays: &one}
	cases := []struct {
		name   string
		v      interaction.Value
		format string
		want   string // empty: nothing was given
	}{
		{"a day and a time", interaction.Value{Day: tomorrow, Time: "09:00"}, "local-date-time", `{"day":{"in_days":1},"time":"09:00"}`},
		{"a day only", interaction.Value{Day: tomorrow}, "date", `{"day":{"in_days":1}}`},
		{"a time only", interaction.Value{Time: "09:00"}, "local-date-time", `{"time":"09:00"}`},
		{"day and time win over a string for a date", interaction.Value{Value: "tomorrow", Day: tomorrow}, "date", `{"day":{"in_days":1}}`},
		{"a string for a date", interaction.Value{Value: "2026-12-01"}, "date", `"2026-12-01"`},
		{"a string for another field wins over a day", interaction.Value{Value: "Anna", Day: tomorrow, Time: "09:00"}, "", `"Anna"`},
		{"a time written as time for a field that is no date", interaction.Value{Time: "19:00"}, "", `"19:00"`},
		{"a day alone for a field that is no date", interaction.Value{Day: tomorrow}, "", ""},
		{"nothing", interaction.Value{}, "date", ""},
	}
	for _, tc := range cases {
		got, ok := given(tc.v, tc.format)
		if string(got) != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: %s, %v; want %s", tc.name, got, ok, tc.want)
		}
	}
}

func TestTheInterpreterIsToldTheFormatOfADateField(t *testing.T) {
	prop := func(format string) map[string]any { return map[string]any{"type": "string", "format": format} }
	got := openFields([]engine.Obligation{{
		Task: "s",
		Asks: []taskplanner.Ask{{Field: "at"}, {Field: "on"}, {Field: "time"}, {Field: "text"}},
		Schema: map[string]any{"properties": map[string]any{
			"at": prop("local-date-time"), "on": prop("date"), "time": prop("local-time"), "text": map[string]any{"type": "string"},
		}},
	}})
	want := []string{"local-date-time", "date", "", ""}
	for i, f := range got {
		if f.Format != want[i] {
			t.Errorf("%s: format %q, want %q", f.Field, f.Format, want[i])
		}
	}
	if len(openFields([]engine.Obligation{{Asks: []taskplanner.Ask{{Field: "at"}}}})) != 1 {
		t.Error("a question without a schema is still listed")
	}
}

// A change is a string: a time written as a time is that string, and a day is not taken for a change.
func TestTheTextOfAChange(t *testing.T) {
	got := changeTexts(map[string]interaction.Value{"a.x": {Value: "4", Time: "09:00"}, "a.time": {Time: "18:15"}, "a.on": {Day: &taskplanner.DaySpec{Weekday: "friday"}}})
	if got["a.x"] != "4" || got["a.time"] != "18:15" || got["a.on"] != "" || len(got) != 3 {
		t.Errorf("changes = %v", got)
	}
}
