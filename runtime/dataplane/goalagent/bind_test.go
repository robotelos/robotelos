// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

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
		if ok != 1 || got.OptionID != want || got.ObligationID != "obl_1" || got.Version != 1 {
			t.Errorf("%q: %+v %v, want %s", in, got, ok, want)
		}
	}
	hindi := protocol.OpenChoice{ObligationID: "obl_1", Version: 1, Options: []protocol.Option{{ID: "a", Label: "चाय"}, {ID: "b", Label: "चय"}}}
	if got, ok := bindChoice("चाय।", []protocol.OpenChoice{hindi}); ok != 1 || got.OptionID != "a" {
		t.Errorf("a label with vowel signs: %+v %v", got, ok)
	}
}

// Emoji and other signs hold no letter and no digit, so two of them are never the same answer. A keycap is its digit.
func TestBindChoiceReadsNoSigns(t *testing.T) {
	list := func(labels ...string) []protocol.OpenChoice {
		c := protocol.OpenChoice{ObligationID: "obl_1", Version: 1}
		for i, l := range labels {
			c.Options = append(c.Options, protocol.Option{ID: string(rune('x' + i)), Label: l})
		}
		return []protocol.OpenChoice{c}
	}
	for _, c := range []struct {
		say  string
		open []protocol.OpenChoice
		want string // the label, empty: nothing binds
	}{
		{"✖️", list("✔️", "No"), ""},
		{"❤️", list("☀️", "🌧"), ""},
		{"2️⃣", list("Tea", "Coffee"), "Coffee"},
		{"tea", list("☕️ Tea", "Coffee"), "☕️ Tea"},
		{"2", list("2", "3", "4"), "2"}, // the name of an option comes before its place
		{"C", list("C++", "C#"), ""},
	} {
		if got, fits := bindChoice(c.say, c.open); (fits == 1) != (c.want != "") || got.Label != c.want {
			t.Errorf("%q: %+v, %d fit, want %q", c.say, got, fits, c.want)
		}
	}
}

// Code reads no word of any language: what is not exactly an option is left to the model.
func TestBindChoiceNeverGuesses(t *testing.T) {
	for _, in := range []string{
		"yes", "", "no coffee", "what is in the second one?", "tea or coffee", "the second one", "die zweite", "two", "7", "0", "12",
	} {
		if got, ok := bindChoice(in, []protocol.OpenChoice{drinks()}); ok == 1 {
			t.Errorf("%q must not bind, got %+v", in, got)
		}
	}
	if _, ok := bindChoice("coffee", nil); ok != 0 {
		t.Error("nothing is open: nothing binds")
	}
}

// optionModel answers by the question it is asked.
type optionModel struct {
	refs  map[string]string
	err   error
	wait  bool
	asked int
}

func (m *optionModel) Choose(ctx context.Context, r interaction.ChooseRequest) (json.RawMessage, error) {
	m.asked++
	if m.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return json.RawMessage(`{"ref":"` + m.refs[r.Question] + `"}`), m.err
}

// The model reads what is not exact, for each open list, and binds what fits exactly one. Without a model, with one that fails, and where
// code already found two options, nothing binds.
func TestTheModelReadsAnAnswerThatIsNotExact(t *testing.T) {
	tea, sizes := drinks(), protocol.OpenChoice{ObligationID: "obl_2", Version: 1, Question: "size", Options: []protocol.Option{{ID: "s", Label: "Small"}, {ID: "l", Label: "Large"}}}
	tea.Question = "drink"
	one, two := []protocol.OpenChoice{tea}, []protocol.OpenChoice{tea, sizes}
	refs := func(drink, size string) map[string]string { return map[string]string{"drink": drink, "size": size} }
	for name, c := range map[string]struct {
		say   string
		model *optionModel
		open  []protocol.OpenChoice
		want  string
		asked int
	}{
		"an option":                 {"la deuxième", &optionModel{refs: refs("o2", "")}, one, "coffee", 1},
		"none":                      {"la deuxième", &optionModel{refs: refs("none", "")}, one, "", 1},
		"one not offered":           {"la deuxième", &optionModel{refs: refs("o9", "")}, one, "", 2},
		"the model is down":         {"la deuxième", &optionModel{err: errors.New("down")}, one, "", 2},
		"it fits one of two lists":  {"la troisième", &optionModel{refs: refs("o3", "none")}, two, "water", 2},
		"it fits both lists":        {"la deuxième", &optionModel{refs: refs("o2", "o2")}, two, "", 2},
		"code found one in each":    {"2", &optionModel{refs: refs("o2", "none")}, two, "", 0},
		"nothing is open":           {"la deuxième", &optionModel{refs: refs("o2", "")}, nil, "", 0},
		"more lists than are asked": {"la deuxième", &optionModel{refs: refs("o2", "")}, []protocol.OpenChoice{tea, sizes, sizes, sizes}, "", 0},
	} {
		a := &Agent{Chooser: &interaction.Chooser{Model: c.model}}
		got, ok, err := a.answeredChoice(context.Background(), c.say, c.open)
		if err != nil || ok != (c.want != "") || got.OptionID != c.want || c.model.asked != c.asked {
			t.Errorf("%s: %+v %v %v after %d calls", name, got, ok, err, c.model.asked)
		}
	}
	if _, ok, err := (&Agent{}).answeredChoice(context.Background(), "la deuxième", one); ok || err != nil {
		t.Errorf("without a model: %v %v", ok, err)
	}
}

// A model that hangs does not use up the turn: after a while the turn is handled as any other. A turn that itself ends is an error.
func TestASlowModelDoesNotHoldTheTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &Agent{Chooser: &interaction.Chooser{Model: &optionModel{wait: true}}}
		start := time.Now()
		if _, ok, err := a.answeredChoice(t.Context(), "la deuxième", []protocol.OpenChoice{drinks()}); ok || err != nil || time.Since(start) != optionTime {
			t.Errorf("%v %v after %v", ok, err, time.Since(start))
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, _, err := a.answeredChoice(ctx, "la deuxième", []protocol.OpenChoice{drinks()}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the end of the turn is %v", err)
		}
	})
}

func TestBindChoiceWithTwoOpenChoicesNeedsAUniqueMatch(t *testing.T) {
	sizes := protocol.OpenChoice{ObligationID: "obl_2", Version: 1, Options: []protocol.Option{
		{ID: "small", Label: "Small"}, {ID: "large", Label: "Large"},
	}}
	both := []protocol.OpenChoice{drinks(), sizes}
	// "2" names an option in both choices: ambiguous, so nothing binds.
	if got, ok := bindChoice("2", both); ok == 1 {
		t.Errorf("an ambiguous position bound: %+v", got)
	}
	// A label that exists in only one of them binds to that one.
	got, ok := bindChoice("large", both)
	if ok != 1 || got.ObligationID != "obl_2" || got.OptionID != "large" {
		t.Errorf("%+v %v", got, ok)
	}
}
