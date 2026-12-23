// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// compareDef compares offers: what is compared is required; the place and the usage only some requests need.
func compareDef() CapabilityDef {
	return CapabilityDef{
		ID: "offers.compare", Version: "1", Description: "Compares offers.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"subject"},
			"properties": map[string]any{
				"subject":      map[string]any{"type": "string", "minLength": 2.0},
				"postal_code":  map[string]any{"type": "string", "minLength": 2.0},
				"yearly_usage": map[string]any{"type": "number", "minimum": 0.0},
				"months":       map[string]any{"type": "integer", "minimum": 1.0},
			},
		},
		Outputs: []string{"count"}, Outcome: &Outcome{Field: "count", Op: "exists"},
		Askable: []string{"postal_code", "yearly_usage"},
	}
}

// An askable input is asked only when the model labels it: a request that needs it and does not give it. Left out, it is not asked;
// given by the person, it is filled. Another optional input is never asked.
func TestAnAskableInputIsAskedOnlyWhenTheRequestNeedsIt(t *testing.T) {
	def := compareDef()
	user := FieldSource{Source: SourceUser, Confidence: new(1.0), Quote: "x"}
	guess := FieldSource{Source: SourceDefault, Confidence: new(0.0)}
	for name, c := range map[string]struct {
		input string
		prov  map[string]FieldSource
		want  string
	}{
		"not needed":              {`{"subject":"a kettle"}`, map[string]FieldSource{"subject": user}, "[{subject FILLED}]"},
		"needed and missing":      {`{"subject":"power","postal_code":"60311","yearly_usage":0}`, map[string]FieldSource{"subject": user, "postal_code": user, "yearly_usage": guess}, "[{postal_code FILLED} {subject FILLED} {yearly_usage MISSING}]"},
		"needed and given":        {`{"subject":"power","yearly_usage":3500}`, map[string]FieldSource{"subject": user, "yearly_usage": user}, "[{subject FILLED} {yearly_usage FILLED}]"},
		"another optional input":  {`{"subject":"power","months":1}`, map[string]FieldSource{"subject": user, "months": guess}, "[{subject FILLED}]"},
		"written without a label": {`{"subject":"power","postal_code":"10115"}`, map[string]FieldSource{"subject": user}, "[{postal_code FILLED} {subject FILLED}]"},
	} {
		if got := fmt.Sprint(ClassifySlots(def, json.RawMessage(c.input), c.prov)); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// A clarification names required inputs only: an askable one is asked from the step of a plan, whose answer fills the step, so that it
// cannot be lost on the way to a plan made again.
func TestAClarificationNamesNoAskableInput(t *testing.T) {
	reg, err := NewRegistry(compareDef())
	if err != nil {
		t.Fatal(err)
	}
	ask := func(field string) error {
		return CheckClarification(Clarification{Missing: []Missing{{Capability: "offers.compare", Field: field}}, Questions: []string{"Which?"}}, reg)
	}
	if err := ask("subject"); err != nil {
		t.Errorf("a required input: %v", err)
	}
	if err := ask("yearly_usage"); err == nil {
		t.Error("an askable input was taken")
	}
	if err := ask("months"); err == nil {
		t.Errorf("another optional input: %v", err)
	}
}

// The model may label an askable input, need not, and is told which inputs are askable.
func TestTheModelIsShownTheAskableInputs(t *testing.T) {
	def := compareDef()
	schema, err := AnswerSchema([]CapabilityDef{def})
	if err != nil {
		t.Fatal(err)
	}
	s := string(schema)
	if !strings.Contains(s, `"provenance":{"type":"object","required":["subject"],`) || !strings.Contains(s, `"yearly_usage":{"type":"object"`) {
		t.Errorf("the provenance of a step: %s", s)
	}
	if !strings.Contains(s, `"field":{"type":"string","enum":["subject"]}`) {
		t.Errorf("what a clarification may name: %s", s)
	}
	if c := renderCatalog([]CapabilityDef{def}); !strings.Contains(c, "ask for postal_code, yearly_usage like a required value") {
		t.Errorf("the catalog says %q", c)
	}
}

// An askable input is an optional input, named once, of a capability that does not hand over.
func TestAskableInputsAreChecked(t *testing.T) {
	for name, tune := range map[string]func(*CapabilityDef){
		"not an input": func(d *CapabilityDef) { d.Askable = []string{"place"} },
		"required":     func(d *CapabilityDef) { d.Askable = []string{"subject"} },
		"named twice":  func(d *CapabilityDef) { d.Askable = []string{"postal_code", "postal_code"} },
		"hands over":   func(d *CapabilityDef) { d.Handoff = &Handoff{WithinSeconds: 3600} },
	} {
		d := compareDef()
		tune(&d)
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// An input that names a booking made earlier, or that another step produces, is never asked, so it is not askable.
func TestAnAskableInputIsTheOnesOwn(t *testing.T) {
	d := compareDef()
	d.Supersedes = []Supersede{{Capability: "offers.order", Field: "order_id", Reference: []string{"postal_code"}}}
	if err := checkAskable(d); err == nil || !strings.Contains(err.Error(), "booking") {
		t.Errorf("a reference: %v", err)
	}
	d = compareDef()
	d.InputTypes = map[string]PortType{"postal_code": {Type: "place.postal_code"}}
	if err := checkAskable(d); err == nil || !strings.Contains(err.Error(), "produced") {
		t.Errorf("a produced input: %v", err)
	}
	d.InputTypes = map[string]PortType{"postal_code": {Type: "place.postal_code", FromPerson: true}}
	if err := checkAskable(d); err != nil {
		t.Errorf("an input the person gives: %v", err)
	}
}

// An askable value the model wrote without a label counts only when the request shows it; otherwise the person confirms it. A labelled one
// is judged by its label.
func TestAnUnlabelledAskableValueIsGroundedInTheRequest(t *testing.T) {
	def := compareDef()
	user := FieldSource{Source: SourceUser, Confidence: new(1.0), Quote: "power"}
	const request = "compare power tariffs for 60311 at 3500 kWh"
	for name, c := range map[string]struct{ input, want string }{
		"shown":           {`{"subject":"power","postal_code":"60311","yearly_usage":3500}`, "[{postal_code FILLED} {subject FILLED} {yearly_usage FILLED}]"},
		"a made-up code":  {`{"subject":"power","postal_code":"10115"}`, "[{postal_code LOW_CONFIDENCE} {subject FILLED}]"},
		"a made-up usage": {`{"subject":"power","yearly_usage":2500}`, "[{subject FILLED} {yearly_usage LOW_CONFIDENCE}]"},
	} {
		if got := fmt.Sprint(ClassifySlotsFor(def, json.RawMessage(c.input), map[string]FieldSource{"subject": user}, request)); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
