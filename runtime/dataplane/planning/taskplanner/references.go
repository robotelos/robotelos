// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"sort"
)

// A step of a capability that names a booking by reference (Supersede.Reference) carries only what the person said about the booking
// (design-cancel-with-approval.md, 3.3). The engine binds the identifier from the ledger; the model never supplies it, and a reference field
// that the person's words do not ground is dropped, so that it does not narrow the bookings by a value nobody said.

// ResolvingSupersede is the declaration of def that names the resource by reference, if it has one.
func ResolvingSupersede(def CapabilityDef) (Supersede, bool) {
	for _, s := range def.Supersedes {
		if len(s.Reference) > 0 {
			return s, true
		}
	}
	return Supersede{}, false
}

// ReferenceFields lists the reference fields of def, sorted; none for a capability that names nothing by reference.
func ReferenceFields(def CapabilityDef) []string {
	s, ok := ResolvingSupersede(def)
	if !ok {
		return nil
	}
	out := slices.Clone(s.Reference)
	sort.Strings(out)
	return slices.Compact(out)
}

// GroundReferences keeps, in every step that names a booking by reference, only the reference fields that the words of the request ground,
// and never the identifier. It runs after ApplyDays. A day is the one its label names (NamedDay); a number must be shown in the request; a
// time of day must be shown by the words; any other value must have a quote that is in the request. A field without a label, or labelled
// as a default, is dropped with its label.
func GroundReferences(w When, p *PlanAnswer, cat Catalog) {
	if p == nil || cat == nil {
		return
	}
	for i := range p.Steps {
		s := &p.Steps[i]
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			continue
		}
		sup, ok := ResolvingSupersede(def)
		if !ok {
			continue
		}
		var in map[string]json.RawMessage
		if json.Unmarshal(s.Input, &in) != nil || in == nil {
			in = map[string]json.RawMessage{}
		}
		var inputs map[string]any
		_ = json.Unmarshal(s.Input, &inputs)
		out := map[string]json.RawMessage{}
		props, _ := def.InputSchema["properties"].(map[string]any)
		for _, field := range sup.Reference {
			raw, has := in[field]
			label, labelled := s.Provenance[field]
			if !has || !labelled || label.Source == SourceDefault {
				continue
			}
			format, _ := props[field].(map[string]any)["format"].(string)
			var value any
			_ = json.Unmarshal(raw, &value)
			switch format {
			case "date":
				if day, ok := NamedDay(w, *s, field); ok {
					out[field] = json.RawMessage(`"` + day + `"`)
				}
			case "local-time":
				if text, _ := value.(string); text != "" && TimeSaid(text, label.Quote, w.Request, takenNumbers(field, inputs, s.Provenance)) {
					out[field] = raw
				}
			default:
				if n, isNumber := value.(float64); isNumber {
					if shownInRequest(n, label.Quote, w.Request) {
						out[field] = raw
					}
				} else if quoteIsIn(label.Quote, w.Request) {
					out[field] = raw
				}
			}
		}
		for field := range s.Provenance {
			if _, kept := out[field]; !kept && slices.Contains(sup.Reference, field) {
				delete(s.Provenance, field)
			}
		}
		s.Input = mustInput(out)
	}
}

// StripReferences is GroundReferences for a proposal, which has no labels: no reference field can be grounded, so every one is dropped, and
// the identifier with them. It returns a copy and leaves p as it was.
func StripReferences(p Proposal, cat Catalog) Proposal {
	if cat == nil {
		return p
	}
	steps := slices.Clone(p.Steps)
	for i, s := range steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			continue
		}
		if _, ok := ResolvingSupersede(def); ok {
			steps[i].Input = json.RawMessage(`{}`)
		}
	}
	p.Steps = steps
	return p
}

func mustInput(m map[string]json.RawMessage) json.RawMessage {
	b, err := json.Marshal(m)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}
