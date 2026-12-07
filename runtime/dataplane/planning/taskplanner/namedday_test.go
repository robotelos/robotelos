// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTheDayThePersonNamedForAField(t *testing.T) {
	one := 1
	w := When{Now: time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC), Zone: "Pacific/Auckland"} // already the 27th there
	w.Request = "Remind me tomorrow, am 1. Dezember."
	step := func(source string, day *DaySpec, input, quote string) AnswerStep {
		return AnswerStep{Input: json.RawMessage(input), Provenance: map[string]FieldSource{"at": {Source: source, Day: day, Quote: quote}}}
	}
	named := step(SourceUser, &DaySpec{InDays: &one}, `{}`, "tomorrow")
	cases := []struct {
		name string
		step AnswerStep
		want string
	}{
		{"named by the person", named, "2026-11-28"},
		// The planner keeps the date the person wrote against a weekday label that disagrees; the answer must take the same day.
		{"the written date wins over a wrong weekday", step(SourceUser, &DaySpec{Weekday: "monday"}, `{"at":"2026-12-01T09:00:00"}`, "am 1. Dezember"), "2026-12-01"},
		// A field asked as missing is labelled default: the words of the request are what counts, not the label.
		{"a default with words of the request", step(SourceDefault, &DaySpec{InDays: &one}, `{}`, "Tomorrow"), "2026-11-28"},
		{"a guess with words of the request", step(SourceInferred, &DaySpec{InDays: &one}, `{}`, "tomorrow"), "2026-11-28"},
		{"no quote", step(SourceUser, &DaySpec{InDays: &one}, `{}`, ""), ""},
		{"a quote the request does not have", step(SourceDefault, &DaySpec{InDays: &one}, `{}`, "next week"), ""},
		// A limit, not a wish: code reads no word, so it cannot tell that these words of the request name no day.
		{"words of the request that name no day are taken", step(SourceDefault, &DaySpec{InDays: &one}, `{}`, "remind me"), "2026-11-28"},
		{"an empty day names nothing", step(SourceUser, &DaySpec{}, `{}`, "tomorrow"), ""},
		{"no day", step(SourceUser, nil, `{}`, ""), ""},
		{"no label", AnswerStep{}, ""},
	}
	for _, tc := range cases {
		got, ok := NamedDay(w, tc.step, "at")
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: %q, %v; want %q", tc.name, got, ok, tc.want)
		}
	}
	if _, ok := NamedDay(When{Zone: "UTC", Request: w.Request}, named, "at"); ok {
		t.Error("without the planning's time no day is known")
	}
	if _, ok := NamedDay(When{Now: w.Now, Zone: "No/Where", Request: w.Request}, named, "at"); ok {
		t.Error("without a zone that can be loaded no day is known")
	}
}
