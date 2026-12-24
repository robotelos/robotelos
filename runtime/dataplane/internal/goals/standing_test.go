// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"errors"
	"testing"
)

// Every state of a standing goal with every change: what follows, and what is refused.
func TestEveryChangeOfAStandingGoalInEveryState(t *testing.T) {
	active := Standing{Status: StandingActive, MaxRounds: 3, Rounds: 3}
	paused := func(why StandingReason) Standing {
		return Standing{Status: StandingPaused, Reason: why, MaxRounds: 3, Rounds: 3}
	}
	ended := Standing{Status: StandingEnded, Reason: ByHorizon, MaxRounds: 3, Rounds: 3}
	with := func(s Standing, status StandingStatus, why StandingReason, rounds int) Standing {
		s.Status, s.Reason, s.MaxRounds = status, why, rounds
		return s
	}
	pause, end, expire := Standing.Pause, Standing.End, Standing.Expire
	leave := func(s Standing) (Standing, error) { return s.Leave(), nil }
	resume := func(more int) func(Standing) (Standing, error) {
		return func(s Standing) (Standing, error) { return s.Resume(more) }
	}
	slot := func(s Standing) (Standing, error) { next, _, err := s.Decide(SlotFacts{}); return next, err }
	for name, c := range map[string]struct {
		from Standing
		do   func(Standing) (Standing, error)
		want Standing
		err  error
	}{
		"active, pause":            {active, pause, with(active, StandingPaused, ByPerson, 3), nil},
		"active, resume":           {active, resume(5), active, nil},
		"active, end":              {active, end, with(active, StandingEnded, ByPerson, 3), nil},
		"active, time over":        {active, expire, with(active, StandingEnded, ByHorizon, 3), nil},
		"active, slot":             {active, slot, with(active, StandingPaused, ByBudget, 3), nil},
		"by person, pause":         {paused(ByPerson), pause, paused(ByPerson), nil},
		"by failure, pause":        {paused(ByFailure), pause, paused(ByFailure), nil},
		"by budget, pause":         {paused(ByBudget), pause, paused(ByBudget), nil},
		"by person, resume":        {paused(ByPerson), resume(5), active, nil},
		"by failure, resume":       {paused(ByFailure), resume(0), active, nil},
		"by budget, resume":        {paused(ByBudget), resume(0), paused(ByBudget), ErrStandingNeedsMore},
		"by budget, resume with 2": {paused(ByBudget), resume(2), with(active, StandingActive, "", 5), nil},
		"paused, end":              {paused(ByFailure), end, with(active, StandingEnded, ByPerson, 3), nil},
		"active, person left":      {active, leave, with(active, StandingPaused, ByLeaving, 3), nil},
		"paused, person left":      {paused(ByBudget), leave, paused(ByBudget), nil},
		"ended, person left":       {ended, leave, ended, nil},
		"left, resume":             {paused(ByLeaving), resume(0), with(active, StandingActive, "", 3), nil},
		"paused, time over":        {paused(ByPerson), expire, paused(ByPerson), ErrStandingNotActive},
		"paused, slot":             {paused(ByPerson), slot, paused(ByPerson), ErrStandingNotActive},
		"ended, pause":             {ended, pause, ended, ErrStandingEnded},
		"ended, resume":            {ended, resume(5), ended, ErrStandingEnded},
		"ended, end":               {ended, end, ended, ErrStandingEnded},
		"ended, time over":         {ended, expire, ended, ErrStandingNotActive},
		"ended, slot":              {ended, slot, ended, ErrStandingNotActive},
	} {
		if got, err := c.do(c.from); got != c.want || !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: %+v %v, want %+v %v", name, got, err, c.want, c.err)
		}
	}
}

// The rules of a slot in their order: each case leaves out the rule that won the case before it.
func TestTheFirstRuleThatHoldsDecidesASlot(t *testing.T) {
	spent := Standing{Status: StandingActive, MaxRounds: 2, Rounds: 2, Limit: 1}
	left := Standing{Status: StandingActive, MaxRounds: 3, Rounds: 2, Limit: 1}
	all := SlotFacts{Failed: true, Late: true, Recent: 1, Working: true, Full: true}
	without := func(change func(*SlotFacts)) SlotFacts { f := all; change(&f); return f }
	for _, c := range []struct {
		name   string
		s      Standing
		f      SlotFacts
		want   SlotDecision
		status StandingStatus
		why    StandingReason
		rounds int
	}{
		{"failed", spent, all, SlotSkippedFailed, StandingPaused, ByFailure, 2},
		{"late", spent, without(func(f *SlotFacts) { f.Failed = false }), SlotSkippedLate, StandingActive, "", 2},
		{"budget", spent, without(func(f *SlotFacts) { f.Failed, f.Late = false, false }), SlotSkippedBudget, StandingPaused, ByBudget, 2},
		{"limit", left, without(func(f *SlotFacts) { f.Failed, f.Late = false, false }), SlotSkippedLimit, StandingActive, "", 2},
		{"overlap", left, SlotFacts{Working: true, Full: true}, SlotSkippedOverlap, StandingActive, "", 2},
		{"full", left, SlotFacts{Full: true}, SlotSkippedFull, StandingActive, "", 2},
		{"made", left, SlotFacts{}, SlotSpawned, StandingActive, "", 3},
		{"made over a round that works", Standing{Status: StandingActive, Overlapping: true}, SlotFacts{Recent: 9, Working: true}, SlotSpawned, StandingActive, "", 1},
	} {
		next, got, err := c.s.Decide(c.f)
		if err != nil || got != c.want || next.Status != c.status || next.Reason != c.why || next.Rounds != c.rounds {
			t.Errorf("%s: %s %+v %v, want %s %s %q with %d rounds", c.name, got, next, err, c.want, c.status, c.why, c.rounds)
		}
	}
}
