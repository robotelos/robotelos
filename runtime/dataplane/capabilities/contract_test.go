// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/domain/capabilitycontract"
)

// The contract the control plane validates a release against is the registry entry the planner uses. When one changes
// and not the other, a release would be checked against a contract that no run has (ADR 0058 decision 1).
func TestContractsMatchTheRegistry(t *testing.T) {
	reg := capabilities.Registry()
	for _, c := range capabilitycontract.All() {
		def, ok := reg.Lookup(c.ID)
		if !ok {
			t.Errorf("%s: the registry has no such capability", c.ID)
			continue
		}
		if def.Version != c.Version {
			t.Errorf("%s: version %q, the registry has %q", c.ID, c.Version, def.Version)
		}
		if read := def.Kind == taskplanner.KindQuery; read != (c.Kind == capabilitycontract.Read) {
			t.Errorf("%s: kind %q, the registry has %q", c.ID, c.Kind, def.Kind)
		}
		required, _ := def.InputSchema["required"].([]any)
		properties, _ := def.InputSchema["properties"].(map[string]any)
		// The planner's inputs are what the registry states; the tool-facing Inputs of the contract are another set.
		var planner []string
		for name := range properties {
			planner = append(planner, name)
			if !slices.Contains(required, any(name)) {
				t.Errorf("%s: planner input %q is optional, the contract lists only required ones", c.ID, name)
			}
		}
		slices.Sort(planner)
		wantPlanner := slices.Sorted(slices.Values(c.PlannerInputs))
		if !slices.Equal(planner, wantPlanner) {
			t.Errorf("%s: planner inputs %v, the registry has %v", c.ID, wantPlanner, planner)
		}
		var want []string
		optional := map[string]bool{}
		for _, name := range def.Outputs {
			want = append(want, name)
			optional[name] = slices.Contains(def.OptionalOutputs, name)
			if span, ok := def.Spans[name]; ok {
				for _, field := range []string{span.Start, span.End} {
					want = append(want, name+"."+field)
					optional[name+"."+field] = optional[name]
				}
			}
		}
		var got []string
		for _, out := range c.Outputs {
			got = append(got, out.Name)
			if out.Optional != optional[out.Name] {
				t.Errorf("%s: output %s optional = %v, the registry says %v", c.ID, out.Name, out.Optional, optional[out.Name])
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: outputs %v, the registry has %v", c.ID, got, want)
		}
	}
}
