// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package capabilitycontract holds the provider-neutral contracts of the product capabilities that a release may carry out
// with an MCP tool (ADR 0058, robotelos/robotelos#954): what goes in, what comes out, and whether the capability reads or
// writes. The control plane validates a release against them and must not import the data plane, where the planner's
// catalog is (runtime/dataplane/capabilities); a test there keeps the two the same.
package capabilitycontract

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Kind says whether a capability only reads or has an effect.
type Kind string

// The kinds of a contract. They are also the words an owner declares the access of a tool with.
const (
	Read  Kind = "read"
	Write Kind = "write"
)

// Input is a field a capability takes of the tool that carries it out. A required one must be mapped to a field of the tool.
type Input struct {
	Name     string
	Required bool
}

// Output is a field a capability gives. A field of the elements of a list is written with a dot: busy.start.
type Output struct {
	Name     string
	Optional bool
	// Derived marks a field Robotelos computes itself; an owner cannot map it to a tool field.
	Derived bool
}

// Contract is one capability.
type Contract struct {
	ID      string
	Version string
	Kind    Kind
	// Inputs are the fields of the tool call; PlannerInputs are what the planner gives, from which Robotelos derives them.
	Inputs        []Input
	PlannerInputs []string
	Outputs       []Output
}

// HasInput says whether the contract takes a field of this name.
func (c Contract) HasInput(name string) bool {
	return slices.ContainsFunc(c.Inputs, func(f Input) bool { return f.Name == name })
}

// HasOutput says whether the contract gives a field of this name.
func (c Contract) HasOutput(name string) bool {
	return slices.ContainsFunc(c.Outputs, func(f Output) bool { return f.Name == name })
}

// All returns the contracts, as a copy the caller may change.
func All() []Contract {
	return []Contract{{
		ID: "calendar.busy", Version: "1", Kind: Read,
		Inputs:        []Input{{Name: "from", Required: true}, {Name: "to", Required: true}},
		PlannerInputs: []string{"on"},
		Outputs:       []Output{{Name: "busy"}, {Name: "busy.start"}, {Name: "busy.end"}, {Name: "day", Derived: true}},
	}}
}

// Lookup returns the contract of a capability.
func Lookup(id string) (Contract, bool) {
	for _, c := range All() {
		if c.ID == id {
			return c, true
		}
	}
	return Contract{}, false
}

// CheckMapping checks the mappings of an owner against the contract alone, without the schema of the tool: every
// required input is mapped, none twice to one tool field; a derived output is not mapped, every other one that is not
// optional is, none twice to one tool field; and a field of the elements of a list is a path under the field of the list.
// A tool field has no empty segment: no leading, trailing or doubled dot ("events." and "events..begin" are refused),
// for inputs and outputs alike. Inputs are flat names of tool arguments, not paths; the rule only keeps a stray dot out.
// The control plane checks the same at release and the data plane when it takes up the pin.
func (c Contract) CheckMapping(input, output map[string]string) error {
	for _, f := range c.Inputs {
		if f.Required && input[f.Name] == "" {
			return fmt.Errorf("the input %q is required and has no tool field", f.Name)
		}
	}
	targets := map[string]string{}
	for _, ours := range slices.Sorted(maps.Keys(input)) {
		if !c.HasInput(ours) {
			return fmt.Errorf("it has no input %q", ours)
		}
		if input[ours] == "" {
			return fmt.Errorf("the input %q has no tool field", ours)
		}
		if hasEmptySegment(input[ours]) {
			return fmt.Errorf("the tool field %q of the input %q has an empty segment", input[ours], ours)
		}
		if other, dup := targets[input[ours]]; dup {
			return fmt.Errorf("the inputs %q and %q are mapped to the same tool field %q", other, ours, input[ours])
		}
		targets[input[ours]] = ours
	}
	for _, f := range c.Outputs {
		if f.Derived || f.Optional {
			continue
		}
		if output[f.Name] == "" {
			return fmt.Errorf("the output %q is not mapped to a tool field", f.Name)
		}
	}
	targets = map[string]string{}
	for _, ours := range slices.Sorted(maps.Keys(output)) {
		theirs := output[ours]
		at := slices.IndexFunc(c.Outputs, func(f Output) bool { return f.Name == ours })
		if at < 0 {
			return fmt.Errorf("it has no output %q", ours)
		}
		if c.Outputs[at].Derived {
			return fmt.Errorf("the output %q is derived by Robotelos and is not mapped to a tool field", ours)
		}
		if theirs == "" {
			return fmt.Errorf("the output %q has no tool field", ours)
		}
		if hasEmptySegment(theirs) {
			return fmt.Errorf("the tool field %q of the output %q has an empty segment", theirs, ours)
		}
		if parent, _, dotted := strings.Cut(ours, "."); dotted {
			if !strings.HasPrefix(theirs, output[parent]+".") || output[parent] == "" {
				return fmt.Errorf("the output %q must map to a path under the tool field %q of %q", ours, output[parent], parent)
			}
		}
		if other, dup := targets[theirs]; dup {
			return fmt.Errorf("the outputs %q and %q are mapped to the same tool field %q", other, ours, theirs)
		}
		targets[theirs] = ours
	}
	return nil
}

// hasEmptySegment reports whether a dotted tool field has a leading, trailing or doubled dot.
func hasEmptySegment(field string) bool {
	return slices.Contains(strings.Split(field, "."), "")
}
