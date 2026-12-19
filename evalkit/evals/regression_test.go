// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"strings"
	"testing"
)

func call() Transcript {
	return Transcript{
		{Seq: 1, Role: "user", Text: "Hi, this is Jonas Weber, please book a table for four at 19:00"},
		{Seq: 2, Role: "agent", Text: "For which name, Jonas?"},
		{Seq: 3, Role: "user", Text: "Weber. Call me back on +49 170 1234567 or mail jonas.weber@example.org"},
		{Seq: 4, Role: "event", Raised: "choice"},
		{Seq: 5, Role: "agent", Text: "Done."},
	}
}

// Personal data is taken out of what a real person said before it becomes a file in the repository: an email address, a number that is a
// telephone or an account number, and the names the owner of the conversation gives. What is a value of the work (four, 19:00) stays.
func TestRedactTakesPersonalDataOutAndKeepsTheValuesOfTheWork(t *testing.T) {
	got := Redact("Hi, this is Jonas Weber, table for four at 19:00. Call +49 170 1234567, mail jonas.weber@example.org, IBAN DE89 3704 0044 0532 0130 00", []string{"Jonas Weber", "Weber"})
	for _, leak := range []string{"Jonas", "Weber", "1234567", "example.org", "0532"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q still has %q", got, leak)
		}
	}
	for _, keep := range []string{"four", "19:00"} {
		if !strings.Contains(got, keep) {
			t.Errorf("%q lost %q", got, keep)
		}
	}
}

// A conversation becomes a spec: the first words of the person start it, every later message of theirs follows the agent message it answered,
// and what the spec demands is at least as many agent messages as there were, and what the owner adds.
func TestATranscriptBecomesARegressionSpec(t *testing.T) {
	s, err := SpecFromTranscript(call(), Regression{
		ID: "reg-booking-1", UseCase: "booking", Names: []string{"Jonas Weber", "Weber", "Jonas"},
		Expect: []Criterion{{Kind: CritAgentSaid, Value: "Done"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.Start.Say == "" || strings.Contains(s.Start.Say, "Jonas") || !strings.Contains(s.Start.Say, "four") {
		t.Errorf("start %q", s.Start.Say)
	}
	if len(s.Branches) != 1 || s.Branches[0].When.AfterAgentMessage != 1 || strings.Contains(s.Branches[0].Then.Say, "1234567") || strings.Contains(s.Branches[0].Then.Say, "example.org") {
		t.Errorf("branches %+v", s.Branches)
	}
	crit := map[string]int{}
	for _, c := range s.Success {
		crit[c.Kind]++
		if c.Kind == CritMinAgentMessages && c.N != 2 {
			t.Errorf("at least %d agent messages, want 2", c.N)
		}
	}
	if crit[CritAgentSaid] != 1 || crit[CritMinAgentMessages] != 1 {
		t.Errorf("criteria %+v", s.Success)
	}
	if err := s.Validate(); err != nil {
		t.Errorf("the spec is not valid: %v", err)
	}
	if !strings.Contains(s.DerivedFrom, "real conversation") {
		t.Errorf("derived_from %q must say that it comes from a real conversation", s.DerivedFrom)
	}
}

// A conversation of nobody, or of the agent alone, is no scenario; and an id that is not given is refused: the owner names what they keep.
func TestARegressionNeedsAPersonAndAName(t *testing.T) {
	if _, err := SpecFromTranscript(Transcript{{Role: "agent", Text: "hello"}}, Regression{ID: "x", UseCase: "u"}); err == nil {
		t.Error("a conversation without a person's message became a spec")
	}
	if _, err := SpecFromTranscript(call(), Regression{UseCase: "u"}); err == nil {
		t.Error("a spec without an id was made")
	}
}
