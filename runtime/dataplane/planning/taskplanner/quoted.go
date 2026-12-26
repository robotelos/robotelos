// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// keepQuoted takes out of each step the entries of its quoted inputs (CapabilityDef.Quoted) that the request does not write, compared as a
// quote is, in whole words: what remains is the person's own words, and nothing that the planner took from a result, a guess or its own idea. A text that
// is not written is dropped with its label; of a list, only the entries that are not.
func keepQuoted(p *PlanAnswer, cat Catalog, request string) {
	p.Steps = slices.Clone(p.Steps)
	for i := range p.Steps {
		s := &p.Steps[i]
		def, ok := cat.Lookup(s.Capability)
		if !ok || len(def.Quoted) == 0 {
			continue
		}
		input := inputObject(s.Input)
		changed := false
		for _, field := range def.Quoted {
			raw, has := input[field]
			if !has {
				continue
			}
			var text string
			var list []string
			switch {
			case json.Unmarshal(raw, &text) == nil:
				if writtenWhole(text, request) {
					continue
				}
				delete(input, field)
			case json.Unmarshal(raw, &list) == nil:
				kept := slices.DeleteFunc(slices.Clone(list), func(entry string) bool { return !writtenWhole(entry, request) })
				if len(kept) == len(list) {
					continue
				}
				if len(kept) == 0 {
					delete(input, field)
				} else if b, err := json.Marshal(kept); err == nil {
					input[field] = b
				}
			default:
				delete(input, field)
			}
			changed = true
			if _, has := input[field]; !has {
				s.Provenance = cloneWithout(s.Provenance, field)
			}
		}
		if !changed {
			continue
		}
		if b, err := json.Marshal(input); err == nil {
			s.Input = b
		}
	}
}

// writtenWhole says whether the request writes the text in whole words, compared as a quote is (wordsOf): "0171 2" is not written in
// "0171 22".
func writtenWhole(text, request string) bool {
	q := wordsOf(text)
	return q != "" && strings.Contains(" "+wordsOf(request)+" ", " "+q+" ")
}

func cloneWithout(labels map[string]FieldSource, field string) map[string]FieldSource {
	if _, has := labels[field]; !has {
		return labels
	}
	out := make(map[string]FieldSource, len(labels))
	for k, v := range labels {
		if k != field {
			out[k] = v
		}
	}
	return out
}

// checkQuoted refuses a quoted input that is not an optional text or list of texts: a required one would be asked again and again for
// words the person said in another form.
func checkQuoted(d CapabilityDef) error {
	props, _ := d.InputSchema["properties"].(map[string]any)
	for _, field := range d.Quoted {
		p, _ := props[field].(map[string]any)
		items, _ := p["items"].(map[string]any)
		switch {
		case p == nil:
			return fmt.Errorf("the quoted input %q is not an input", field)
		case slices.Contains(requiredFields(d.InputSchema), field):
			return fmt.Errorf("the quoted input %q is required", field)
		case p["type"] != "string" && (p["type"] != "array" || items["type"] != "string"):
			return fmt.Errorf("the quoted input %q is neither a text nor a list of texts", field)
		case p["format"] != nil || items["format"] != nil:
			return errors.New("a quoted input holds words, not a date or a time: " + field)
		}
	}
	return nil
}

// checkInPlan refuses a port bound only within the plan that could never be filled (a required input, or one the person gives), and a
// port filled only by a producer that the person is said to give.
func checkInPlan(d CapabilityDef) error {
	for field, port := range d.InputTypes {
		if !port.InPlan {
			continue
		}
		if port.FromPerson || port.Bound || slices.Contains(requiredFields(d.InputSchema), field) {
			return fmt.Errorf("the input %q is bound only within the plan, so it is optional and not given by the person", field)
		}
	}
	for field, port := range d.InputTypes {
		if port.Bound && port.FromPerson {
			return fmt.Errorf("the input %q is filled only by a producer, so the person does not give it", field)
		}
	}
	return nil
}
