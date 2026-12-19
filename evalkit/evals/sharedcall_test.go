// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func sharedCallSpec() Spec {
	return Spec{
		ID: "c", Version: 1, UseCase: "u", Goal: "g", Persona: Persona{Name: "Alice"},
		Start:   Utterance{Say: "book a table", Intent: IntentWork},
		Success: []Criterion{{Kind: CritMinAgentMessages, N: 1}}, Stop: Stop{MaxTurns: 2, MaxSeconds: 10},
		Call: &SharedCall{
			Other:  CallPerson{Name: "Bob", TTSVoice: "am_michael"},
			Before: []CallLine{{By: LineByOther, Say: "Hi Alice."}, {By: LineByUser, Say: "Hi Bob."}},
			Notice: "The assistant is joining.",
			After:  []CallLine{{By: LineByUser, Say: "Bye."}},
		},
	}
}

func TestTheCallBlockIsDecodedAndAcceptedUpToItsLimits(t *testing.T) {
	s, err := Decode([]byte(`{"id":"c","version":1,"use_case":"u","goal":"g","persona":{"name":"Alice"},"start":{"say":"hi","intent":"chat"},
		"call":{"other":{"name":"Bob","tts_voice":"am_michael"},"before":[{"by":"other","say":"Hi."}],"notice":"The assistant is joining.","after":[{"by":"user","say":"Bye."}]},
		"success_criteria":[{"kind":"agent_messages_at_least","n":1}],"stop_conditions":{"max_turns":1,"max_seconds":5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c := s.Call; c == nil || c.Other != (CallPerson{Name: "Bob", TTSVoice: "am_michael"}) || c.Notice != "The assistant is joining." ||
		!slices.Equal(c.Before, []CallLine{{By: "other", Say: "Hi."}}) || !slices.Equal(c.After, []CallLine{{By: "user", Say: "Bye."}}) {
		t.Errorf("call = %+v", s.Call)
	}
	line := CallLine{By: LineByUser, Say: "x"}
	for name, change := range map[string]func(*SharedCall){
		"the most lines": func(c *SharedCall) {
			c.Before, c.After = slices.Repeat([]CallLine{line}, 10), slices.Repeat([]CallLine{line}, 4)
		},
		"no lines":      func(c *SharedCall) { c.Before, c.After = nil, nil },
		"default voice": func(c *SharedCall) { c.Other.TTSVoice = "" },
	} {
		s := sharedCallSpec()
		change(s.Call)
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestACallBlockThatCannotBePlayedIsRefused(t *testing.T) {
	line := CallLine{By: LineByUser, Say: "x"}
	step := func(u Utterance) func(*Spec) {
		return func(s *Spec) {
			s.Branches = []Branch{{ID: "b", When: Condition{AfterAgentMessage: 1}, Then: u}}
		}
	}
	for name, tc := range map[string]struct {
		change func(*Spec)
		want   string
	}{
		"no name of the other": {func(s *Spec) { s.Call.Other.Name = " " }, "other.name"},
		"unknown speaker":      {func(s *Spec) { s.Call.Before[1].By = "agent" }, "call.before[1]"},
		"no speaker after":     {func(s *Spec) { s.Call.After[0].By = "" }, "call.after[0]"},
		"blank line before":    {func(s *Spec) { s.Call.Before[0].Say = " " }, "call.before[0]"},
		"blank line after":     {func(s *Spec) { s.Call.After[0].Say = "" }, "call.after[0]"},
		"no notice":            {func(s *Spec) { s.Call.Notice = "\t" }, "call.notice"},
		"too many before":      {func(s *Spec) { s.Call.Before = slices.Repeat([]CallLine{line}, 11) }, "at most 10"},
		"too many after":       {func(s *Spec) { s.Call.After = slices.Repeat([]CallLine{line}, 5) }, "at most 4"},
		"hangup at the start":  {func(s *Spec) { s.Start = Utterance{Hangup: true} }, "hangup"},
		"hangup in a branch":   {step(Utterance{Hangup: true}), "hangup"},
		"rejoin in a branch":   {step(Utterance{Rejoin: true}), "rejoin"},
	} {
		s := sharedCallSpec()
		tc.change(&s)
		if err := s.Validate(); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one that names %q", name, err, tc.want)
		}
	}
	if _, err := Decode([]byte(`{"call":{"others":{}}}`)); err == nil {
		t.Error("an unknown field of the block was accepted")
	}
}
