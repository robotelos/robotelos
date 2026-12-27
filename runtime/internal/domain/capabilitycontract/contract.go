// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package capabilitycontract holds the provider-neutral contracts of the product capabilities that a release may carry out
// with an MCP tool (ADR 0058, robotelos/robotelos#954): what goes in, what comes out, and whether the capability reads or
// writes. The control plane validates a release against them and must not import the data plane, where the planner's
// catalog is (runtime/dataplane/capabilities); a test there keeps the two the same.
package capabilitycontract

import "slices"

// Kind says whether a capability only reads or has an effect.
type Kind string

// The kinds of a contract. They are also the words an owner declares the access of a tool with.
const (
	Read  Kind = "read"
	Write Kind = "write"
)

// Input is a field a capability takes. A required one must be mapped to a field of the tool.
type Input struct {
	Name     string
	Required bool
}

// Output is a field a capability gives. A field of the elements of a list is written with a dot: busy.start.
type Output struct {
	Name     string
	Optional bool
}

// Contract is one capability.
type Contract struct {
	ID      string
	Version string
	Kind    Kind
	Inputs  []Input
	Outputs []Output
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
		Inputs:  []Input{{Name: "on", Required: true}},
		Outputs: []Output{{Name: "busy"}, {Name: "busy.start"}, {Name: "busy.end"}, {Name: "day"}},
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
