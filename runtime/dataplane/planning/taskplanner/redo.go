// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// Redo is the part of a plan that does one of its steps again, because the world undid what that step did (ADR 0052 decision 4). It holds the
// step, or the whole set of alternatives that the step is a branch of, so that the person's second choice counts again too, and the lookups
// that its inputs are bound to, which then find what is there now. No other step is in it: what else the plan did still stands.
//
// An input that is bound to a step which is not done again, because it had an effect or watched for something, gets the value that this step
// recorded; made gives it. The steps keep their keys and inputs, and the goal reads only what they promise. What cannot be planned
// against the catalog of today is an error: a capability that is gone, or one whose contract the input no longer meets.
func (p Plan) Redo(step string, made func(b Binding) (json.RawMessage, error), cat Catalog) (Proposal, error) {
	byKey := map[string]Step{}
	for _, s := range p.Steps {
		byKey[s.Key] = s
	}
	if _, ok := byKey[step]; !ok {
		return Proposal{}, fmt.Errorf("%w: %q is no step of the plan", ErrMalformed, step)
	}
	answer := PlanAnswer{PlanFormat: FormatV2, Status: StatusPlan}
	answer.Goal.Statement = p.Goal.Statement
	todo := []string{step}
	for _, a := range p.Alternatives {
		if slices.Contains(a.Branches, step) {
			todo = slices.Clone(a.Branches)
			answer.Alternatives = []AnswerAlternative{{Key: a.Key, Branches: slices.Clone(a.Branches)}}
		}
	}
	bindings, inputs := map[string]map[string]Binding{}, map[string]json.RawMessage{}
	for i := 0; i < len(todo); i++ { // it grows by the lookups it finds
		s := byKey[todo[i]]
		inputs[s.Key] = s.Input
		values := map[string]json.RawMessage{}
		for field, b := range s.Bindings {
			if looksUp(byKey[b.Step], cat) {
				if bindings[s.Key] == nil {
					bindings[s.Key] = map[string]Binding{}
				}
				bindings[s.Key][field] = b
				if !slices.Contains(todo, b.Step) {
					todo = append(todo, b.Step)
				}
				continue
			}
			value, err := made(b)
			if err != nil {
				return Proposal{}, fmt.Errorf("the input %s of %q: %w", field, s.Key, err)
			}
			values[field] = value
		}
		if len(values) == 0 {
			continue // as it was planned, to the byte: the identity of the step holds it
		}
		fields := map[string]json.RawMessage{}
		if err := json.Unmarshal(orEmpty(s.Input), &fields); err != nil {
			return Proposal{}, fmt.Errorf("%w: the input of %q is not an object: %w", ErrMalformed, s.Key, err)
		}
		maps.Copy(fields, values)
		in, err := json.Marshal(fields)
		if err != nil {
			return Proposal{}, fmt.Errorf("%w: encode the input of %q: %w", ErrMalformed, s.Key, err)
		}
		inputs[s.Key] = in
	}
	for _, s := range p.Steps {
		if !slices.Contains(todo, s.Key) {
			continue
		}
		again := AnswerStep{Key: s.Key, Capability: s.Capability, Input: inputs[s.Key], Bindings: bindings[s.Key]}
		for _, d := range s.DependsOn {
			if slices.Contains(todo, d) {
				again.DependsOn = append(again.DependsOn, d)
			}
		}
		answer.Steps = append(answer.Steps, again)
	}
	return DerivePlan(answer, cat)
}

// looksUp says whether the step only reads, once: doing it again changes nothing, and it finds what is there now.
func looksUp(s Step, cat Catalog) bool {
	def, ok := cat.Lookup(s.Capability)
	return ok && def.Kind == KindQuery && s.Watch == nil && s.Handoff == nil
}
