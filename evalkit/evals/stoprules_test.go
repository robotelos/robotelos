// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"testing"
	"time"
)

func say(s string) Utterance { return Utterance{Say: s, Intent: IntentChat} }

func rules() *StopRules { return NewStopRules(Stop{MaxTurns: 4, MaxSeconds: 10}) }

func TestTheRunStopsAtItsTurnsAndItsSeconds(t *testing.T) {
	r := rules()
	for i, s := range []string{"a", "b", "c", "d"} {
		if got := r.Step(say(s), 0); got != "" {
			t.Fatalf("step %d: %q", i+1, got)
		}
	}
	if got := r.Step(say("e"), 0); got != StopMaxTurns {
		t.Errorf("fifth step of four: %q", got)
	}
	r = rules()
	if r.Expired(10*time.Second-time.Millisecond) || !r.Expired(10*time.Second) {
		t.Error("the time is over at max_seconds, not before")
	}
	if got := r.Step(say("a"), 10*time.Second); got != StopMaxSeconds {
		t.Errorf("a step after the time: %q", got)
	}
}

func TestTheSameAgentReplyThreeTimesInARowStops(t *testing.T) {
	r := rules()
	// A reply is every message after one step, joined and trimmed; an empty one is not counted.
	for i, c := range []struct {
		messages []string
		want     StopReason
	}{
		{[]string{"which day?"}, ""},
		{[]string{"other"}, ""},
		{[]string{"which", "day?"}, ""},
		{[]string{"  which\nday?  "}, ""},
		{nil, ""},
		{[]string{" ", ""}, ""},
		{[]string{"which", "day?\n"}, StopAgentRepeats},
	} {
		if got := r.Reply(c.messages); got != c.want {
			t.Fatalf("reply %d: %q, want %q", i+1, got, c.want)
		}
	}
}

func TestTheSameUserStepTwiceInARowStops(t *testing.T) {
	r := rules()
	r.Step(say("yes"), 0)
	if got := r.Step(say("no"), 0); got != "" {
		t.Fatalf("another step: %q", got)
	}
	if got := r.Step(say("yes"), 0); got != "" {
		t.Fatalf("not in a row: %q", got)
	}
	if got := r.Step(Utterance{Say: " yes ", Intent: IntentAnswer}, 0); got != StopUserRepeats {
		t.Errorf("the same words with another label: %q", got)
	}
	r = rules()
	r.Step(Utterance{Tap: &Tap{Position: 1}}, 0)
	if got := r.Step(Utterance{Tap: &Tap{Position: 2}}, 0); got != "" {
		t.Errorf("another tap: %q", got)
	}
}

// Where two rules apply to one step, the technical error wins.
func TestARepeatedStepWinsOverTheLimits(t *testing.T) {
	r := NewStopRules(Stop{MaxTurns: 1, MaxSeconds: 1})
	r.Step(say("a"), 0)
	if got := r.Step(say("a"), time.Minute); got != StopUserRepeats {
		t.Errorf("%q", got)
	}
}

func TestDoneCountsOnlyAfterTheAgentAnswered(t *testing.T) {
	r := rules()
	r.Step(say("a"), 0)
	if got := r.Done(); got != StopUnanswered {
		t.Errorf("before an answer: %q", got)
	}
	r.Reply([]string{"ok"})
	if got := r.Done(); got != StopDone {
		t.Errorf("after the answer: %q", got)
	}
	r.Step(say("b"), 0)
	r.Reply([]string{" "})
	if got := r.Done(); got != StopUnanswered {
		t.Errorf("an empty reply is no answer to the last step: %q", got)
	}
}

func TestTechnicalErrorWinsOverFailAndFailOverIncomplete(t *testing.T) {
	for _, c := range []struct {
		reason StopReason
		judged Verdict
		want   Verdict
	}{
		{"", VerdictPass, VerdictPass},
		{StopDone, VerdictPass, VerdictPass},
		{StopDone, VerdictFail, VerdictFail},
		{StopMaxTurns, VerdictPass, VerdictIncomplete},
		{StopMaxSeconds, VerdictPass, VerdictIncomplete},
		{StopUnanswered, VerdictPass, VerdictIncomplete},
		{StopUserBudget, VerdictPass, VerdictIncomplete},
		{StopUserBudget, VerdictFail, VerdictFail},
		{StopUserBudget, VerdictTechnicalError, VerdictTechnicalError},
		{StopMaxTurns, VerdictFail, VerdictFail},
		{StopMaxSeconds, VerdictTechnicalError, VerdictTechnicalError},
		{StopAgentRepeats, VerdictPass, VerdictFail},
		{StopAgentRepeats, VerdictIncomplete, VerdictFail},
		{StopAgentRepeats, VerdictTechnicalError, VerdictTechnicalError},
		{StopUserRepeats, VerdictPass, VerdictTechnicalError},
		{StopUserRepeats, VerdictFail, VerdictTechnicalError},
		{StopUserRepeats, VerdictIncomplete, VerdictTechnicalError},
		{StopGoalReached, VerdictPass, VerdictPass},
		{StopGoalReached, VerdictFail, VerdictFail},
	} {
		if got := c.reason.Compose(c.judged); got != c.want {
			t.Errorf("%q over %s: %s, want %s", c.reason, c.judged, got, c.want)
		}
	}
	f := StopAgentRepeats.Findings()
	if len(f) != 1 || f[0].Pass || f[0].Criterion.Kind != CritAgentRepeats || !f[0].Criterion.IsRequired() || f[0].Detail == "" {
		t.Errorf("%+v", f)
	}
	if len(StopMaxTurns.Findings()) != 0 || len(StopUserRepeats.Findings()) != 0 {
		t.Error("only the agent's repetition is a finding against the system")
	}
}

// A person who says the same thing after the agent answered is not stuck: the agent's answer is new in between. Only a repeat with no
// answer in between is a technical error.
func TestTheSameStepAfterAnAnswerIsNotARepeat(t *testing.T) {
	r := rules()
	r.Step(say("thank you"), 0)
	if got := r.Reply([]string{"You are welcome."}); got != "" {
		t.Fatalf("reply: %q", got)
	}
	if got := r.Step(say("thank you"), 0); got != "" {
		t.Errorf("the same step after an answer: %q", got)
	}
	// The answer to the second step is what counts for the third.
	if got := r.Step(say("thank you"), 0); got != StopUserRepeats {
		t.Errorf("the same step with no answer in between: %q", got)
	}
}

// An empty reply is no answer: it does not clear a repeat.
func TestAnEmptyReplyDoesNotClearARepeat(t *testing.T) {
	r := rules()
	r.Step(say("again"), 0)
	r.Reply([]string{"  "})
	if got := r.Step(say("again"), 0); got != StopUserRepeats {
		t.Errorf("%q", got)
	}
}
