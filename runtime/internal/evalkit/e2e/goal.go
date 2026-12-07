// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"fmt"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// goalCheck reads the goal of a spec with end on_goal in the middle of a run. The goal holds when every expected effect
// holds against the record before the run (the comparison of the final grading, without its settle time) and every
// required state_equals criterion that applies to the profile holds. Expected drafts and judged criteria are not part
// of it. It is not the spec's goal text.
type goalCheck struct {
	spec         evals.Spec
	target       Target
	profile      string
	conversation string
	before       map[string]bool // the provider's record before the run
	state        []evals.Criterion
}

// newGoalCheck returns the check of a spec, or nil when the spec runs to its limits.
func newGoalCheck(s evals.Spec, t Target, profile, conversation string, before map[string]bool) *goalCheck {
	if s.End != evals.EndOnGoal {
		return nil
	}
	g := &goalCheck{spec: s, target: t, profile: profile, conversation: conversation, before: before}
	for _, c := range s.GoalCriteria() {
		if c.AppliesTo(profile) {
			g.state = append(g.state, c)
		}
	}
	return g
}

// holds reads the provider and the inspection now. A spec with nothing to read holds never.
func (g *goalCheck) holds(ctx context.Context) (bool, error) {
	if len(g.spec.ExpectedEffects) == 0 && len(g.state) == 0 {
		return false, nil
	}
	if len(g.spec.ExpectedEffects) > 0 {
		effects, err := fetchEffects(ctx, g.target.EffectURL)
		if err != nil {
			return false, fmt.Errorf("read provider effects for the goal: %w", err)
		}
		var owned []providerEffect
		for _, e := range effects {
			if ownedBy(e, g.conversation, g.before) {
				owned = append(owned, e)
			}
		}
		for _, f := range checkEffects(g.spec.ExpectedEffects, owned, g.before, g.conversation) {
			if !f.Pass {
				return false, nil
			}
		}
	}
	if len(g.state) == 0 {
		return true, nil
	}
	counts, err := fetchState(ctx, g.target.InspectURL, g.target.Token, g.conversation)
	if err != nil {
		return false, fmt.Errorf("read the state for the goal: %w", err)
	}
	for _, c := range g.state {
		if got, ok := counts[c.Key]; !ok || got != c.Value {
			return false, nil
		}
	}
	return true, nil
}

// goalWatch is the memory of the run about its goal: the goal ends the run at the answer after the one that first showed it.
type goalWatch struct{ seen bool }

// after takes the agent's reply of a turn and says whether the run ends now. holds reads the goal. A goal that held at
// an earlier reply must hold again at a later reply with text; the reply that first showed the goal never ends the run.
func (w *goalWatch) after(reply []string, holds func() (bool, error)) (bool, error) {
	answered := strings.TrimSpace(strings.Join(reply, " ")) != ""
	if !answered { // an empty reply neither shows the goal nor ends the run
		return false, nil
	}
	ok, err := holds()
	if err != nil {
		return false, err
	}
	switch {
	case w.seen && ok:
		return true, nil
	case w.seen:
		w.seen = false
	default:
		w.seen = ok
	}
	return false, nil
}
