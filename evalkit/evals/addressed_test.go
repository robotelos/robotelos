// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"errors"
	"strings"
	"testing"
)

// addressedSpec is a call of two people with one line of the other person and one line of the owner that is not for the agent.
func addressedSpec() Spec {
	s := Spec{
		ID: "addressed", Version: 1, UseCase: "u", Goal: "g", Persona: Persona{Name: "Alice"},
		Start: Utterance{Say: "Hey Robo, what time is it?", Intent: IntentQuestion},
		Branches: []Branch{
			{ID: "other", Required: true, When: Condition{AfterAgentMessage: 1}, Then: Utterance{Say: "Did you see the game?", Intent: IntentChat, By: LineByOther, Unaddressed: true}},
			{ID: "owner", Required: true, When: Condition{AfterAgentMessage: 1}, Then: Utterance{Say: "Yes, it was great.", Intent: IntentChat, Unaddressed: true}},
		},
		Success: []Criterion{{Kind: CritUserMessages, N: 1}},
		Stop:    Stop{MaxTurns: 4, MaxSeconds: 120},
		Call:    &SharedCall{Other: CallPerson{Name: "Bob"}, Notice: "The assistant joins."},
	}
	return s
}

func TestAnAddressedSpecIsValid(t *testing.T) {
	if err := addressedSpec().Validate(); err != nil {
		t.Fatal(err)
	}
}

// The other person's line and a line not for the agent belong to something said on a call; the second only to a branch.
func TestTheSpeakerAndTheUnaddressedLineAreValidatedWhereTheyCanBeRun(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Spec)
		want   string
	}{
		"by other without a call": {func(s *Spec) { s.Call = nil; s.Branches[1].Then.Unaddressed = false }, "call"},
		"unaddressed without a call": {func(s *Spec) {
			s.Call = nil
			s.Branches[0].Then.By, s.Branches[0].Then.Unaddressed = "", false
		}, "call"},
		"by other typed":             {func(s *Spec) { s.Branches[0].Then = Utterance{Type: "x", Intent: IntentChat, By: LineByOther} }, "say"},
		"by other pausing":           {func(s *Spec) { s.Branches[0].Then = Utterance{PauseMS: 10, By: LineByOther} }, "say"},
		"by an unknown speaker":      {func(s *Spec) { s.Branches[0].Then.By = "bob" }, "other"},
		"by user spelled out":        {func(s *Spec) { s.Branches[0].Then.By = LineByUser }, "other"},
		"unaddressed typed":          {func(s *Spec) { s.Branches[1].Then = Utterance{Type: "x", Intent: IntentChat, Unaddressed: true} }, "say"},
		"unaddressed at the start":   {func(s *Spec) { s.Start.Unaddressed = true }, "branch"},
		"unaddressed over the agent": {func(s *Spec) { s.Branches[1].Then.Over = &TalkOver{AfterMS: 100} }, "over"},
		"by other over the agent":    {func(s *Spec) { s.Branches[0].Then.Over = &TalkOver{AfterMS: 100} }, "over"},
	} {
		t.Run(name, func(t *testing.T) {
			s := addressedSpec()
			tc.change(&s)
			err := s.Validate()
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one that names %q", err, tc.want)
			}
		})
	}
}

func TestTheOtherPersonMaySpeakTheStart(t *testing.T) {
	s := addressedSpec()
	s.Start.By = LineByOther
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestALineIsIgnoredWhenTheOtherPersonSaysItOrItIsNotForTheAgent(t *testing.T) {
	for _, tc := range []struct {
		u    Utterance
		want bool
	}{
		{Utterance{Say: "x"}, false},
		{Utterance{Say: "x", By: LineByOther}, true},
		{Utterance{Say: "x", Unaddressed: true}, true},
	} {
		if got := tc.u.Ignored(); got != tc.want {
			t.Errorf("%+v: ignored %t, want %t", tc.u, got, tc.want)
		}
	}
	if !addressedSpec().HasIgnoredLines() {
		t.Error("the spec has ignored lines")
	}
	s := addressedSpec()
	s.Branches = nil
	if s.HasIgnoredLines() {
		t.Error("a spec without them has some")
	}
}

func TestUserMessagesCountsExactlyAndIsNotJudgedWithoutACount(t *testing.T) {
	two := 2
	c := Criterion{Kind: CritUserMessages, N: 2}
	if c.Positive() {
		t.Error("a count of the user's messages is passed by a silent agent: it is not positive")
	}
	for _, tc := range []struct {
		facts *Facts
		pass  bool
	}{
		{&Facts{UserMessages: &two}, true},
		{&Facts{UserMessages: new(3)}, false},
		{&Facts{UserMessages: new(1)}, false},
		{&Facts{}, false},
		{nil, false},
	} {
		fs := Evaluate(Spec{Success: []Criterion{c}}, Result{Facts: tc.facts})
		if len(fs) != 1 || fs[0].Pass != tc.pass || (!tc.pass && fs[0].Detail == "") {
			t.Errorf("facts %+v: findings %+v, want pass %t", tc.facts, fs, tc.pass)
		}
	}
	s := addressedSpec()
	s.Success = []Criterion{{Kind: CritUserMessages, N: -1}}
	if err := s.Validate(); !errors.Is(err, ErrInvalid) {
		t.Errorf("a negative count: %v", err)
	}
}
