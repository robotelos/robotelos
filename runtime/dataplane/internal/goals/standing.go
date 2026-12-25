// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"errors"
	"fmt"
)

// StandingStatus is the lifecycle state of a standing goal, one that is kept by a round of work each time it falls due, and not achieved
// once. It is no Goal: each round is a Goal of its own.
//
//	ACTIVE  -> PAUSED  a person, a round that failed, a used-up budget, or the person who set it up left the conversation
//	PAUSED  -> ACTIVE  a person
//	ACTIVE  -> ENDED   a person, or its time is over
//	PAUSED  -> ENDED   a person
//
// ENDED is final.
type StandingStatus string

// The states of a standing goal.
const (
	StandingActive StandingStatus = "ACTIVE"
	StandingPaused StandingStatus = "PAUSED"
	StandingEnded  StandingStatus = "ENDED"
)

// StandingReason says why a standing goal is paused or has ended; an active one has none.
type StandingReason string

// The reasons.
const (
	ByPerson  StandingReason = "person"
	ByFailure StandingReason = "failure" // the round before failed and waits for someone to look at it
	ByBudget  StandingReason = "budget"  // all its rounds are made
	ByHorizon StandingReason = "until"   // its time is over
	ByLeaving StandingReason = "left"    // the person who set it up is no longer in its conversation
)

// Errors a change of a standing goal can return. The words of the first two are for the person.
var (
	ErrStandingEnded     = errors.New("the schedule has ended and cannot be resumed")
	ErrStandingNeedsMore = errors.New("the schedule used up its rounds: say how many more")
	ErrStandingNotActive = errors.New("goals: the standing goal is not active")
)

// SlotDecision is what is decided about one slot, a time or an event for which a round falls due.
type SlotDecision string

// The decisions about a slot.
const (
	SlotSpawned        SlotDecision = "SPAWNED"
	SlotSkippedCatchUp SlotDecision = "SKIPPED_CATCHUP" // a later slot is made instead
	SlotSkippedOverlap SlotDecision = "SKIPPED_OVERLAP" // the round before still works
	SlotSkippedFull    SlotDecision = "SKIPPED_FULL"    // the conversation has as much open work as it may
	SlotSkippedBudget  SlotDecision = "SKIPPED_BUDGET"  // all rounds are made: the goal pauses
	SlotSkippedLate    SlotDecision = "SKIPPED_LATE"    // found later than the catch-up window after its due time
	SlotSkippedFailed  SlotDecision = "SKIPPED_FAILED"  // the round before it failed: the goal pauses instead
	SlotSkippedLimit   SlotDecision = "SKIPPED_LIMIT"   // the goal made as many rounds as its firing limit allows
)

// Standing is the state of a standing goal that its rules are about. It is a value, as Goal is: a command returns the new state, and
// nothing here touches a database or a clock.
type Standing struct {
	Status StandingStatus
	Reason StandingReason
	// MaxRounds is the budget, how many rounds may be made in all; zero sets none. Rounds is how many were made.
	MaxRounds, Rounds int
	// Limit is how many rounds may be made within the period of the firing limit; zero sets none.
	Limit int
	// Overlapping says that a round may be made while the one before it still works.
	Overlapping bool
}

// SlotFacts is what is true when a slot is decided.
type SlotFacts struct {
	Failed  bool // the round before failed and nobody resumed the goal since
	Late    bool // the slot was found after its catch-up window
	Recent  int  // rounds made within the period of the firing limit
	Working bool // a round before still works
	Full    bool // the conversation takes no more work
}

// Decide decides a slot of an active standing goal: whether a round is made, and whether the goal pauses instead. The first rule that
// holds wins, so the order is part of the rule: a failure is told before anything else, and a late slot spends no budget.
func (s Standing) Decide(f SlotFacts) (Standing, SlotDecision, error) {
	if s.Status != StandingActive {
		return s, "", fmt.Errorf("%w: a slot of a goal that is %s is not decided", ErrStandingNotActive, s.Status)
	}
	switch {
	case f.Failed:
		// It does not make round after round that fail the same way unseen.
		s.Status, s.Reason = StandingPaused, ByFailure
		return s, SlotSkippedFailed, nil
	case f.Late:
		return s, SlotSkippedLate, nil
	case s.MaxRounds > 0 && s.Rounds >= s.MaxRounds:
		s.Status, s.Reason = StandingPaused, ByBudget
		return s, SlotSkippedBudget, nil
	case s.Limit > 0 && f.Recent >= s.Limit:
		return s, SlotSkippedLimit, nil
	case f.Working && !s.Overlapping:
		return s, SlotSkippedOverlap, nil
	case f.Full:
		return s, SlotSkippedFull, nil
	}
	s.Rounds++
	return s, SlotSpawned, nil
}

// Expire ends an active standing goal whose time is over. A paused one stays paused: the person who resumes it learns that it is over.
func (s Standing) Expire() (Standing, error) {
	if s.Status != StandingActive {
		return s, fmt.Errorf("%w: a goal that is %s does not run out", ErrStandingNotActive, s.Status)
	}
	s.Status, s.Reason = StandingEnded, ByHorizon
	return s, nil
}

// Pause is the person's pause. A goal that is paused already keeps its reason.
func (s Standing) Pause() (Standing, error) {
	switch s.Status {
	case StandingEnded:
		return s, ErrStandingEnded
	case StandingActive:
		s.Status, s.Reason = StandingPaused, ByPerson
	}
	return s, nil
}

// Leave pauses an active standing goal because the person who set it up is no longer in its conversation. One that is not active stays as it
// is, with its reason: it makes no rounds anyway.
func (s Standing) Leave() Standing {
	if s.Status == StandingActive {
		s.Status, s.Reason = StandingPaused, ByLeaving
	}
	return s
}

// Resume is the person's resume. One that used up its rounds needs more of them; for any other pause more changes nothing, and an active
// goal goes on as it is.
func (s Standing) Resume(more int) (Standing, error) {
	switch s.Status {
	case StandingEnded:
		return s, ErrStandingEnded
	case StandingPaused:
		if s.Reason == ByBudget {
			if more <= 0 {
				return s, ErrStandingNeedsMore
			}
			s.MaxRounds += more
		}
		s.Status, s.Reason = StandingActive, ""
	}
	return s, nil
}

// End is the person's end, for good.
func (s Standing) End() (Standing, error) {
	if s.Status == StandingEnded {
		return s, ErrStandingEnded
	}
	s.Status, s.Reason = StandingEnded, ByPerson
	return s, nil
}
