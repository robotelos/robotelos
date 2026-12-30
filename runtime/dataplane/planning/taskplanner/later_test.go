// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
)

func TestAnAnswerThatComesLaterNeedsAReading(t *testing.T) {
	value := func(s string) json.RawMessage { return json.RawMessage(`"` + s + `"`) }
	object := map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}}
	book := func() CapabilityDef {
		return CapabilityDef{
			ID: "table.book", Version: "1", Kind: KindAction, Approval: AskAlways, RetrySafe: true, Description: "Books.",
			InputSchema: object, Outputs: []string{"status", "id"},
			Outcome:       &Outcome{Field: "status", Op: "equals", Value: value("confirmed")},
			Makes:         &Thing{Type: "reservation", ID: "id"},
			AnsweredLater: &AnsweredLater{Requested: Outcome{Field: "status", Op: "equals", Value: value("requested")}, Read: "table.read", EverySeconds: 5, WithinSeconds: 60},
		}
	}
	read := CapabilityDef{
		ID: "table.read", Version: "1", Kind: KindQuery, RetrySafe: true, Description: "Reads.", InputSchema: object, Outputs: []string{"status"},
		Outcome: &Outcome{Field: "status", Op: "exists"},
	}
	if _, err := NewRegistry(book(), read); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*CapabilityDef){
		"no reading":             func(d *CapabilityDef) { d.AnsweredLater.Read = "" },
		"a reading nobody has":   func(d *CapabilityDef) { d.AnsweredLater.Read = "table.other" },
		"a reading that acts":    func(d *CapabilityDef) { d.AnsweredLater.Read = "table.book" },
		"no period":              func(d *CapabilityDef) { d.AnsweredLater.EverySeconds = 0 },
		"no time limit":          func(d *CapabilityDef) { d.AnsweredLater.WithinSeconds = 0 },
		"the promise itself":     func(d *CapabilityDef) { d.AnsweredLater.Requested.Value = value("confirmed") },
		"an unknown output":      func(d *CapabilityDef) { d.AnsweredLater.Requested.Field = "state" },
		"nothing to keep":        func(d *CapabilityDef) { d.Makes = nil },
		"no promise to wait for": func(d *CapabilityDef) { d.Outcome = nil },
	} {
		d := book()
		change(&d)
		if _, err := NewRegistry(d, read); err == nil {
			t.Errorf("%s: registered", name)
		}
	}
}
