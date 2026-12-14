// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"fmt"
	"slices"
)

// ChainedAlternatives lists the dependencies that look like a choice written as a sequence: an action step that depends on another action
// step of the same capability, or of a capability with a declared purpose (Serves) in common, with no input of the later step bound to an
// output of the earlier one, and neither step a branch of a set of alternatives. Without a set both are sent
// (design-planner-fallback-ordering.md, F3). Code cannot know that the second was not wanted, so it is feedback, never a rewrite, and
// decide gives it back once in a planning and only while a call is left. Read-only steps are never a chain.
//
// written are the steps as the model wrote them, and the paths point into them ("steps[i].dependsOn[j]"); p is the proposal derived from
// them, which has the bindings code derived (ExpandAnswer) and the sets. When only is not nil, only dependencies between two of its steps
// count (the steps a revision adds).
func ChainedAlternatives(written []AnswerStep, p Proposal, cat Catalog, only []string) []Issue {
	inSet := map[string]bool{}
	for _, a := range p.Alternatives {
		for _, b := range a.Branches {
			inSet[b] = true
		}
	}
	derived := map[string]ProposedStep{}
	for _, s := range p.Steps {
		derived[s.Key] = s
	}
	action := func(key string) (CapabilityDef, bool) {
		s, ok := derived[key]
		if !ok || inSet[key] || (only != nil && !slices.Contains(only, key)) {
			return CapabilityDef{}, false
		}
		def, ok := cat.Lookup(s.Capability)
		return def, ok && def.Kind == KindAction
	}
	var issues []Issue
	for i, s := range written {
		later, ok := action(s.Key)
		if !ok {
			continue
		}
		for j, dep := range s.DependsOn {
			earlier, ok := action(dep)
			if !ok || bindsFrom(derived[s.Key], dep) || !alike(later, earlier) {
				continue
			}
			issues = append(issues, Issue{Code: CodeChainedAlternative, Path: fmt.Sprintf("steps[%d].dependsOn[%d]", i, j)})
		}
	}
	return issues
}

// bindsFrom says whether an input of s is an output of the step dep.
func bindsFrom(s ProposedStep, dep string) bool {
	for _, b := range s.Bindings {
		if b.Step == dep {
			return true
		}
	}
	return false
}

// alike says whether two capabilities can stand for each other: the same one, or a purpose in common by the words of the catalog's owner.
func alike(a, b CapabilityDef) bool {
	return a.ID == b.ID || slices.ContainsFunc(a.Serves, func(p string) bool { return slices.Contains(b.Serves, p) })
}
