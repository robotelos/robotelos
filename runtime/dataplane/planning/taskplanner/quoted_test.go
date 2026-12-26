// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"strings"
	"testing"
)

func quotedWriter() CapabilityDef {
	return CapabilityDef{
		ID: "z.write", Version: "1", Description: "Writes a text.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"purpose"},
			"properties": map[string]any{
				"purpose": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0},
				"note":    map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0},
				"said":    map[string]any{"type": "array", "maxItems": 4.0, "items": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}},
			},
		},
		Quoted:  []string{"note", "said"},
		Outputs: []string{"text"}, Outcome: &Outcome{Field: "text", Op: "exists"},
	}
}

func TestOnlyTheWordsOfTheRequestStayInAQuotedInput(t *testing.T) {
	cat := registry(t, quotedWriter())
	request := "Ask the plumber, I am at home after 5, call 0171 22 33."
	cases := []struct{ name, input, want string }{
		{"all written", `{"purpose":"ask","note":"at home after 5","said":["call 0171 22 33"]}`, `{"purpose":"ask","note":"at home after 5","said":["call 0171 22 33"]}`},
		{"other punctuation and case", `{"purpose":"ask","said":["Call 0171-22-33"]}`, `{"purpose":"ask","said":["Call 0171-22-33"]}`},
		{"one entry not written", `{"purpose":"ask","said":["call 0171 22 33","model 26 cm"]}`, `{"purpose":"ask","said":["call 0171 22 33"]}`},
		{"no entry written", `{"purpose":"ask","said":["model 26 cm"]}`, `{"purpose":"ask"}`},
		{"a text not written", `{"purpose":"ask","note":"after 6"}`, `{"purpose":"ask"}`},
		{"a number cut from a longer one", `{"purpose":"ask","said":["0171 2"]}`, `{"purpose":"ask"}`},
	}
	for _, c := range cases {
		p := deriveAnswer(t, `{"key":"w","capability":"z.write","input":`+c.input+`,"provenance":{"said":{"source":"user","confidence":1,"quote":"x"},"note":{"source":"user","confidence":1,"quote":"x"},"purpose":{"source":"user","confidence":1,"quote":"ask"}}}`)
		keepQuoted(&p, cat, request)
		if got := string(p.Steps[0].Input); got != c.want {
			t.Errorf("%s: input = %s, want %s", c.name, got, c.want)
		}
		for _, field := range []string{"note", "said"} {
			if !strings.Contains(c.input, `"`+field+`"`) {
				continue
			}
			if _, labelled := p.Steps[0].Provenance[field]; labelled != strings.Contains(c.want, `"`+field+`"`) {
				t.Errorf("%s: the label of %s is kept = %v, want it only with its value", c.name, field, labelled)
			}
		}
	}
}

func TestAQuotedInputOrABindingOnlyInThePlanIsDeclaredSoItCanBeFilled(t *testing.T) {
	bad := []func(*CapabilityDef){
		func(d *CapabilityDef) { d.Quoted = []string{"missing"} },
		func(d *CapabilityDef) { d.Quoted = []string{"purpose"} },
		func(d *CapabilityDef) {
			d.InputSchema["properties"].(map[string]any)["day"] = map[string]any{"type": "string", "format": "date"}
			d.Quoted = []string{"day"}
		},
		func(d *CapabilityDef) {
			d.InputSchema["properties"].(map[string]any)["count"] = map[string]any{"type": "integer", "minimum": 0.0, "maximum": 9.0}
			d.Quoted = []string{"count"}
		},
		func(d *CapabilityDef) { d.InputTypes = map[string]PortType{"purpose": {Type: "t", InPlan: true}} },
		func(d *CapabilityDef) {
			d.InputTypes = map[string]PortType{"note": {Type: "t", InPlan: true, FromPerson: true}}
		},
	}
	for i, change := range bad {
		d := quotedWriter()
		change(&d)
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("case %d: registered, want it refused", i)
		}
	}
	d := quotedWriter()
	d.InputTypes = map[string]PortType{"note": {Type: "t", InPlan: true}}
	d.Quoted = []string{"said"}
	if _, err := NewRegistry(d); err != nil {
		t.Errorf("an optional quoted list and an optional input bound in the plan: %v", err)
	}
}
