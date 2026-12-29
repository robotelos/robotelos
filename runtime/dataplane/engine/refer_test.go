// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A relation needs a number of the list and either a model that is trusted or a person who was asked. Everything else that is not a plain
// "none" is asked, once.
func TestWhatTheAnswerForAThingMeans(t *testing.T) {
	for _, c := range []struct {
		name, thing string
		trust       bool
		offered     []int
		want        reference
	}{
		{"none", "none", false, nil, reference{}},
		{"a pick", "2", false, nil, reference{ask: []int{2}}},
		{"a trusted pick", "2", true, nil, reference{thing: "thing_b", basis: "chosen"}},
		{"unclear", "unclear", true, nil, reference{ask: []int{1, 2}}},
		{"not on the list", "3", true, nil, reference{ask: []int{1, 2}}},
		{"answered with a pick", "1", false, []int{2}, reference{thing: "thing_a", basis: "confirmed"}},
		{"answered with none", "none", true, []int{2}, reference{}},
		{"answered and still unclear", "unclear", true, []int{1, 2}, reference{}},
		{"answered with one not on the list", "3", true, []int{1, 2}, reference{}},
	} {
		call := referCall{Trust: c.trust, ThingIDs: []string{"thing_a", "thing_b"}, Input: taskplanner.ReferInput{Offered: c.offered}}
		if got := call.read(json.RawMessage(`{"english":"","thing":"` + c.thing + `"}`)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// The person was asked about another step of the request, so only a trusted pick counts.
	for thing, want := range map[string]map[bool]reference{
		"1": {false: {}, true: {thing: "thing_a", basis: "chosen"}}, "unclear": {false: {}, true: {}},
	} {
		for trust, want := range want {
			call := referCall{Trust: trust, Settled: true, ThingIDs: []string{"thing_a"}}
			if got := call.read(json.RawMessage(`{"english":"","thing":"` + thing + `"}`)); !reflect.DeepEqual(got, want) {
				t.Errorf("settled, %s, trust %v: %+v, want %+v", thing, trust, got, want)
			}
		}
	}
}

// A step that was changed after the question may be for something else now.
func TestARelationHoldsForTheStepThatWasAskedAbout(t *testing.T) {
	call := referCall{Input: taskplanner.ReferInput{Input: json.RawMessage(`{"date":"2030-06-15","people":2}`)}, Later: []string{"time"}}
	for sent, want := range map[string]bool{
		`{"people":2,"date":"2030-06-15"}`:                                 true,
		`{"date":"2030-06-15","people":2,"time":"18:00"}`:                  true, // was missing when the question was asked
		`{"date":"2030-06-16","people":2}`:                                 false,
		`{"date":"2030-06-15"}`:                                            false,
		`{"date":"2030-06-15","people":2,"destination":"the airport"}`:     false,
		`{"date":"2030-06-15","people":2,"time":"18:00","destination":""}`: false,
		`"2030-06-15"`: false,
	} {
		if got := call.sentAsAsked(json.RawMessage(sent), nil); got != want {
			t.Errorf("%s: %v, want %v", sent, got, want)
		}
	}
}

func TestAThingIsListedWithTheTimesThatPeopleSay(t *testing.T) {
	at := func(s string) time.Time {
		if s == "" {
			return time.Time{}
		}
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ name, starts, ends, wantStarts, wantEnds string }{
		{"no time", "", "", "", ""},
		{"a start", "2030-06-15T17:00:00Z", "", "2030-06-15T19:00", ""},
		{"a start at midnight", "2030-06-14T22:00:00Z", "", "2030-06-15T00:00", ""},
		{"from and to", "2030-06-15T04:00:00Z", "2030-06-15T06:00:00Z", "2030-06-15T06:00", "2030-06-15T08:00"},
		{"one whole day", "2030-06-14T22:00:00Z", "2030-06-15T22:00:00Z", "2030-06-15", ""},
		{"whole days", "2030-06-14T22:00:00Z", "2030-06-17T22:00:00Z", "2030-06-15", "2030-06-17"},
	} {
		got := listed(KeptThing{ID: "thing_a", ExternalID: "R-1", Type: "stay", Starts: at(c.starts), Ends: at(c.ends)}, "Europe/Berlin")
		if got.Starts != c.wantStarts || got.Ends != c.wantEnds || got.Type != "stay" {
			t.Errorf("%s: %+v, want %q to %q", c.name, got, c.wantStarts, c.wantEnds)
		}
	}
}

// Whoever reads the answer has to know what was on offer.
func TestTheQuestionForAThingIsDescribedWithItsOptions(t *testing.T) {
	call := referCall{Relation: "for", ThingIDs: []string{"thing_a", "thing_b"}, Input: taskplanner.ReferInput{
		Capability: "taxi.book", More: true, Things: []taskplanner.ListedThing{{Type: "reservation", Starts: "2030-06-15T19:00"}, {Type: "reservation", Starts: "2030-06-16T12:30"}},
	}}
	payload, err := json.Marshal(askingWhich(map[string]any{"ask": []map[string]any{{"field": "time", "description": "When."}}}, []map[string]any{call.askEntry([]int{2})}))
	if err != nil {
		t.Fatal(err)
	}
	lines := Wait{Payload: payload}.Descriptions()
	if len(lines) != 2 || lines[0] != "When." || !strings.Contains(lines[1], "2030-06-16T12:30") || strings.Contains(lines[1], "2030-06-15") || strings.Contains(string(payload), "thing_") {
		t.Errorf("%q of %s", lines, payload)
	}
	if one, all := call.askEntry([]int{1}), call.askEntry([]int{1, 2}); one["more"] != nil || all["more"] == nil {
		t.Errorf("more: %v for one, %v for all", one["more"], all["more"])
	}
}
