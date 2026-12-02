// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package promptpatch

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// FuzzMerge: a patch that names nothing returns the stored prompt as a spec; with any patch, Merge never panics, a
// refusal wraps ErrPatch, and the contract it returns fits its mode: a schema only in object and array mode, enum
// values only in enum mode.
func FuzzMerge(f *testing.F) {
	f.Add("text", "object", `{"type":"object"}`, "", true)
	f.Add("object", "enum", "", "a,b", true)
	f.Add("object", "array", "", "", false)
	f.Add("enum", "text", `{"x":1}`, "z", true)
	f.Add("", "", "", "", false)
	f.Add("object", "object", `{"type":"object"}`, "x,y", true)
	f.Add("enum", "enum", `{"type":"object"}`, "x,y", true)
	f.Add("text", "sideways", `[1]`, "", true)
	f.Fuzz(func(t *testing.T, storedMode, mode, schemaJSON, enum string, givenMode bool) {
		stored := &controlplanev1.Prompt{Name: "n", Description: "d", PromptType: "chat", Scope: "team", Content: "c", OutputMode: storedMode, OutputStrict: true}

		empty, err := Merge(stored, Patch{})
		if err != nil && storedMode != "object" && storedMode != "array" && storedMode != "enum" {
			t.Fatalf("an empty patch of a stored %q prompt was refused: %v", storedMode, err)
		}
		if err == nil && (empty.GetName() != "n" || empty.GetContent() != "c" || empty.GetScope() != "team") {
			t.Fatalf("an empty patch changed the prompt: %+v", empty)
		}

		p := Patch{}
		if givenMode {
			p.OutputMode = new(mode)
		}
		var schema map[string]any
		if json.Unmarshal([]byte(schemaJSON), &schema) == nil && schemaJSON != "" {
			p.OutputSchema = schema
		}
		if enum != "" {
			p.OutputEnumValues = strings.Split(enum, ",")
		}
		spec, err := Merge(stored, p)
		if err != nil {
			if !errors.Is(err, ErrPatch) {
				t.Fatalf("a refused patch must wrap ErrPatch: %v", err)
			}
			return
		}
		switch got := spec.GetOutputMode(); got {
		case "object", "array":
			if len(spec.GetOutputEnumValues()) != 0 {
				t.Fatalf("a %s prompt kept enum values: %v", got, spec.GetOutputEnumValues())
			}
		case "enum":
			if spec.GetOutputSchema() != nil {
				t.Fatalf("an enum prompt kept a schema")
			}
		default:
			if spec.GetOutputSchema() != nil || len(spec.GetOutputEnumValues()) != 0 {
				t.Fatalf("a %q prompt kept a schema or enum values", got)
			}
		}
	})
}
