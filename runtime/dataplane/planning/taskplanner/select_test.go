// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// Progressive disclosure (DESIGN-HTP-METHODS.md 3.4): with many capabilities the planner first chooses from an index of one line each, and
// only the contracts of what it chose, and of what the contracts of those need, go into the planning call.

func manyDefs(n int) []CapabilityDef {
	defs := readAndWrite()
	for i := range n {
		defs = append(defs, CapabilityDef{
			ID: "other.thing" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Version: "1",
			Description: "Does something number " + string(rune('a'+i%26)) + ". It has a long explanation that the index must not carry.",
			Kind:        KindQuery, RetrySafe: true,
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"q"},
				"properties": map[string]any{"q": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 20.0, "description": "A very specific description of the query."}},
			},
			Outputs: []string{"r"}, Outcome: &Outcome{Field: "r", Op: "exists"},
		})
	}
	return defs
}

func TestTheIndexIsOneLinePerCapabilityWithoutItsInputs(t *testing.T) {
	defs := manyDefs(30)
	index := RenderIndex(defs)
	lines := strings.Split(index, "\n")
	if len(lines) != len(defs) {
		t.Fatalf("%d lines for %d capabilities:\n%s", len(lines), len(defs), index)
	}
	for _, l := range lines {
		if strings.Contains(l, "long explanation") || strings.Contains(l, "specific description") || strings.Contains(l, "required") {
			t.Errorf("the index carries more than the first sentence: %q", l)
		}
	}
	if !strings.HasPrefix(lines[0], "other.") || !slices.IsSorted(lines) {
		t.Errorf("the index is sorted by id: %q ...", lines[0])
	}
	var full int
	for _, d := range defs {
		full += len(d.Description)
		for _, l := range inputLines(d) {
			full += len(l)
		}
	}
	if len(index) >= len(renderCatalog(defs))/2 {
		t.Errorf("the index (%d characters) must be far smaller than the catalog (%d)", len(index), len(renderCatalog(defs)))
	}
}

func inputLines(d CapabilityDef) []string {
	return strings.Split(renderCatalog([]CapabilityDef{d}), "\n")[1:]
}

// A capability that needs the version of a thing needs the read that gives it: choosing the write brings the read into the planning call, so that
// the planner can derive it. The rest stays out.
func TestChoosingAWriteBringsTheReadItNeedsAndNothingElse(t *testing.T) {
	defs := manyDefs(30)
	got := NarrowCatalog([]string{"x.update"}, defs)
	ids := make([]string, len(got))
	for i, d := range got {
		ids[i] = d.ID
	}
	if !slices.Equal(ids, []string{"x.get", "x.update"}) {
		t.Fatalf("narrowed to %v, want the write and the read that produces its version", ids)
	}
	if got := NarrowCatalog([]string{"other.thingaa"}, defs); len(got) != 1 || got[0].ID != "other.thingaa" {
		t.Errorf("a capability without typed inputs needs nothing else: %+v", got)
	}
	// An input bound only within the plan brings no producer: the step does without it when the planner chose none.
	inPlan := slices.Clone(defs)
	for i := range inPlan {
		if inPlan[i].ID == "x.update" {
			inPlan[i].InputTypes = map[string]PortType{"expectedVersion": {Type: "thing.version", Of: []string{"id"}, InPlan: true}}
		}
	}
	if got := NarrowCatalog([]string{"x.update"}, inPlan); len(got) != 1 || got[0].ID != "x.update" {
		t.Errorf("an input bound only in the plan brought %+v", got)
	}
	// An id that is not in the catalog is ignored here (the decoder refuses it before).
	if got := NarrowCatalog([]string{"nothing"}, defs); len(got) != 0 {
		t.Errorf("an unknown id gave %+v", got)
	}
}

func TestTheSelectionIsAShortListOfKnownIdsAndNothingElse(t *testing.T) {
	defs := manyDefs(30)
	cat := registry(t, defs...)
	schema, err := SelectionSchema(defs)
	if err != nil || !strings.Contains(string(schema), `"x.update"`) {
		t.Fatalf("schema: %s, %v", schema, err)
	}
	ids, err := DecodeSelection(json.RawMessage(`{"capabilities":["x.update","x.update","other.thingaa"]}`), cat)
	if err != nil || !slices.Equal(ids, []string{"other.thingaa", "x.update"}) {
		t.Errorf("ids = %v, %v: sorted and without repeats", ids, err)
	}
	for name, raw := range map[string]string{
		"an id that is not in the catalog": `{"capabilities":["mail.send"]}`,
		"nothing at all":                   `{"capabilities":[]}`,
		"too many":                         `{"capabilities":["x.get","x.update","other.thingaa","other.thingba","other.thingca","other.thingda","other.thingea"]}`,
		"another member":                   `{"capabilities":["x.get"],"input":{}}`,
	} {
		if _, err := DecodeSelection(json.RawMessage(raw), cat); err == nil {
			t.Errorf("%s was accepted", name)
		} else if !errors.Is(err, ErrMalformed) && name != "nothing at all" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyACatalogAboveTheThresholdIsChosenFrom(t *testing.T) {
	if NeedsSelection(manyDefs(0)) || !NeedsSelection(manyDefs(SelectionThreshold)) {
		t.Errorf("threshold %d: %v %v", SelectionThreshold, NeedsSelection(manyDefs(0)), NeedsSelection(manyDefs(SelectionThreshold)))
	}
}
