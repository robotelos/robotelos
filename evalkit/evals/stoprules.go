// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// StopReason is why a conversation with a simulated user ended.
type StopReason string

// The reasons.
const (
	StopDone         StopReason = "done"
	StopUnanswered   StopReason = "done_unanswered"
	StopMaxTurns     StopReason = "max_turns"
	StopMaxSeconds   StopReason = "max_seconds"
	StopAgentRepeats StopReason = "agent_repeats"
	StopUserRepeats  StopReason = "user_repeats"
	StopUserBudget   StopReason = "user_budget"
	// StopGoalReached ends a spec with end on_goal: its goal held and the agent answered again.
	StopGoalReached StopReason = "goal_reached"
)

// ErrUserBudget is what a SimulatedUser returns when its budget for the trial is used up: the run
// stops as StopUserBudget and what happened until then is graded.
var ErrUserBudget = errors.New("the budget of the simulated user is used up")

// CritAgentRepeats is the code of the finding for an agent that repeats itself.
const CritAgentRepeats = "agent_repeats_itself"

// maxSameReplies is how often in a row the agent may give the same reply before the run stops.
const maxSameReplies = 3

// StopRules is the state of the stop rules of one run. It reads no clock: the caller says how long
// the run has taken. An empty reason means that the run goes on.
type StopRules struct {
	maxTurns, turns int
	maxDuration     time.Duration
	lastStep        string
	lastReply       string
	sameReplies     int
	answered        bool // the agent answered the last step
}

// NewStopRules returns the rules of a run with the spec's stop conditions.
func NewStopRules(s Stop) *StopRules {
	return &StopRules{maxTurns: s.MaxTurns, maxDuration: time.Duration(s.MaxSeconds) * time.Second}
}

// Step judges a step of the user before it is carried out. A step repeated with no answer of the agent in between wins over the limits,
// because a technical error wins over an incomplete run.
func (r *StopRules) Step(u Utterance, elapsed time.Duration) StopReason {
	// The label and the entities are not part of what the person does.
	u.Intent, u.Entities = "", nil
	u.Say, u.Type = strings.TrimSpace(u.Say), strings.TrimSpace(u.Type)
	raw, _ := json.Marshal(u) // a step is plain data
	switch {
	case string(raw) == r.lastStep && !r.answered: // the same step after an answer is a reply to a new message, not a loop
		return StopUserRepeats
	case r.turns >= r.maxTurns:
		return StopMaxTurns
	case r.Expired(elapsed):
		return StopMaxSeconds
	}
	r.turns++
	r.lastStep, r.answered = string(raw), false
	return ""
}

// Reply takes the agent's messages after the last step; together they are one reply. An empty reply
// is not counted: it neither adds to a repetition nor ends one.
func (r *StopRules) Reply(messages []string) StopReason {
	reply := strings.TrimSpace(strings.Join(messages, "\n"))
	if reply == "" {
		return ""
	}
	r.answered = true
	if reply != r.lastReply {
		r.lastReply, r.sameReplies = reply, 0
	}
	r.sameReplies++
	if r.sameReplies >= maxSameReplies {
		return StopAgentRepeats
	}
	return ""
}

// Done judges the user's wish to end: it counts only after the agent answered the last step.
func (r *StopRules) Done() StopReason {
	if !r.answered {
		return StopUnanswered
	}
	return StopDone
}

// Expired says whether the time of the run is over.
func (r *StopRules) Expired(elapsed time.Duration) bool { return elapsed >= r.maxDuration }

// Compose adds why the run stopped to the verdict of what was judged. TECHNICAL_ERROR wins over
// FAIL, and FAIL over INCOMPLETE.
func (s StopReason) Compose(judged Verdict) Verdict {
	switch {
	case s == StopUserRepeats || judged == VerdictTechnicalError:
		return VerdictTechnicalError
	case s == StopAgentRepeats || judged == VerdictFail:
		return VerdictFail
	case s == StopMaxTurns || s == StopMaxSeconds || s == StopUnanswered || s == StopUserBudget:
		return VerdictIncomplete
	}
	return judged
}

// Findings are what the stop itself says against the system.
func (s StopReason) Findings() []Finding {
	if s != StopAgentRepeats {
		return nil
	}
	return []Finding{{
		Criterion: Criterion{Kind: CritAgentRepeats, N: maxSameReplies},
		Detail:    "the agent gave the same reply three times in a row",
	}}
}
