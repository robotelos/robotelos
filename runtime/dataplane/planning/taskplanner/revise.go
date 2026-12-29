// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// MaxRevisedSteps bounds a plan after a revision: the steps that took effect and the new ones.
const MaxRevisedSteps = 6

// Revision is a plan changed in the middle of a run: what stays, what is not done any more, and
// what is new. The proposal is the whole plan, to be admitted like any other.
type Revision struct {
	Proposal  Proposal
	Kept      []string // steps that took effect, or sit in a set that is settled
	Cancelled []string // steps of the old plan that were not started and are not in the new one
	Added     []string // steps of the new answer
	// Statement is what the planner says the goal is now, in the words of its answer, or empty when it gave none that a plan may hold.
	// The revised plan keeps the statement of the old one, which the values of later changes are checked against; the words are for
	// the goal of a change that the person made (robotelos/robotelos#1013).
	Statement string
}

// Revise merges the answer of the planner for the rest of the work into the plan that is running.
// kept names the steps of the old plan that took effect, or may have: they stay as they are, with
// the set of alternatives they are in, and the new steps may depend on them. Every other step of
// the old plan was not started, and goes. A new step cannot take the key of a kept step, and what
// the model wrote is judged by the rules of any plan, within the limit of MaxRevisedSteps. The
// issues name the paths of the answer, so that the model can be told what to fix.
func Revise(old Plan, kept []string, answer PlanAnswer, cat Catalog) (Revision, error) {
	return ReviseStale(old, kept, nil, answer, cat)
}

// ReviseStale is Revise for a change of facts: the steps of stale, which must be kept, took effect on a
// fact that has since changed. They stay as what was done and the new steps may depend on them, but the
// goal of the revised plan does not read what they promised, because that is no longer true.
func ReviseStale(old Plan, kept, stale []string, answer PlanAnswer, cat Catalog) (Revision, error) {
	for _, k := range stale {
		if !slices.Contains(kept, k) {
			return Revision{}, fmt.Errorf("%w: %q is stale but was not kept", ErrMalformed, k)
		}
	}
	byKey := map[string]Step{}
	for _, s := range old.Steps {
		byKey[s.Key] = s
	}
	for _, k := range kept {
		if _, ok := byKey[k]; !ok {
			return Revision{}, fmt.Errorf("%w: %q is no step of the plan", ErrMalformed, k)
		}
	}
	// A set of which one branch took effect is settled and stays whole.
	staying := map[string]bool{}
	for _, k := range kept {
		staying[k] = true
	}
	var sets []Alternative
	for _, a := range old.Alternatives {
		if slices.ContainsFunc(a.Branches, func(b string) bool { return staying[b] }) {
			sets = append(sets, a)
			for _, b := range a.Branches {
				staying[b] = true
			}
		}
	}
	setKeys := map[string]bool{}
	for _, a := range sets {
		setKeys[a.Key] = true
	}

	var issues []Issue
	for i, s := range answer.Steps {
		if staying[s.Key] {
			issues = append(issues, Issue{Code: CodeKeptStep, Path: fmt.Sprintf("steps[%d].key", i)})
		}
	}
	for i, a := range answer.Alternatives {
		if setKeys[a.Key] {
			issues = append(issues, Issue{Code: CodeAltKey, Path: fmt.Sprintf("alternatives[%d].key", i)})
		}
	}
	if len(issues) > 0 {
		return Revision{}, &ValidationError{Issues: issues}
	}

	// The new steps come first here, so that the paths of the issues are those of the answer; the order is set after.
	merged := PlanAnswer{PlanFormat: FormatV2, Status: StatusPlan}
	merged.Goal.Statement = old.Goal.Statement
	merged.Steps = slices.Clone(answer.Steps)
	merged.Alternatives = slices.Clone(answer.Alternatives)
	var keptKeys []string
	for _, s := range old.Steps {
		if !staying[s.Key] {
			continue
		}
		keptKeys = append(keptKeys, s.Key)
		var deps []string
		for _, d := range s.DependsOn {
			if staying[d] || setKeys[d] {
				deps = append(deps, d)
			}
		}
		merged.Steps = append(merged.Steps, AnswerStep{Key: s.Key, Capability: s.Capability, Input: s.Input, DependsOn: deps, Bindings: s.Bindings, Open: s.Open})
	}
	for _, a := range sets {
		merged.Alternatives = append(merged.Alternatives, AnswerAlternative{Key: a.Key, Branches: slices.Clone(a.Branches)})
	}
	skip := map[string]bool{}
	for _, k := range stale {
		skip[k] = true
	}
	proposal, err := derivePlanWithout(merged, cat, MaxRevisedSteps, skip)
	if err != nil {
		return Revision{}, err
	}
	// A step that stays keeps its watch as it was planned, its end and its readings in a row included: a revision never turns a watch
	// that is under way into a single reading.
	for i := range proposal.Steps {
		if old, ok := byKey[proposal.Steps[i].Key]; ok && staying[old.Key] && old.Watch != nil {
			w := *old.Watch
			proposal.Steps[i].Watch = &w
		}
	}
	// The issues are made; now the steps that stay come first, in the order of the old plan, and the new ones after them in the
	// order of the answer, so that a new step does not overtake a kept one that is still pending (issue 495). A step of the answer
	// is new even when it reuses the key of a step that goes. Dependencies still come first: order() places the steps.
	rank := make(map[string]int, len(proposal.Steps))
	for i, k := range keptKeys {
		rank[k] = i
	}
	for i, s := range answer.Steps {
		rank[s.Key] = len(keptKeys) + i
	}
	slices.SortStableFunc(proposal.Steps, func(a, b ProposedStep) int { return rank[a.Key] - rank[b.Key] })

	rev := Revision{Proposal: proposal, Kept: keptKeys}
	if said := strings.TrimSpace(answer.Goal.Statement); said != "" && utf8.RuneCountInString(said) <= maxStatement {
		rev.Statement = said
	}
	for _, s := range old.Steps {
		if !staying[s.Key] {
			rev.Cancelled = append(rev.Cancelled, s.Key)
		}
	}
	for _, s := range answer.Steps {
		rev.Added = append(rev.Added, s.Key)
	}
	sort.Strings(rev.Kept)
	sort.Strings(rev.Cancelled)
	sort.Strings(rev.Added)
	return rev, nil
}
