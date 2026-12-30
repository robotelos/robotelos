// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// A real conversation that went wrong becomes a regression spec (voice-quality-test-plan.md, Q10). What a person said is personal data and
// must not go into a file of the repository as it was said: an email address, a number long enough to be a telephone or an account, and the
// names the owner gives are replaced by stand-ins of the same shape. The values of the work (four, 19:00, a date) stay, because they are
// what the scenario is about. Nothing here reads the language of the words; it matches the shape of what is personal.

var (
	emailShape = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	// A run of digits that groups of spaces, dashes, dots or brackets may break, with at least seven digits in all.
	numberShape = regexp.MustCompile(`\+?\d[\d ()\-.]{5,}\d`)
)

// Redact takes personal data out of a text. names are words or phrases that identify a person, longest first.
func Redact(text string, names []string) string {
	text = emailShape.ReplaceAllString(text, "person@example.com")
	text = numberShape.ReplaceAllStringFunc(text, func(m string) string {
		digits := 0
		for _, r := range m {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		if digits >= 7 {
			return "555-0100"
		}
		return m
	})
	longest := append([]string(nil), names...)
	for i := range longest { // longest first, so that "Jonas Weber" goes before "Weber"
		for j := i + 1; j < len(longest); j++ {
			if len(longest[j]) > len(longest[i]) {
				longest[i], longest[j] = longest[j], longest[i]
			}
		}
	}
	for _, n := range longest {
		if strings.TrimSpace(n) == "" {
			continue
		}
		text = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(n)).ReplaceAllString(text, "Alex")
	}
	return text
}

// Regression says how a transcript becomes a spec.
type Regression struct {
	ID, UseCase string
	// Names identify the people of the conversation and are replaced.
	Names []string
	// Expect are the criteria the owner adds: what a correct system does in this conversation.
	Expect []Criterion
}

// SpecFromTranscript turns a conversation into a spec that plays the person's side again.
func SpecFromTranscript(t Transcript, r Regression) (Spec, error) {
	if r.ID == "" || r.UseCase == "" {
		return Spec{}, errors.New("evals: a regression spec needs an id and a use case that the owner names")
	}
	s := Spec{
		ID: r.ID, Version: 1, UseCase: r.UseCase, Goal: "what the person wanted in a conversation that went wrong",
		DerivedFrom: "a real conversation, personal data removed",
		Persona:     Persona{Name: "Customer"},
		Stop:        Stop{MaxTurns: 20, MaxSeconds: 300},
	}
	agent := 0
	started := false
	for _, e := range t {
		switch e.Role {
		case "agent":
			agent++
		case "user":
			words := strings.TrimSpace(Redact(e.Text, r.Names))
			if words == "" {
				continue
			}
			u := Utterance{Say: words, Intent: IntentWork}
			if !started {
				s.Start, started = u, true
				continue
			}
			s.Branches = append(s.Branches, Branch{
				ID: fmt.Sprintf("m%d", len(s.Branches)+1), When: Condition{AfterAgentMessage: max(agent, 1)}, Then: u,
			})
		}
	}
	if !started {
		return Spec{}, errors.New("evals: the conversation has no message of a person")
	}
	s.Success = append([]Criterion{{Kind: CritMinAgentMessages, N: agent}}, r.Expect...)
	if err := s.Validate(); err != nil {
		return Spec{}, err
	}
	return s, nil
}
