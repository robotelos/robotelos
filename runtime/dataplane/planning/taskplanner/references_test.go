// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A cancel names a booking by reference (docs/architecture/design-cancel-with-approval.md, 3.3): the reference fields come from the
// person's words, and the engine binds the id. The model never supplies the id.

func referenceCatalog(t *testing.T) *Registry {
	t.Helper()
	props := func() map[string]any {
		return map[string]any{
			"party_size":      map[string]any{"type": "integer", "minimum": 1.0, "maximum": 12.0},
			"time":            map[string]any{"type": "string", "format": "local-time"},
			"date":            map[string]any{"type": "string", "format": "date"},
			"restaurant_name": map[string]any{"type": "string", "minLength": 1.0},
		}
	}
	book := CapabilityDef{
		ID: "table.book", Version: "1", Kind: KindAction, RetrySafe: true, Description: "Books a table.",
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"date", "party_size", "time"}, "properties": props()},
		Outputs:     []string{"status", "reservation_id"}, Outcome: &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
	}
	cancel := CapabilityDef{
		ID: "table.cancel", Version: "1", Kind: KindAction, RetrySafe: true, Description: "Cancels a table.",
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": props()},
		Outputs:     []string{"status"}, Outcome: &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)},
		Supersedes: []Supersede{{Capability: "table.book", Field: "reservation_id", Reference: []string{"date", "party_size", "restaurant_name", "time"}}},
	}
	reg, err := NewRegistry(book, cancel)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func inputOf(t *testing.T, s AnswerStep) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(s.Input, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAReferenceKeepsOnlyWhatThePersonSaidAndNeverAnID(t *testing.T) {
	cat := referenceCatalog(t)
	friday := "friday"
	w := When{Now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC), Zone: "UTC", Request: "Cancel my table for two at Luigi's on Friday"}
	p := &PlanAnswer{Steps: []AnswerStep{{
		Key: "cancel", Capability: "table.cancel",
		Input: json.RawMessage(`{"reservation_id":"R-made-up","date":"2026-12-10","party_size":2,"restaurant_name":"Luigi's","time":"19:00"}`),
		Provenance: map[string]FieldSource{
			"date":            {Source: SourceDerived, Quote: "on Friday", Day: &DaySpec{Weekday: friday}},
			"party_size":      {Source: SourceUser, Quote: "for two"},
			"restaurant_name": {Source: SourceUser, Quote: "at Luigi's"},
			"time":            {Source: SourceUser, Quote: "at 19:00"}, // not in the request: a guess
		},
	}}}
	GroundReferences(w, p, cat)
	got := inputOf(t, p.Steps[0])
	if _, has := got["reservation_id"]; has {
		t.Errorf("the id the model wrote is kept: %v", got)
	}
	if got["date"] != "2026-12-11" {
		t.Errorf("date = %v, want the Friday the label names, 2026-12-11", got["date"])
	}
	if got["party_size"] != 2.0 || got["restaurant_name"] != "Luigi's" {
		t.Errorf("the grounded fields are not kept: %v", got)
	}
	if _, has := got["time"]; has {
		t.Errorf("a time nobody said is kept: %v", got)
	}
	if _, has := p.Steps[0].Provenance["time"]; has {
		t.Error("the label of a dropped field is kept")
	}
}

func TestAnUnlabelledOrDefaultReferenceIsDropped(t *testing.T) {
	cat := referenceCatalog(t)
	w := When{Now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC), Zone: "UTC", Request: "Cancel the table at Luigi's"}
	p := &PlanAnswer{Steps: []AnswerStep{{
		Key: "cancel", Capability: "table.cancel",
		Input: json.RawMessage(`{"restaurant_name":"Luigi's","party_size":4,"date":"2026-12-10"}`),
		Provenance: map[string]FieldSource{
			"party_size": {Source: SourceDefault, Quote: ""},
			"date":       {Source: SourceDefault, Day: &DaySpec{}},
		},
	}}}
	GroundReferences(w, p, cat)
	if got := inputOf(t, p.Steps[0]); len(got) != 0 {
		t.Errorf("input = %v, want nothing: no field is grounded", got)
	}
}

func TestAStepOfAnotherCapabilityIsLeftAlone(t *testing.T) {
	cat := referenceCatalog(t)
	in := `{"date":"2026-12-10","party_size":2,"time":"19:00"}`
	p := &PlanAnswer{Steps: []AnswerStep{{Key: "book", Capability: "table.book", Input: json.RawMessage(in)}}}
	GroundReferences(When{Request: "x", Now: time.Now(), Zone: "UTC"}, p, cat)
	if string(p.Steps[0].Input) != in {
		t.Errorf("input = %s, want it unchanged", p.Steps[0].Input)
	}
}

