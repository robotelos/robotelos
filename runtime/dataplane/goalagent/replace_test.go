// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"maps"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

// A value whose name is a field a question keeps is a correction of it (issue 44, V1), as the interpreter's proposal reads it: the name is
// no open field and fits exactly one kept field. Anything else stays where it was, an answer or nothing.
func TestAValueForAKeptFieldIsACorrection(t *testing.T) {
	reserve := asks("reserve", "date")
	taxi := asks("taxi", "date")
	keepsTime := func(o engine.Obligation, value string) keptOf {
		return keptOf{o, []engine.KeptField{{Field: "time", Value: value}}}
	}
	v := func(s string) interaction.Value { return interaction.Value{Value: s} }
	for _, tc := range []struct {
		name        string
		obligations []engine.Obligation
		held        []keptOf
		values      map[string]interaction.Value
		answers     []string
		replace     map[string][]string // by obligation, the fields corrected
	}{
		{
			"a kept field beside the open one",
			[]engine.Obligation{reserve},
			[]keptOf{keepsTime(reserve, "20:00")},
			map[string]interaction.Value{"time": v("21:00"), "date": v("2026-11-27")},
			[]string{"date"},
			map[string][]string{"wait_reserve": {"time"}},
		},
		{
			"a kept field alone",
			[]engine.Obligation{reserve},
			[]keptOf{keepsTime(reserve, "20:00")},
			map[string]interaction.Value{"reserve.time": v("21:00")},
			[]string{},
			map[string][]string{"wait_reserve": {"time"}},
		},
		{
			"an open field wins over a kept one",
			[]engine.Obligation{asks("taxi", "time"), reserve},
			[]keptOf{keepsTime(reserve, "20:00")},
			map[string]interaction.Value{"time": v("21:00")},
			[]string{"time"},
			map[string][]string{},
		},
		{
			"a name that fits two kept fields is no correction",
			[]engine.Obligation{reserve, taxi},
			[]keptOf{keepsTime(reserve, "20:00"), keepsTime(taxi, "19:30")},
			map[string]interaction.Value{"time": v("21:00")},
			[]string{"time"},
			map[string][]string{},
		},
		{
			"the step tells two kept fields apart",
			[]engine.Obligation{reserve, taxi},
			[]keptOf{keepsTime(reserve, "20:00"), keepsTime(taxi, "19:30")},
			map[string]interaction.Value{"taxi.time": v("21:00")},
			[]string{},
			map[string][]string{"wait_taxi": {"time"}},
		},
		{
			"a name nothing keeps",
			[]engine.Obligation{reserve},
			[]keptOf{keepsTime(reserve, "20:00")},
			map[string]interaction.Value{"party_size": v("4")},
			[]string{"party_size"},
			map[string][]string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answers, replace := splitCorrections(tc.values, tc.obligations, tc.held)
			if got := slices.Sorted(maps.Keys(answers)); !slices.Equal(got, tc.answers) && (len(got) != 0 || len(tc.answers) != 0) {
				t.Errorf("answers %v, want %v", got, tc.answers)
			}
			got := map[string][]string{}
			for id, fields := range replace {
				got[id] = slices.Sorted(maps.Keys(fields))
			}
			if !maps.EqualFunc(got, tc.replace, slices.Equal) {
				t.Errorf("corrections %v, want %v", got, tc.replace)
			}
			// Every correction of the cases is 21:00, under whatever name it was given.
			for id, fields := range replace {
				for f, val := range fields {
					if val.Value != "21:00" {
						t.Errorf("%s.%s = %+v", id, f, val)
					}
				}
			}
		})
	}
}

// The refusal of a correction is told beside what is asked: which value, what it means, and what the field accepts.
func TestARefusedCorrectionIsToldWithItsConstraint(t *testing.T) {
	o := asks("reserve", "date")
	got := refusedEntries([]refusedOf{{o, "time", "the time", []engine.FieldFault{{Path: "/time", Code: "pattern", Constraint: "HH:MM"}}, false}})
	want := []map[string]any{{"field": "time", "description": "the time", "constraint": "HH:MM"}}
	if len(got) != 1 || !maps.Equal(got[0], want[0]) {
		t.Errorf("refused %v, want %v", got, want)
	}
	f := needsInput("n1", []map[string]any{{"field": "date"}}, nil)
	withRefused(&f, got)
	if _, ok := f.Data["refused"]; !ok {
		t.Errorf("the fact %+v has no refused member", f)
	}
	g := needsInput("n1", []map[string]any{{"field": "date"}}, nil)
	withRefused(&g, nil)
	if _, ok := g.Data["refused"]; ok {
		t.Errorf("a fact without a refusal has a refused member: %+v", g)
	}
}
