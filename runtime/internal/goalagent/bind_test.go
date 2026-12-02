// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

func drinks() protocol.OpenChoice {
	return protocol.OpenChoice{ObligationID: "obl_1", Version: 1, Options: []protocol.Option{
		{ID: "tea", Label: "Tea"}, {ID: "coffee", Label: "Coffee"}, {ID: "water", Label: "Still water"},
	}}
}

func TestBindChoiceBindsOnlyAClearAnswer(t *testing.T) {
	cases := map[string]string{
		"coffee":               "coffee",
		"Coffee, please.":      "coffee",
		"I'd like the tea":     "tea",
		"the second one":       "coffee",
		"2":                    "coffee",
		"Number three":         "water",
		"still water":          "water",
		"ich nehme die zweite": "coffee",
		"die dritte bitte":     "water",
		"Option 1":             "tea",
		"first":                "tea",
	}
	for in, want := range cases {
		got, ok := bindChoice(in, []protocol.OpenChoice{drinks()})
		if !ok || got.OptionID != want || got.ObligationID != "obl_1" || got.Version != 1 {
			t.Errorf("%q: %+v %v, want %s", in, got, ok, want)
		}
	}
}

func TestBindChoiceNeverGuesses(t *testing.T) {
	for _, in := range []string{
		"yes", "ok", "", "no coffee", "what is in the second one?", "tea or coffee", "the fourth one", "7",
		"Book a table for two at 19:00", "hmm",
	} {
		if got, ok := bindChoice(in, []protocol.OpenChoice{drinks()}); ok {
			t.Errorf("%q must not bind, got %+v", in, got)
		}
	}
	if _, ok := bindChoice("coffee", nil); ok {
		t.Error("nothing is open: nothing binds")
	}
}

func TestBindChoiceWithTwoOpenChoicesNeedsAUniqueMatch(t *testing.T) {
	sizes := protocol.OpenChoice{ObligationID: "obl_2", Version: 1, Options: []protocol.Option{
		{ID: "small", Label: "Small"}, {ID: "large", Label: "Large"},
	}}
	both := []protocol.OpenChoice{drinks(), sizes}
	// "2" names an option in both choices: ambiguous, so nothing binds.
	if got, ok := bindChoice("2", both); ok {
		t.Errorf("an ambiguous position bound: %+v", got)
	}
	// A label that exists in only one of them binds to that one.
	got, ok := bindChoice("large", both)
	if !ok || got.ObligationID != "obl_2" || got.OptionID != "large" {
		t.Errorf("%+v %v", got, ok)
	}
}
