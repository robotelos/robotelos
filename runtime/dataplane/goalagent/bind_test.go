// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

func drinks() protocol.OpenChoice {
	return protocol.OpenChoice{ObligationID: "obl_1", Version: 1, Options: []protocol.Option{
		{ID: "tea", Label: "Tea"}, {ID: "coffee", Label: "Coffee"}, {ID: "water", Label: "Still water"},
	}}
}

func TestBindChoiceBindsAnExactAnswerInAnyScript(t *testing.T) {
	for in, want := range map[string]string{
		"coffee": "coffee", " Coffee! ": "coffee", "2": "coffee", "3.": "water", "Still  water": "water", "TEA": "tea",
	} {
		got, ok := bindChoice(in, []protocol.OpenChoice{drinks()})
		if !ok || got.OptionID != want || got.ObligationID != "obl_1" || got.Version != 1 {
			t.Errorf("%q: %+v %v, want %s", in, got, ok, want)
		}
	}
	hindi := protocol.OpenChoice{ObligationID: "obl_1", Version: 1, Options: []protocol.Option{{ID: "a", Label: "चाय"}, {ID: "b", Label: "चय"}}}
	if got, ok := bindChoice("चाय।", []protocol.OpenChoice{hindi}); !ok || got.OptionID != "a" {
		t.Errorf("a label with vowel signs: %+v %v", got, ok)
	}
}

// Code reads no word of any language: what is not exactly an option is left to the model.
func TestBindChoiceNeverGuesses(t *testing.T) {
	for _, in := range []string{
		"yes", "", "no coffee", "what is in the second one?", "tea or coffee", "the second one", "die zweite", "two", "7", "0", "12",
	} {
		if got, ok := bindChoice(in, []protocol.OpenChoice{drinks()}); ok {
			t.Errorf("%q must not bind, got %+v", in, got)
		}
	}
	if _, ok := bindChoice("coffee", nil); ok {
		t.Error("nothing is open: nothing binds")
	}
}

type optionModel struct {
	ref   string
	err   error
	asked int
}

func (m *optionModel) Choose(context.Context, interaction.ChooseRequest) (json.RawMessage, error) {
	m.asked++
	return json.RawMessage(`{"ref":"` + m.ref + `"}`), m.err
}

// The model reads what is not exact, for one open list only. With two lists, without a model or with one that fails, nothing binds.
func TestTheModelReadsAnAnswerThatIsNotExact(t *testing.T) {
	sizes := protocol.OpenChoice{ObligationID: "obl_2", Version: 1, Options: []protocol.Option{{ID: "s", Label: "Small"}, {ID: "l", Label: "Large"}}}
	one, two := []protocol.OpenChoice{drinks()}, []protocol.OpenChoice{drinks(), sizes}
	for name, c := range map[string]struct {
		model *optionModel
		open  []protocol.OpenChoice
		want  string
		asked int
	}{
		"an option":          {&optionModel{ref: "o2"}, one, "coffee", 1},
		"none":               {&optionModel{ref: "none"}, one, "", 1},
		"one not offered":    {&optionModel{ref: "o9"}, one, "", 2},
		"the model is down":  {&optionModel{err: errors.New("down")}, one, "", 2},
		"two lists are open": {&optionModel{ref: "o2"}, two, "", 0},
		"nothing is open":    {&optionModel{ref: "o2"}, nil, "", 0},
	} {
		a := &Agent{Chooser: &interaction.Chooser{Model: c.model}}
		got, ok, err := a.answeredChoice(context.Background(), "la deuxième", c.open)
		if err != nil || ok != (c.want != "") || got.OptionID != c.want || c.model.asked != c.asked {
			t.Errorf("%s: %+v %v %v after %d calls", name, got, ok, err, c.model.asked)
		}
	}
	if _, ok, err := (&Agent{}).answeredChoice(context.Background(), "la deuxième", one); ok || err != nil {
		t.Errorf("without a model: %v %v", ok, err)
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
