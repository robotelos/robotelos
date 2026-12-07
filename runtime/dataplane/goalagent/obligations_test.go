// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func changeable(fields ...string) []engine.ChangeableValue {
	var out []engine.ChangeableValue
	for _, f := range fields {
		out = append(out, engine.ChangeableValue{Field: f})
	}
	return out
}

// A real model writes the name of a value as it reads it ("taxi.time"), not always as the step is called ("book_taxi.time"). A name that
// points at exactly one offered value is that value; one that points at several, or at none, is not guessed: it is an answer or nothing.
func TestSplitChangesFindsTheValueANameMeans(t *testing.T) {
	both := changeable("book_table.time", "book_taxi.time")
	for _, tc := range []struct {
		name    string
		offered []engine.ChangeableValue
		given   map[string]string
		change  string // the change that results, "" for none
	}{
		{"the exact name", both, map[string]string{"book_taxi.time": "18:15"}, "book_taxi.time"},
		{"the name of the step is part of the step's key", both, map[string]string{"taxi.time": "18:15"}, "book_taxi.time"},
		{"the key of the step is part of the name", changeable("taxi.time"), map[string]string{"book_taxi.time": "18:15"}, "taxi.time"},
		// A bare field may be an answer of its own to what is asked, so it is never taken for a change.
		{"a bare field is not guessed", changeable("book_taxi.time", "book_table.size"), map[string]string{"time": "18:15"}, ""},
		{"a bare field of two steps is not guessed", both, map[string]string{"time": "18:15"}, ""},
		{"a step that is none of them is not guessed", both, map[string]string{"cab.time": "18:15"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answers, changes := splitChanges(tc.given, tc.offered)
			if tc.change == "" {
				if len(changes) != 0 {
					t.Fatalf("changes %v, want none", changes)
				}
				if len(answers) != len(tc.given) {
					t.Fatalf("answers %v, want what was given", answers)
				}
				return
			}
			if len(answers) != 0 || changes[tc.change] != "18:15" || len(changes) != 1 {
				t.Fatalf("answers %v, changes %v, want the change %s", answers, changes, tc.change)
			}
		})
	}
}

// A model that writes the values on an AMEND_WORK act has given values: while a question is open they are the person's answer.
func TestAnswerValuesAreReadFromAnAmendToo(t *testing.T) {
	in := interaction.Interpretation{Acts: []interaction.Act{
		{Key: "a", Kind: interaction.ActAmendWork, Values: []interaction.Value{{Field: "party_size", Value: "5"}}},
	}}
	if got := answerValues(in); got["party_size"].Value != "5" {
		t.Fatalf("values %v, want party_size 5", got)
	}
}

func asks(task string, fields ...string) engine.Obligation {
	o := engine.Obligation{ID: "wait_" + task, Task: task}
	for _, f := range fields {
		o.Asks = append(o.Asks, taskplanner.Ask{Capability: "x", Field: f})
	}
	return o
}

// A model that is told a value is "time" of the taxi may write "taxi.time" for it, where the step is called "book_taxi" and the question is
// for "time" alone. The name that points at one open value is that value; the exact name always wins, and a name that fits two is left alone.
func TestAnAnswerNameIsFoundAmongTheOpenValues(t *testing.T) {
	for _, tc := range []struct {
		name  string
		obl   []engine.Obligation
		given map[string]string
		want  map[string]string
	}{
		{
			"a step's short name",
			[]engine.Obligation{asks("book_table", "party_size"), asks("book_taxi", "time")},
			map[string]string{"party_size": "4", "taxi.time": "18:15"},
			map[string]string{"party_size": "4", "time": "18:15"},
		},
		{
			"the exact name wins",
			[]engine.Obligation{asks("book_taxi", "time")},
			map[string]string{"time": "18:15"},
			map[string]string{"time": "18:15"},
		},
		{
			"qualified because two steps ask the same field",
			[]engine.Obligation{asks("early", "party_size"), asks("late", "party_size")},
			map[string]string{"late.party_size": "2"},
			map[string]string{"late.party_size": "2"},
		},
		{
			"a name that fits two is left alone",
			[]engine.Obligation{asks("book_taxi_a", "time"), asks("book_taxi_b", "time")},
			map[string]string{"taxi.time": "18:15"},
			map[string]string{"taxi.time": "18:15"},
		},
		{
			"a name that fits none is left alone",
			[]engine.Obligation{asks("book_taxi", "time")},
			map[string]string{"cab.time": "18:15"},
			map[string]string{"cab.time": "18:15"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveAnswerNames(tc.given, tc.obl)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}
