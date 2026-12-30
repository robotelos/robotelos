// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import (
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A case may say which day and time a turn gives: both are graded, and a day nobody said is a wrong value.
func TestTheDayAndTimeOfAnAnswerAreGraded(t *testing.T) {
	one, two := 1, 2
	day := func(n *int) *taskplanner.DaySpec { return &taskplanner.DaySpec{InDays: n} }
	got := func(v interaction.Value) interaction.Interpretation {
		v.Field = "at"
		return interaction.Interpretation{Acts: []interaction.Act{{Kind: interaction.ActAnswerInput, Values: []interaction.Value{v}}}}
	}
	want := map[string]WantWhen{"at": {Day: day(&one), Time: "09:00"}}
	cases := []struct {
		name string
		in   interaction.Interpretation
		ok   bool
	}{
		{"the same", got(interaction.Value{Day: day(&one), Time: "09:00", Value: "ignored"}), true},
		{"another day", got(interaction.Value{Day: day(&two), Time: "09:00"}), false},
		{"another time", got(interaction.Value{Day: day(&one), Time: "21:00"}), false},
		{"no day", got(interaction.Value{Time: "09:00"}), false},
		{"a weekday as well", got(interaction.Value{Day: &taskplanner.DaySpec{InDays: &one, Weekday: "friday"}, Time: "09:00"}), false},
		{"no value for the field", interaction.Interpretation{}, false},
	}
	for _, tc := range cases {
		if got := whenGiven(tc.in, want); got != tc.ok {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	timeOnly := map[string]WantWhen{"at": {Time: "09:00"}}
	if !whenGiven(got(interaction.Value{Time: "09:00"}), timeOnly) || whenGiven(got(interaction.Value{Day: day(&one), Time: "09:00"}), timeOnly) {
		t.Error("a day nobody said is a wrong value")
	}
}

func TestTheDatasetHasDateCasesInBothSets(t *testing.T) {
	raw, err := os.ReadFile("testdata/interpreter.json")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := DecodeCases(raw)
	if err != nil {
		t.Fatal(err)
	}
	n := map[string]int{}
	for _, c := range cases {
		if len(c.WantWhen) > 0 {
			n[c.Set]++
			if c.Want != Answer || len(c.OpenFields) == 0 || c.OpenFields[0].Format == "" {
				t.Errorf("%s: a case with a day or time answers a date field", c.ID)
			}
		}
	}
	if n[SetDev] < 6 || n[SetHeld] < 6 {
		t.Errorf("date cases per set: %v", n)
	}
}
