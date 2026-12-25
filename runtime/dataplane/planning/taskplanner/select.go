// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// Progressive disclosure (DESIGN-HTP-METHODS.md 3.4, and the sources: "The Planner MUST NOT be required to see every Skill and Capability in the
// entire system"). Above SelectionThreshold offered capabilities the planner is shown an index first, one line for each, and chooses the few it
// needs; the planning call then holds the contracts of those, and of what their typed inputs need (NarrowCatalog), and of nothing else.

// SelectionThreshold is the number of offered capabilities from which the planner chooses from an index first. The design document names
// about twenty: below it the whole catalog costs less than a second call.
const SelectionThreshold = 20

// MaxSelection is how many capabilities the planner may choose. A request that needs more is planned in more than one go.
const MaxSelection = 6

// NeedsSelection says whether the planner has to choose from an index first.
func NeedsSelection(defs []CapabilityDef) bool { return len(defs) > SelectionThreshold }

// RenderIndex lists the capabilities, sorted by id, one line each: the id, the first sentence of what it does, and what it serves. It has
// no input: those are in the contract that is loaded after the choice.
func RenderIndex(defs []CapabilityDef) string {
	sorted := slices.Clone(defs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	lines := make([]string, len(sorted))
	for i, d := range sorted {
		line := d.ID + ": " + firstSentence(d.Description)
		if len(d.Serves) > 0 {
			line += " (serves: " + strings.Join(d.Serves, ", ") + ")"
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

// firstSentence is the text up to the first full stop that ends a sentence. It reads no word: it cuts at punctuation.
func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i+1]
	}
	const longest = 160
	if len(s) > longest {
		s = strings.TrimSpace(s[:longest]) + "..."
	}
	return s
}

// NarrowCatalog returns the contracts the planning call needs: the chosen capabilities and, for each typed input of them that the person
// does not give (a precondition), the capabilities that produce its type, again for theirs, to the depth of the derivation. The planner
// derives the steps from those (ExpandAnswer); the model does not have to name them.
func NarrowCatalog(chosen []string, defs []CapabilityDef) []CapabilityDef {
	byID := make(map[string]CapabilityDef, len(defs))
	for _, d := range defs {
		byID[d.ID] = d
	}
	in := map[string]bool{}
	frontier := []string{}
	for _, id := range chosen {
		if _, ok := byID[id]; ok && !in[id] {
			in[id] = true
			frontier = append(frontier, id)
		}
	}
	for depth := 0; depth < maxDerivationDepth && len(frontier) > 0; depth++ {
		var next []string
		for _, id := range frontier {
			for _, port := range byID[id].InputTypes {
				if port.FromPerson || port.InPlan {
					continue
				}
				for _, d := range defs {
					if in[d.ID] {
						continue
					}
					for _, out := range d.OutputTypes {
						if out.Type == port.Type {
							in[d.ID] = true
							next = append(next, d.ID)
							break
						}
					}
				}
			}
		}
		frontier = next
	}
	out := make([]CapabilityDef, 0, len(in))
	for id := range in {
		out = append(out, byID[id])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// SelectionSchema limits the answer of the choice to a short list of ids of the catalog.
func SelectionSchema(defs []CapabilityDef) (json.RawMessage, error) {
	if len(defs) == 0 {
		return nil, errors.New("taskplanner: a selection from nothing")
	}
	ids := make([]string, len(defs))
	for i, d := range defs {
		ids[i] = d.ID
	}
	sort.Strings(ids)
	schema := ordered{
		{"type", "object"},
		{"required", []string{AnswerKey}},
		{"additionalProperties", false},
		{"properties", ordered{{AnswerKey, ordered{
			{"type", "object"},
			{"required", []string{"capabilities"}},
			{"additionalProperties", false},
			{"properties", ordered{{"capabilities", ordered{
				{"type", "array"},
				{"minItems", 1},
				{"maxItems", MaxSelection},
				{"uniqueItems", true},
				{"items", enum(ids...)},
			}}}},
		}}}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("taskplanner: encode the selection schema: %w", err)
	}
	return raw, nil
}

// DecodeSelection reads the answer of the choice: ids that are in the catalog, at most MaxSelection, sorted and without repeats. Anything
// else is malformed.
func DecodeSelection(raw json.RawMessage, cat Catalog) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var a struct {
		Capabilities []string `json:"capabilities"`
	}
	if err := dec.Decode(&a); err != nil {
		return nil, fmt.Errorf("%w: the selection: %w", ErrMalformed, err)
	}
	if len(a.Capabilities) == 0 || len(a.Capabilities) > MaxSelection {
		return nil, fmt.Errorf("%w: the selection names %d capabilities", ErrMalformed, len(a.Capabilities))
	}
	seen := map[string]bool{}
	var ids []string
	for _, id := range a.Capabilities {
		if _, ok := cat.Lookup(id); !ok {
			return nil, fmt.Errorf("%w: %q is not a capability of the catalog", ErrMalformed, id)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

// SelectionInput is what the choice is asked: the catalog the account may use and the words of the person.
type SelectionInput struct {
	Catalog []CapabilityDef `json:"catalog"`
	Request string          `json:"request"`
}

// RenderSelection builds the prompt of the choice: the rules and the index as the system text, the request as the user text.
func RenderSelection(in SelectionInput) (system, user string, err error) {
	if len(in.Catalog) == 0 {
		return "", "", errors.New("taskplanner: a selection from nothing")
	}
	system = strings.Replace(prompts.Selector().Text, prompts.CatalogPlaceholder, RenderIndex(in.Catalog), 1)
	return system, "<request>" + escape(in.Request) + "</request>\n", nil
}
