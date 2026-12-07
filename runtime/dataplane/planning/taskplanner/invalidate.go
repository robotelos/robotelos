// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"errors"
	"fmt"
	"slices"
)

// ErrUnknownFact is returned for a change that no step of the plan can be affected by: no fact was
// named, or a named fact is produced by no step.
var ErrUnknownFact = errors.New("taskplanner: no step of the plan produces the changed fact")

// Invalidation is what a change of facts puts in question: the steps that produced a changed fact or
// depend on a step that did, and the steps the change does not touch. Both are in the order of the plan.
type Invalidation struct {
	Invalidated []string
	Retained    []string
}

// Invalidate says which steps of the plan a change of facts puts in question. The facts come from a
// trusted source, never from a model: the sets are derived by code alone, so that a change cannot
// widen or narrow them by what it says. A changed fact seeds the steps that produce it; the
// dependencies (dependsOn, which may name a set of alternatives) carry it to everything after them. A
// fact that no step produces refuses the whole change, because the plan cannot be told what it
// affects. The same plan and facts always give the same sets.
func Invalidate(p Plan, facts []string) (Invalidation, error) {
	if len(facts) == 0 {
		return Invalidation{}, fmt.Errorf("%w: nothing changed", ErrUnknownFact)
	}
	bad := map[string]bool{}
	for _, f := range facts {
		seeded := false
		for _, s := range p.Steps {
			if _, ok := s.Produces[f]; ok {
				bad[s.Key] = true
				seeded = true
			}
		}
		if !seeded {
			return Invalidation{}, fmt.Errorf("%w: %q", ErrUnknownFact, f)
		}
	}
	// A set of alternatives is in question when one of its branches is: what waits for the set is too.
	for grew := true; grew; {
		grew = false
		for _, a := range p.Alternatives {
			if !bad[a.Key] && slices.ContainsFunc(a.Branches, func(b string) bool { return bad[b] }) {
				bad[a.Key] = true
				grew = true
			}
		}
		for _, s := range p.Steps {
			if !bad[s.Key] && slices.ContainsFunc(s.DependsOn, func(d string) bool { return bad[d] }) {
				bad[s.Key] = true
				grew = true
			}
		}
	}
	var out Invalidation
	for _, s := range p.Steps {
		if bad[s.Key] {
			out.Invalidated = append(out.Invalidated, s.Key)
		} else {
			out.Retained = append(out.Retained, s.Key)
		}
	}
	return out, nil
}
