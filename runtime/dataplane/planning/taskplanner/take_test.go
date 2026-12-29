// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// visitFor is a visit that can be for a slot: its schema has an input of each format that the start of a thing can fill.
func visitFor(takes ...Take) CapabilityDef {
	text := func(format string) map[string]any { return map[string]any{"type": "string", "format": format} }
	return CapabilityDef{
		ID: "visit.request", Version: "1", Description: "Requests a visit.", Kind: KindAction, Approval: AskAlways, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"day", "clock"}, "properties": map[string]any{
			"day": text("date"), "clock": text("local-time"), "at": text("local-date-time"),
			"where": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 10.0}, "ref": map[string]any{"type": "string"},
		}},
		InternalInputs: []string{"ref"},
		Outputs:        []string{"status", "id"}, Outcome: &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"ok"`)},
		Makes: &Thing{Type: "visit", ID: "id"}, Refers: &Reference{Relation: RelationFor, Types: []string{"slot"}, Takes: takes},
	}
}

func TestWhatIsTakenIsCheckedWhenTheCatalogIsMade(t *testing.T) {
	day := Take{Type: "slot", Input: "day", Starts: true}
	if _, err := NewRegistry(visitFor(day, Take{Type: "slot", Input: "where", Value: "machine"})); err != nil {
		t.Error(err)
	}
	for name, takes := range map[string][]Take{
		"a type that is not accepted":   {{Type: "ride", Input: "day", Starts: true}},
		"no input":                      {{Type: "slot", Input: "colour", Value: "colour"}},
		"an input nobody sees":          {{Type: "slot", Input: "ref", Value: "id"}},
		"no value":                      {{Type: "slot", Input: "where"}},
		"two values":                    {{Type: "slot", Input: "day", Value: "day", Starts: true}},
		"a start for what is no time":   {{Type: "slot", Input: "where", Starts: true}},
		"an input twice from one thing": {day, day},
	} {
		if _, err := NewRegistry(visitFor(takes...)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestTheValueAThingGives(t *testing.T) {
	schema := visitFor().InputSchema
	slot := ListedThing{Type: "slot", Starts: "2030-06-15T19:00", Values: map[string]json.RawMessage{"machine": json.RawMessage(`"press-2"`), "none": json.RawMessage(`null`), "long": json.RawMessage(`"a machine hall"`), "n": json.RawMessage(`4`)}}
	whole := ListedThing{Type: "slot", Starts: "2030-06-15"}
	for _, c := range []struct {
		name  string
		take  Take
		thing ListedThing
		want  string
	}{
		{"day", Take{Type: "slot", Input: "day", Starts: true}, slot, `"2030-06-15"`},
		{"clock", Take{Type: "slot", Input: "clock", Starts: true}, slot, `"19:00"`},
		{"day and clock", Take{Type: "slot", Input: "at", Starts: true}, slot, `"2030-06-15T19:00:00"`},
		{"day of a whole day", Take{Type: "slot", Input: "day", Starts: true}, whole, `"2030-06-15"`},
		{"clock of a whole day", Take{Type: "slot", Input: "clock", Starts: true}, whole, ""},
		{"day and clock of a whole day", Take{Type: "slot", Input: "at", Starts: true}, whole, ""},
		{"no time", Take{Type: "slot", Input: "day", Starts: true}, ListedThing{Type: "slot"}, ""},
		{"value", Take{Type: "slot", Input: "where", Value: "machine"}, slot, `"press-2"`},
		{"value that is not kept", Take{Type: "slot", Input: "where", Value: "hall"}, slot, ""},
		{"null", Take{Type: "slot", Input: "where", Value: "none"}, slot, ""},
		{"value outside the contract", Take{Type: "slot", Input: "where", Value: "long"}, slot, ""},
		{"value of another type", Take{Type: "slot", Input: "where", Value: "n"}, slot, ""},
		{"another thing", Take{Type: "ride", Input: "day", Starts: true}, slot, ""},
	} {
		if got, ok := c.take.From(c.thing, schema); string(got) != c.want || ok != (c.want != "") {
			t.Errorf("%s: %s %v, want %s", c.name, got, ok, c.want)
		}
	}
}

func TestOnlyWhatNobodyGaveIsTaken(t *testing.T) {
	def := visitFor(Take{Type: "slot", Input: "day", Starts: true}, Take{Type: "slot", Input: "where", Value: "machine"}, Take{Type: "slot", Input: "clock", Starts: true, Suggest: true})
	slot := ListedThing{Type: "slot", Starts: "2030-06-15T19:00", Values: map[string]json.RawMessage{"machine": json.RawMessage(`"press-2"`)}}
	ask := func(field, reason, assumed string) Ask {
		return Ask{Step: "v", Capability: def.ID, Field: field, Reason: reason, Assumed: json.RawMessage(assumed)}
	}
	for _, c := range []struct {
		name, input string
		bound       []string
		asks        []Ask
		want        string
		taken       []string
		left        string
	}{
		{
			"nothing given", `{"day":"2030-01-01","clock":"00:00"}`, nil,
			[]Ask{ask("day", AskMissing, ""), ask("clock", AskMissing, "")},
			`{"clock":"19:00","day":"2030-06-15","where":"press-2"}`,
			[]string{"day", "where"},
			`clock CONFIRM "19:00"`,
		},
		{"all given", `{"day":"2030-06-16","clock":"08:00","where":"gate"}`, nil, nil, `{"clock":"08:00","day":"2030-06-16","where":"gate"}`, nil, ""},
		{
			"guesses", `{"day":"2030-06-16","clock":"18:30","where":"gate"}`, nil,
			[]Ask{ask("day", AskConfirm, `"2030-06-16"`), ask("clock", AskConfirm, `"18:30"`)},
			`{"clock":"18:30","day":"2030-06-15","where":"gate"}`,
			[]string{"day"},
			`clock CONFIRM "18:30"`,
		},
		{
			"an invalid value of the person", `{"day":"the 40th","clock":"08:00","where":"gate"}`, nil,
			[]Ask{ask("day", AskInvalid, "")},
			`{"clock":"08:00","day":"the 40th","where":"gate"}`, nil, `day INVALID `,
		},
		{"a value of another step", `{"day":"2030-06-16","clock":"08:00"}`, []string{"where"}, nil, `{"clock":"08:00","day":"2030-06-16"}`, nil, ""},
	} {
		step := ProposedStep{Key: "v", Capability: def.ID, Input: json.RawMessage(c.input), Bindings: map[string]Binding{}}
		for _, b := range c.bound {
			step.Bindings[b] = Binding{}
		}
		d := Decision{Proposal: Proposal{Steps: []ProposedStep{step}}, Asks: c.asks}
		got, taken, err := d.TakeOver("v", slot, def.Refers.Takes, def)
		if err != nil {
			t.Fatal(err)
		}
		var asked []string
		for _, a := range got.Asks {
			asked = append(asked, a.Field+" "+a.Reason+" "+string(a.Assumed))
		}
		left := strings.Join(asked, ", ")
		if in := string(got.Proposal.Steps[0].Input); in != c.want || !slices.Equal(taken, c.taken) || left != c.left {
			t.Errorf("%s: input %s, taken %q, asks %q", c.name, in, taken, left)
		}
		if string(d.Proposal.Steps[0].Input) != c.input {
			t.Errorf("%s: the decision that was given is changed", c.name)
		}
	}
	if _, _, err := (Decision{}).TakeOver("v", slot, nil, def); err == nil {
		t.Error("a step that is not in the plan was accepted")
	}
}

// A plan whose only fault is a day that is left out is a question, and carries what an engine needs to go on when it knows the day.
func TestAPlanWithoutItsDayCanBeCompleted(t *testing.T) {
	reg, err := NewRegistry(visitFor())
	if err != nil {
		t.Fatal(err)
	}
	const answer = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Visit"},"steps":[{"key":"v","capability":"visit.request","input":{"clock":"00:00"},"provenance":{"clock":{"source":"default"}}}]}`
	w := When{Request: "a visit there", Now: time.Date(2030, 6, 10, 23, 30, 0, 0, time.UTC), Zone: "Europe/Berlin"}
	d := NextPlanningFor([]json.RawMessage{json.RawMessage(answer), json.RawMessage(answer)}, reg, w)
	if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Field != "day" || len(d.Proposal.Steps) != 0 || d.Undated == nil {
		t.Fatalf("got %+v", d)
	}
	u := *d.Undated
	if len(u.Asks) != 2 || !u.FromSlots || len(u.Proposal.Steps) != 1 {
		t.Fatalf("got %+v, want the plan and an ask for the day and the time", u)
	}
	var in map[string]string
	if err := json.Unmarshal(u.Proposal.Steps[0].Input, &in); err != nil || in["day"] != "2030-06-11" {
		t.Errorf("the placeholder is %v (%v), want today in the zone of the account", in, err)
	}
}
