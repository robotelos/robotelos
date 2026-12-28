// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// Issue 41: the facts about an open question list, beside what is asked, the values it keeps; a question that keeps nothing has no
// kept member. The DB-backed paths (a partial answer, a turn that answers nothing, a question that moved on) are in
// runtime/internal/suites/scenarios/kept_facts_test.go.

func TestKeptEntriesNameTheFieldValueAndMeaning(t *testing.T) {
	got := keptEntries([]keptOf{{asks("reserve", "date"), []engine.KeptField{{Field: "time", Description: "the time", Value: "20:00"}}}})
	want := []map[string]any{{"field": "time", "description": "the time", "value": "20:00"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}

// Two questions that keep a field of one name are told apart as asked fields are: by the step.
func TestKeptEntriesOfTwoQuestionsAreToldApart(t *testing.T) {
	got := keptEntries([]keptOf{
		{asks("reserve", "date"), []engine.KeptField{{Field: "time", Value: "20:00"}}},
		{asks("taxi", "date"), []engine.KeptField{{Field: "time", Value: "19:30"}}},
	})
	if len(got) != 2 || got[0]["field"] != "reserve.time" || got[1]["field"] != "taxi.time" {
		t.Errorf("kept %v", got)
	}
}

func TestANeedsInputFactHasKeptOnlyWhenSomethingIsKept(t *testing.T) {
	ask := []map[string]any{{"field": "date"}}
	if f := needsInput("n1", ask, nil); f.Kind != narrator.KindPlanNeedsInput || f.ID != "n1" || !reflect.DeepEqual(f.Data, map[string]any{"ask": ask}) {
		t.Errorf("fact without kept values %+v", f)
	}
	kept := []map[string]any{{"field": "time", "value": "20:00"}}
	if f := needsInput("n1", ask, kept); !reflect.DeepEqual(f.Data, map[string]any{"ask": ask, "kept": kept}) {
		t.Errorf("fact with a kept value %+v", f)
	}
}

func TestStillAskingWithNothingKeptHasNoKeptMember(t *testing.T) {
	facts := stillAsking([]engine.Obligation{asks("reserve", "date", "time")})
	if len(facts) != 1 {
		t.Fatalf("facts %+v", facts)
	}
	if _, ok := facts[0].Data["kept"]; ok {
		t.Errorf("a question that keeps nothing has a kept member: %+v", facts[0].Data)
	}
}
