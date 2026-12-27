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

// What can be done with a thing follows from its type (ADR 0059 decision 12, robotelos/robotelos#981). A capability that cancels a table
// says that it ends a reservation. It names no other capability: a table that any capability of the same source made can be cancelled by it.
// The planner's model only says that something is to be ended. Which thing is meant is a question of its own (refer.go), and the engine puts
// the identifier in.

// Ending says that an ACTION puts an end to a thing: a cancellation. The owner of the capability declares it.
type Ending struct {
	// Type is the type of the things that it ends (Thing.Type).
	Type string `json:"type"`
	// Input is the input that the provider takes the identifier of the thing in. It is no input of the capability's schema, so the model
	// never sees or writes it.
	Input string `json:"input"`
}

func checkEnds(d CapabilityDef) error {
	props, _ := d.InputSchema["properties"].(map[string]any)
	switch {
	case d.Kind != KindAction:
		return errors.New("only an ACTION ends a thing")
	case d.Makes != nil:
		return errors.New("a capability either makes a thing or ends one")
	case !thingType.MatchString(d.Ends.Type):
		return fmt.Errorf("the type %q of the thing it ends must be a lowercase word", d.Ends.Type)
	case d.Ends.Input == "":
		return errors.New("a capability that ends a thing names the input that its identifier goes into")
	case d.Approval != AskAlways:
		return errors.New("a capability that ends a thing requires the person's approval: the question shows which thing was understood")
	case len(props) > 0:
		return errors.New("a capability that ends a thing has no other input: the question to the person would not show it")
	}
	return nil
}

// checkEndings holds a registry to things that one of its capabilities makes: a type that nothing makes is a slip of the pen.
func checkEndings(byID map[string]CapabilityDef) error {
	made := map[string]bool{}
	for _, d := range byID {
		if d.Makes != nil {
			made[d.Makes.Type] = true
		}
	}
	for id, d := range byID {
		if d.Ends != nil && !made[d.Ends.Type] {
			return fmt.Errorf("taskplanner: capability %q ends a %q, which no capability of the registry makes", id, d.Ends.Type)
		}
	}
	return nil
}

// Enders lists the capabilities of a catalog that end a thing of the type, in the order of the catalog.
func Enders(cat Catalog, thing string) []CapabilityDef {
	return slices.DeleteFunc(slices.Clone(cat.List()), func(d CapabilityDef) bool { return d.Ends == nil || d.Ends.Type != thing })
}

// Makers lists the capabilities of a catalog that make a thing of the type, in the order of the catalog.
func Makers(cat Catalog, thing string) []CapabilityDef {
	return slices.DeleteFunc(slices.Clone(cat.List()), func(d CapabilityDef) bool { return d.Makes == nil || d.Makes.Type != thing })
}

// withoutNamedThing takes out what a model wrote into the input of a step that ends a thing. The input has no field, and an identifier that
// the model made up must neither be sent nor cost another planning call.
func withoutNamedThing(p *PlanAnswer, cat Catalog) {
	if p == nil || cat == nil {
		return
	}
	for i := range p.Steps {
		if def, ok := cat.Lookup(p.Steps[i].Capability); ok && def.Ends != nil {
			p.Steps[i].Input, p.Steps[i].Provenance = json.RawMessage(`{}`), nil
		}
	}
}

// proposalWithoutNamedThing is withoutNamedThing for a proposal. It returns a copy and leaves p as it was.
func proposalWithoutNamedThing(p Proposal, cat Catalog) Proposal {
	if cat == nil {
		return p
	}
	p.Steps = slices.Clone(p.Steps)
	for i, s := range p.Steps {
		if def, ok := cat.Lookup(s.Capability); ok && def.Ends != nil {
			p.Steps[i].Input = json.RawMessage(`{}`)
		}
	}
	return p
}

// WithEndings marks a plan for what its steps end, and computes its digest again. before is the plan that is revised, none for a first one,
// kept are its steps that took effect, and change is what the person said now, empty when nobody said anything.
//
// A step that ends a thing carries the words that changed the plan (Step.Said), which may name another thing than the request did: with other
// words it is another step, so a question that was open is asked again. A step that makes a thing of a type that the plan also ends
// (Step.Instead) waits for the person's yes. That is what a model may write for "move the table" when no capability can move one, and
// nothing is booked instead unless the person wants it.
func (p Plan) WithEndings(cat Catalog, before *Plan, kept []string, change string) (Plan, error) {
	out := p
	out.Steps = slices.Clone(p.Steps)
	ended := map[string]bool{}
	for i, s := range out.Steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok || def.Ends == nil {
			continue
		}
		ended[def.Ends.Type] = true
		said := ""
		if before != nil {
			for _, b := range before.Steps {
				if b.Key == s.Key && b.Capability == s.Capability {
					said = b.Said
				}
			}
		}
		if change != "" && !slices.Contains(kept, s.Key) {
			said = strings.TrimSpace(RequestWithAnswers(said, []string{change}))
		}
		out.Steps[i].Said = said
	}
	if len(ended) == 0 {
		return p, nil
	}
	for i, s := range out.Steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok || def.Makes == nil || !ended[def.Makes.Type] {
			continue
		}
		if slices.Contains(kept, s.Key) {
			out.Steps[i].Instead = before != nil && slices.ContainsFunc(before.Steps, func(b Step) bool { return b.Key == s.Key && b.Instead })
			continue
		}
		out.Steps[i].Instead, out.Steps[i].Confirm = true, s.Confirm || !s.Approval
	}
	var err error
	if out.Digest, err = digest(out); err != nil {
		return Plan{}, fmt.Errorf("taskplanner: digest of the plan with what it ends: %w", err)
	}
	return out, nil
}

// WithBeside marks the steps of a plan that the person changed which would make a second thing beside one that stays, and computes its
// digest again (robotelos/robotelos#1010). kept are the steps that took effect before the change, sent all that were sent before it, also
// those that did nothing: they are not sent again. A step that was not sent and makes a thing of a type that a kept step made waits for the person's yes (Step.Beside names the kept steps), unless the plan ends a thing of that type: then
// the step is made in its place, and WithEndings marked it (Step.Instead). What only tells the person something (AskNever), a second
// reminder, is not asked about.
func (p Plan) WithBeside(cat Catalog, kept, sent []string) (Plan, error) {
	made := map[string][]string{} // the kept steps that made a thing, by its type
	ended := map[string]bool{}
	for _, s := range p.Steps {
		def, ok := cat.Lookup(s.Capability)
		switch {
		case !ok:
		case def.Ends != nil:
			ended[def.Ends.Type] = true
		case def.Makes != nil && slices.Contains(kept, s.Key):
			made[def.Makes.Type] = append(made[def.Makes.Type], s.Key)
		}
	}
	out, changed := p, false
	out.Steps = slices.Clone(p.Steps)
	for i, s := range out.Steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok || def.Makes == nil || def.Approval == AskNever || slices.Contains(kept, s.Key) || slices.Contains(sent, s.Key) || ended[def.Makes.Type] ||
			len(made[def.Makes.Type]) == 0 {
			continue
		}
		out.Steps[i].Beside, out.Steps[i].Confirm = slices.Clone(made[def.Makes.Type]), s.Confirm || !s.Approval
		changed = true
	}
	if !changed {
		return p, nil
	}
	var err error
	if out.Digest, err = digest(out); err != nil {
		return Plan{}, fmt.Errorf("taskplanner: digest of the plan with what stays beside its steps: %w", err)
	}
	return out, nil
}
