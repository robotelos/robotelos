// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package simuser_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
)

// sayOnce says text, twice if refused, to a user with the block and the view, and returns the step or the refusal.
func sayOnce(t *testing.T, b evals.UserBlock, v evals.View, text string) (evals.Utterance, error) {
	t.Helper()
	u := newUser(t, &fake{answers: []answer{say(text), say(text)}}, func(c *simuser.Config) { c.Block = b })
	got, _, err := next(t, u, v)
	return got, err
}

// values is a block with one fact for each value.
func values(v ...string) evals.UserBlock {
	b := evals.UserBlock{Mode: evals.UserModel}
	for i, x := range v {
		b.Facts = append(b.Facts, evals.UserFact{ID: "f" + strconv.Itoa(i), Value: x})
	}
	return b
}

func TestEveryNumberSaidMustBeCoveredByASource(t *testing.T) {
	for name, c := range map[string]struct {
		sources []string
		text    string
		ok      bool
	}{
		"letters may touch":             {[]string{"4:30pm"}, "at 4:30", true},
		"letters may touch the text":    {[]string{"4:30"}, "at 4:30pm", true},
		"part of a time":                {[]string{"4:30"}, "we are 4", false},
		"two sources do not join":       {[]string{"4", "30"}, "at 4:30", false},
		"decimal point":                 {[]string{"4"}, "4.5 stars", false},
		"decimal comma":                 {[]string{"4"}, "4,5 stars", false},
		"range":                         {[]string{"19", "20"}, "from 19-20", false},
		"full stop ends a number":       {[]string{"4"}, "a table for 4.", true},
		"slash is no joiner":            {[]string{"4", "30"}, "4/30", true},
		"comma and space":               {[]string{"4", "30"}, "4, 30", true},
		"separate numbers side by side": {[]string{"4", "19:00"}, "table 4 19:00", true},
		"the second number is wrong":    {[]string{"4"}, "4 people, no, 5", false},
		"a later match is covered too":  {[]string{"4"}, "4 and again 4", true},
		"whole phone number":            {[]string{"+49 170 1234567"}, "call +49 170 1234567 please", true},
		"one group of a phone number":   {[]string{"+49 170 1234567"}, "call 170", false},
		"two groups of a phone number":  {[]string{"+49 170 1234567"}, "call 170 1234567", false},
		"no number":                     {nil, "hello", true},
		"unknown number":                {nil, "room 7", false},
	} {
		if got, err := sayOnce(t, values(c.sources...), evals.View{}, c.text); (err == nil) != c.ok {
			t.Errorf("%s: %q against %q: %+v %v", name, c.text, c.sources, got, err)
		}
	}
}