// A semantic-v1 proposal has no labels: nothing of a reference can be grounded, and the id is never taken.
func TestAProposalWithoutLabelsKeepsNoReferenceAndNoID(t *testing.T) {
	cat := referenceCatalog(t)
	p := Proposal{Steps: []ProposedStep{
		{Key: "cancel", Capability: "table.cancel", Input: json.RawMessage(`{"reservation_id":"R1","restaurant_name":"Luigi's"}`)},
		{Key: "book", Capability: "table.book", Input: json.RawMessage(`{"date":"2026-12-10","party_size":2,"time":"19:00"}`)},
	}}
	got := StripReferences(p, cat)
	if string(got.Steps[0].Input) != `{}` {
		t.Errorf("cancel input = %s, want {}", got.Steps[0].Input)
	}
	if string(got.Steps[1].Input) != `{"date":"2026-12-10","party_size":2,"time":"19:00"}` {
		t.Errorf("book input = %s, want it unchanged", got.Steps[1].Input)
	}
	if string(p.Steps[0].Input) == `{}` {
		t.Error("the proposal given was changed in place")
	}
}

func TestNextPlanningDropsTheIDOfASemanticProposal(t *testing.T) {
	cat := referenceCatalog(t)
	raw := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Cancel","successCriteria":[{"key":"c","fact":"cancel.status","op":"equals","value":"cancelled"}]},
	  "steps":[{"key":"cancel","capability":"table.cancel","input":{"reservation_id":"R1"},"dependsOn":[],"produces":{"cancel.status":"status"}}]}`
	d := NextPlanningFor([]json.RawMessage{json.RawMessage(raw)}, cat, When{})
	if d.Kind != DecideLegacy {
		t.Fatalf("decision = %+v", d)
	}
	if strings.Contains(string(d.Proposal.Steps[0].Input), "R1") {
		t.Errorf("the proposal keeps the id: %s", d.Proposal.Steps[0].Input)
	}
}

// The answer schema lets the model label a reference field, with a day for a date, without making it fill one.
func TestTheAnswerSchemaLabelsReferenceFieldsWithoutRequiringThem(t *testing.T) {
	cat := referenceCatalog(t)
	raw, err := AnswerSchema(cat.List())
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	i := strings.Index(s, `"enum":["table.cancel"]`)
	if i < 0 {
		t.Fatalf("no step for the cancel in %s", s)
	}
	cancel := s[i:]
	if j := strings.Index(cancel, `"enum":["table.book"]`); j > 0 {
		cancel = cancel[:j]
	}
	if !strings.Contains(cancel, `"provenance"`) {
		t.Fatalf("the cancel step has no provenance: %s", cancel)
	}
	_, prov, _ := strings.Cut(cancel, `"provenance"`)
	if !strings.Contains(prov, `"restaurant_name"`) || !strings.Contains(prov, `"day"`) {
		t.Errorf("the reference fields are not labelled, or the date has no day: %s", prov)
	}
	if strings.Contains(prov, `"required":["date","party_size","restaurant_name","time"]`) {
		t.Errorf("the labels of the reference fields are required: %s", prov)
	}
}

func TestADeclarationThatResolvesByReferenceIsChecked(t *testing.T) {
	cat := referenceCatalog(t)
	book, _ := cat.Lookup("table.book")
	cancel, _ := cat.Lookup("table.cancel")
	bad := cancel
	bad.Supersedes = []Supersede{{Capability: "table.book", Field: "reservation_id", Reference: []string{"colour"}}}
	if _, err := NewRegistry(book, bad); err == nil {
		t.Error("a reference that is not an input is accepted")
	}
	withID := cancel
	withID.InputSchema = map[string]any{"type": "object", "properties": map[string]any{
		"reservation_id": map[string]any{"type": "string"}, "date": map[string]any{"type": "string", "format": "date"},
	}}
	withID.Supersedes = []Supersede{{Capability: "table.book", Field: "reservation_id", Reference: []string{"date"}}}
	if _, err := NewRegistry(book, withID); err == nil {
		t.Error("a declaration that resolves by reference and lets the model write the id is accepted")
	}
	if fields := ReferenceFields(cancel); strings.Join(fields, ",") != "date,party_size,restaurant_name,time" {
		t.Errorf("reference fields = %v", fields)
	}
	if _, ok := ResolvingSupersede(book); ok {
		t.Error("the booking resolves nothing")
	}
}
