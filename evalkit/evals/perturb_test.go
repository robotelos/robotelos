// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"strings"
	"testing"
)

const sentence = "Please book a table for four people tonight at 19:00 under the name Miller"

var entities = []string{"four", "19:00", "Miller"}

func perturbed(t *testing.T, m Modifier, salt int) string {
	t.Helper()
	return ApplyModifiersProtecting(sentence, []Modifier{m}, salt, entities)
}

// A perturbation tests the understanding of a sentence, not whether the value is still there: the words that carry the entities are not touched,
// so a failure after it is the system's, not the generator's (LAUG protects slot values the same way).
func TestPerturbationsLeaveTheEntitiesAlone(t *testing.T) {
	for _, m := range []Modifier{
		{Kind: ModTypos, Rate: 1, Seed: 3},
		{Kind: ModChars, Rate: 1, Seed: 3},
		{Kind: ModDrop, Rate: 1, Seed: 3},
		{Kind: ModRepeat, Rate: 1, Seed: 3},
		{Kind: ModNoPunct},
		{Kind: ModLower},
		{Kind: ModShout},
	} {
		t.Run(m.Kind, func(t *testing.T) {
			got := perturbed(t, m, 0)
			for _, e := range entities {
				if !strings.Contains(strings.ToLower(got), strings.ToLower(e)) {
					t.Errorf("%s: %q lost the entity %q", m.Kind, got, e)
				}
			}
		})
	}
}

// With a rate of 1 everything that may change does, so each kind has an effect that can be seen.
func TestPerturbationsDoWhatTheyAreCalled(t *testing.T) {
	if got := perturbed(t, Modifier{Kind: ModDrop, Rate: 1, Seed: 1}, 0); len(strings.Fields(got)) >= len(strings.Fields(sentence)) {
		t.Errorf("drop kept every word: %q", got)
	}
	if got := perturbed(t, Modifier{Kind: ModRepeat, Rate: 1, Seed: 1}, 0); len(strings.Fields(got)) <= len(strings.Fields(sentence)) {
		t.Errorf("repeat added no word: %q", got)
	}
	if got := perturbed(t, Modifier{Kind: ModChars, Rate: 1, Seed: 1}, 0); got == sentence {
		t.Errorf("chars changed nothing: %q", got)
	}
	if got := ApplyModifiersProtecting("Hello, there. Four?", []Modifier{{Kind: ModNoPunct}}, 0, nil); got != "Hello there Four" {
		t.Errorf("nopunct gave %q", got)
	}
	if got := ApplyModifiersProtecting("Hello There", []Modifier{{Kind: ModLower}}, 0, nil); got != "hello there" {
		t.Errorf("lower gave %q", got)
	}
}

// The same text, kind, seed and salt always give the same result, and another salt another one: a run is repeatable, and the utterances of
// one run do not all break at the same place.
func TestPerturbationsAreRepeatable(t *testing.T) {
	m := Modifier{Kind: ModChars, Rate: 0.5, Seed: 7}
	first, second := perturbed(t, m, 1), perturbed(t, m, 1)
	if first != second {
		t.Error("the same input gave two results")
	}
	differs := false
	for salt := 2; salt < 12; salt++ {
		differs = differs || perturbed(t, m, salt) != perturbed(t, m, 1)
	}
	if !differs {
		t.Error("ten other salts gave the same result")
	}
}

// A spec that names a perturbation must be valid: a rate in (0, 1] where a rate is used, and no unknown kind.
func TestTheNewKindsAreValidated(t *testing.T) {
	base := func(m Modifier) Spec {
		return Spec{
			ID: "x", Version: 1, UseCase: "booking", Persona: Persona{Name: "Ann"}, Goal: "book",
			Start:     Utterance{Say: "hello", Intent: IntentWork},
			Success:   []Criterion{{Kind: CritAgentSaid, Value: "table"}},
			Modifiers: []Modifier{m}, Stop: Stop{MaxTurns: 3, MaxSeconds: 30},
		}
	}
	for _, m := range []Modifier{{Kind: ModDrop, Rate: 0.3}, {Kind: ModRepeat, Rate: 0.3}, {Kind: ModChars, Rate: 0.3}, {Kind: ModNoPunct}, {Kind: ModLower}} {
		if err := base(m).Validate(); err != nil {
			t.Errorf("%s: %v", m.Kind, err)
		}
	}
	for _, m := range []Modifier{{Kind: ModDrop}, {Kind: ModRepeat, Rate: 2}, {Kind: ModChars, Rate: -1}} {
		if err := base(m).Validate(); err == nil {
			t.Errorf("%s with rate %v was accepted", m.Kind, m.Rate)
		}
	}
}