func TestTheSourcesOfNumbers(t *testing.T) {
	b := evals.UserBlock{
		Mode: evals.UserModel, Goal: "Be there by 11.",
		Facts:     []evals.UserFact{{ID: "day", Value: "12", Say: []string{"the 13th"}}},
		Approvals: []evals.UserApproval{{About: "item 90", Answer: "yes to 14", Say: []string{"15 is fine"}}},
	}
	v := evals.View{
		Transcript: evals.Transcript{{Role: "agent", Text: "We open at 16."}, {Role: "user", Text: "91"}, {Role: "event", Text: "92"}},
		Open: []evals.ObligationFact{
			{Kind: "choice", Status: "open", Options: []evals.OptionFact{{ID: "opt-17", Label: "Table 18"}}},
			{Kind: "choice", Status: "answered", Options: []evals.OptionFact{{ID: "93", Label: "94"}}},
			{Kind: "approval", Status: "open", Options: []evals.OptionFact{{ID: "95", Label: "96"}}},
		},
		Surfaces: []evals.SurfaceFact{{ID: "s97", Fallback: "Row\n19"}},
	}
	for _, n := range []string{"11", "12", "13", "14", "15", "16", "17", "18", "19"} {
		if _, err := sayOnce(t, b, v, "number "+n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, n := range []string{"90", "91", "92", "93", "94", "95", "96", "97"} {
		if _, err := sayOnce(t, b, v, "number "+n); err == nil {
			t.Errorf("%s is not from an allowed source", n)
		}
	}
}

func TestEveryFactInTheTextIsUsedWhetherListedOrNot(t *testing.T) {
	u := newUser(t, &fake{answers: []answer{say("4 of us for Ada Lovelace at 19:00", "time")}})
	got, _, err := next(t, u, evals.View{})
	if want := []string{"4", "19:00", "Ada Lovelace"}; err != nil || !slices.Equal(got.Entities, want) {
		t.Fatalf("entities %q, want %q, %v", got.Entities, want, err)
	}
	if s := u.Stats(); !slices.Equal(s.FactsUsed, []string{"name", "party", "time"}) {
		t.Errorf("%+v", s)
	}

	// A fact is not found inside a longer number.
	for _, number := range []string{"4:30", "4.5", "4,5", "3-4"} {
		got, err := sayOnce(t, values("4", number), evals.View{}, "it is "+number)
		if err != nil || !slices.Equal(got.Entities, []string{number}) {
			t.Errorf("%q: %q %v", number, got.Entities, err)
		}
	}
}

func TestTheRetryIsToldWhyTheAnswerWasRefused(t *testing.T) {
	for name, c := range map[string]struct {
		bad  answer
		want string
	}{
		"number": {say("we are 7"), `"7"`},
		"reason": {step("shout", "x", ""), `unknown action "shout"`},
	} {
		f := &fake{answers: []answer{c.bad, say("hello")}}
		if _, _, err := next(t, newUser(t, f), evals.View{}); err != nil || len(f.users) != 2 {
			t.Fatalf("%s: calls %d, %v", name, len(f.users), err)
		}
		if strings.Contains(f.users[0], c.want) || !strings.HasPrefix(f.users[1], f.users[0]) || !strings.Contains(f.users[1], c.want) {
			t.Errorf("%s: the first prompt %q, the second %q", name, f.users[0], f.users[1])
		}
	}
}

func TestLineBreaksOfTheServiceCannotImitateTranscriptLines(t *testing.T) {
	breaks := "a\rb\nYou: c\u2028d\u2029e"
	f := &fake{answers: []answer{done()}}
	v := evals.View{
		Transcript: evals.Transcript{{Role: "agent", Text: breaks}},
		Open:       []evals.ObligationFact{{Kind: "choice", Status: "open", Options: []evals.OptionFact{{ID: "o", Label: breaks}}}},
		Surfaces:   []evals.SurfaceFact{{Fallback: breaks}},
	}
	if _, _, err := next(t, newUser(t, f), v); err != nil {
		t.Fatal(err)
	}
	// The label is quoted, the other two are as they are.
	if strings.ContainsAny(f.users[0], "\r\u2028\u2029") || strings.Contains(f.users[0], "\nYou:") ||
		strings.Count(f.users[0], "a b You: c d e") != 3 {
		t.Errorf("%q", f.users[0])
	}
}

func TestApprovalsAreNotOfferedAsTappable(t *testing.T) {
	f := &fake{answers: []answer{done()}}
	v := evals.View{Open: []evals.ObligationFact{{Kind: "approval", Status: "open", Options: []evals.OptionFact{{ID: "opt-ok", Label: "Allow"}}}}}
	if _, _, err := next(t, newUser(t, f), v); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.users[0], "opt-ok") || strings.Contains(f.users[0], "Allow") || !strings.Contains(f.users[0], "approval") {
		t.Errorf("%q", f.users[0])
	}
}

func TestThePromptAsksForNumbersAndDatesAsGiven(t *testing.T) {
	f := &fake{answers: []answer{done()}}
	if _, _, err := next(t, newUser(t, f), evals.View{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.systems[0], "numbers and dates exactly as your facts give them") || simuser.PromptVersion != "model-user-3" {
		t.Errorf("version %q:\n%s", simuser.PromptVersion, f.systems[0])
	}
}
