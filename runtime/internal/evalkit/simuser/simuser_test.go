// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package simuser_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
)

// answer is one scripted answer of the fake model.
type answer struct {
	raw string
	err error
}

type fake struct {
	answers                []answer
	systems, users, shapes []string
}

func (f *fake) Propose(_ context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error) {
	f.systems, f.users, f.shapes = append(f.systems, system), append(f.users, user), append(f.shapes, string(schema))
	if len(f.systems) > len(f.answers) {
		return nil, errors.New("no more answers")
	}
	a := f.answers[len(f.systems)-1]
	return json.RawMessage(a.raw), a.err
}

func step(action, text, choice string, facts ...string) answer {
	raw, _ := json.Marshal(map[string]any{"action": action, "text": text, "choice": choice, "facts_used": append([]string{}, facts...)})
	return answer{raw: string(raw)}
}

func say(text string, facts ...string) answer { return step("say", text, "", facts...) }

func done() answer { return step("done", "", "") }

func tap(choice string) answer { return step("tap", "", choice) }

var errLimited = errors.New("slow down")

func block() evals.UserBlock {
	return evals.UserBlock{
		Mode: evals.UserModel, Goal: "Book a table for tonight.",
		Facts: []evals.UserFact{
			{ID: "party", About: "how many people", Value: "4", Say: []string{"four of us"}},
			{ID: "time", About: "when to eat", Value: "19:00"},
			{ID: "name", About: "name of the booking", Value: "Ada Lovelace"},
		},
		Approvals: []evals.UserApproval{{About: "booking the taxi", Answer: "yes"}},
	}
}

func newUser(t *testing.T, f *fake, set ...func(*simuser.Config)) *simuser.ModelUser {
	t.Helper()
	c := simuser.Config{
		Model: f, Block: block(), RateLimited: func(err error) bool { return errors.Is(err, errLimited) },
		Sleep: func(context.Context, time.Duration) error { return nil },
	}
	for _, s := range set {
		s(&c)
	}
	u, err := simuser.New(c)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func next(t *testing.T, u *simuser.ModelUser, v evals.View) (evals.Utterance, bool, error) {
	t.Helper()
	got, branch, over, err := u.Next(t.Context(), v)
	if branch != "" {
		t.Errorf("a model user has no branches: %q", branch)
	}
	return got, over, err
}

func TestAModelIsNeeded(t *testing.T) {
	if _, err := simuser.New(simuser.Config{}); err == nil {
		t.Error("a user without a model must be refused")
	}
}

func TestThePromptCarriesThePersonaTheGoalTheFactsAndTheConversation(t *testing.T) {
	f := &fake{answers: []answer{done()}}
	u := newUser(t, f, func(c *simuser.Config) {
		c.Persona = &controlplanev1.PersonaSpec{
			Name: "hidden-name", Description: "a busy parent", Language: "German", Tone: "Direct", KnowledgeLevel: "Expert",
			EmotionalState: "Impatient", BehaviorModifiers: []string{"interrupts"}, Traits: []string{"frugal"},
		}
	})
	v := evals.View{
		Transcript: evals.Transcript{
			{Role: "user", Text: "I want a table"}, {Role: "agent", Text: "For how many?"}, {Role: "event", Text: "choice raised: ob-secret", Raised: "choice"},
		},
		Open:     []evals.ObligationFact{{ID: "ob1", Kind: "choice", Status: "open", Options: []evals.OptionFact{{ID: "opt-in", Label: "Inside"}}}},
		Surfaces: []evals.SurfaceFact{{ID: "s1", Fallback: "1. Inside"}},
	}
	if _, _, err := next(t, u, v); err != nil || len(f.systems) != 1 {
		t.Fatalf("calls %d, %v", len(f.systems), err)
	}
	prompt := f.systems[0] + "\n" + f.users[0]
	for _, want := range []string{
		"a busy parent", "German", "Direct", "Expert", "Impatient", "interrupts", "frugal", "Book a table for tonight.",
		"party", "how many people", "19:00", "booking the taxi", "yes", "I want a table", "For how many?", "opt-in", "Inside", "1. Inside",
		"AI", "done",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt misses %q:\n%s", want, prompt)
		}
	}
	for _, not := range []string{"ob-secret", "hidden-name"} {
		if strings.Contains(prompt, not) {
			t.Errorf("the prompt holds %q", not)
		}
	}
	if !json.Valid([]byte(f.shapes[0])) || !strings.Contains(f.shapes[0], "facts_used") || simuser.PromptVersion == "" {
		t.Errorf("schema %s", f.shapes[0])
	}

	// Unset persona fields, open obligations and surfaces are left out.
	f = &fake{answers: []answer{done()}}
	u = newUser(t, f, func(c *simuser.Config) { c.Persona = &controlplanev1.PersonaSpec{Name: "n", Tone: "Polite"} })
	if _, _, err := next(t, u, evals.View{}); err != nil || len(f.systems) != 1 {
		t.Fatalf("calls %d, %v", len(f.systems), err)
	}
	prompt = f.systems[0] + "\n" + f.users[0]
	for _, not := range []string{"Knowledge level", "Emotional state", "Traits", "Description", "Behaviour", "Language", "Open choices", "On your screen"} {
		if strings.Contains(prompt, not) {
			t.Errorf("an unset field is named: %q\n%s", not, prompt)
		}
	}
	if !strings.Contains(prompt, "Tone: Polite") {
		t.Errorf("%s", prompt)
	}
}

func TestASayStepCarriesTheWordingsOfItsFactsAsFound(t *testing.T) {
	f := &fake{answers: []answer{say("Four Of Us, at 19:00, under ADA LOVELACE.", "party", "time", "name"), done()}}
	u := newUser(t, f)
	got, over, err := next(t, u, evals.View{})
	if err != nil || over || got.Say != "Four Of Us, at 19:00, under ADA LOVELACE." {
		t.Fatalf("%+v %v %v", got, over, err)
	}
	if want := []string{"Four Of Us", "19:00", "ADA LOVELACE"}; !slices.Equal(got.Entities, want) {
		t.Errorf("entities %q, want %q", got.Entities, want)
	}
	if _, err := got.Action(); err != nil {
		t.Error(err)
	}
	got, over, err = next(t, u, evals.View{})
	if err != nil || !over || got.Say != "" {
		t.Fatalf("%+v %v %v", got, over, err)
	}
	s := u.Stats()
	if s.Turns != 2 || s.ModelCalls != 2 || s.InvalidAnswers != 0 || !slices.Equal(s.FactsUsed, []string{"name", "party", "time"}) ||
		s.RequestChars <= 0 || s.AnswerChars <= 0 {
		t.Errorf("%+v", s)
	}
}

func TestAnInvalidAnswerIsRetriedOnceThenAnError(t *testing.T) {
	for name, bad := range map[string]answer{
		"not json":            {raw: `nope`},
		"unknown action":      step("shout", "x", ""),
		"unknown fact":        say("4 people", "nobody"),
		"unknown fact, done":  step("done", "", "", "nobody"),
		"empty say":           say("  \n"),
		"value not said":      say("some people", "party"),
		"value inside number": say("we are 14", "party"),
		"value inside word":   say("room 4a", "party"),
		"tap without choice":  tap("opt-in"),
	} {
		t.Run(name, func(t *testing.T) {
			f := &fake{answers: []answer{bad, say("4 people", "party")}}
			u := newUser(t, f)
			got, _, err := next(t, u, evals.View{})
			if err != nil || got.Say != "4 people" || len(f.systems) != 2 {
				t.Fatalf("calls %d: %+v %v", len(f.systems), got, err)
			}
			if s := u.Stats(); s.InvalidAnswers != 1 || s.ModelCalls != 2 || s.Turns != 1 {
				t.Errorf("%+v", s)
			}

			f = &fake{answers: []answer{bad, bad, done()}}
			u = newUser(t, f)
			got, over, err := next(t, u, evals.View{})
			if err == nil || over || errors.Is(err, evals.ErrUserBudget) || got.Say != "" || len(f.systems) != 2 {
				t.Fatalf("calls %d: %+v %v %v", len(f.systems), got, over, err)
			}
			if s := u.Stats(); s.InvalidAnswers != 2 || s.Turns != 0 || len(s.FactsUsed) != 0 {
				t.Errorf("%+v", s)
			}
		})
	}
}

func TestAValueIsFoundAtWordEdgesAlsoAfterAFalseMatch(t *testing.T) {
	f := &fake{answers: []answer{say("Not a4 but (4).", "party")}}
	got, _, err := next(t, newUser(t, f), evals.View{})
	if err != nil || !slices.Equal(got.Entities, []string{"4"}) || len(f.systems) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestATapIsOnlyForAnOptionOfAnOpenChoice(t *testing.T) {
	options := []evals.OptionFact{{ID: "opt-in", Label: "Inside"}}
	view := evals.View{Open: []evals.ObligationFact{{ID: "ob1", Kind: "choice", Status: "open", Options: options}}}
	for _, choice := range []string{"opt-in", "inside"} {
		got, over, err := next(t, newUser(t, &fake{answers: []answer{tap(choice)}}), view)
		if err != nil || over || got.Tap == nil || got.Tap.Option != choice || got.Say != "" {
			t.Fatalf("%q: %+v %v %v", choice, got, over, err)
		}
	}
	for name, c := range map[string]struct {
		ob     evals.ObligationFact
		choice string
	}{
		"unknown option": {view.Open[0], "outside"},
		"no choice":      {view.Open[0], ""},
		"answered":       {evals.ObligationFact{ID: "ob1", Kind: "choice", Status: "answered", Options: options}, "opt-in"},
		"approval":       {evals.ObligationFact{ID: "ob1", Kind: "approval", Status: "open", Options: options}, "opt-in"},
	} {
		f := &fake{answers: []answer{tap(c.choice), tap(c.choice)}}
		if got, _, err := next(t, newUser(t, f), evals.View{Open: []evals.ObligationFact{c.ob}}); err == nil || got.Tap != nil {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestARateLimitIsRetriedAfter15And30And60SecondsThenAnError(t *testing.T) {
	var slept []time.Duration
	record := func(c *simuser.Config) {
		c.Sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	}
	limited := answer{err: errLimited}
	want := []time.Duration{15 * time.Second, 30 * time.Second, 60 * time.Second}

	f := &fake{answers: []answer{limited, limited, limited, say("hello")}}
	u := newUser(t, f, record)
	if got, _, err := next(t, u, evals.View{}); err != nil || got.Say != "hello" || !slices.Equal(slept, want) {
		t.Fatalf("slept %v: %+v %v", slept, got, err)
	}
	if s := u.Stats(); s.RateLimitRetries != 3 || s.ModelCalls != 4 || s.InvalidAnswers != 0 {
		t.Errorf("%+v", s)
	}

	slept = nil
	f = &fake{answers: []answer{limited, limited, limited, limited, say("hello")}}
	if _, _, err := next(t, newUser(t, f, record), evals.View{}); !errors.Is(err, errLimited) || !slices.Equal(slept, want) || len(f.systems) != 4 {
		t.Fatalf("calls %d, slept %v, %v", len(f.systems), slept, err)
	}

	// Any other error is not retried.
	slept = nil
	broken := errors.New("broken")
	f = &fake{answers: []answer{{err: broken}, say("hello")}}
	if _, _, err := next(t, newUser(t, f, record), evals.View{}); !errors.Is(err, broken) || slept != nil || len(f.systems) != 1 {
		t.Fatalf("calls %d, slept %v, %v", len(f.systems), slept, err)
	}
}

func TestACancelledContextEndsTheWaitAndNoFurtherCallIsMade(t *testing.T) {
	// The default sleeper.
	f := &fake{answers: []answer{{err: errLimited}, say("hello")}}
	u := newUser(t, f, func(c *simuser.Config) { c.Sleep = nil })
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, _, _, err := u.Next(ctx, evals.View{}); !errors.Is(err, context.DeadlineExceeded) || len(f.systems) != 1 || time.Since(started) > 5*time.Second {
		t.Fatalf("calls %d after %v: %v", len(f.systems), time.Since(started), err)
	}

	// An injected sleeper that does not look at the context.
	f = &fake{answers: []answer{{err: errLimited}, say("hello")}}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	u = newUser(t, f, func(c *simuser.Config) {
		c.Sleep = func(context.Context, time.Duration) error { cancel(); return nil }
	})
	if _, _, _, err := u.Next(ctx, evals.View{}); !errors.Is(err, context.Canceled) || len(f.systems) != 1 {
		t.Fatalf("calls %d: %v", len(f.systems), err)
	}
}

func TestTheStepThatCrossesTheBudgetIsSentAndTheNextCallsNothing(t *testing.T) {
	f := &fake{answers: []answer{say("hello"), say("more")}}
	u := newUser(t, f, func(c *simuser.Config) { c.Budget = 10 })
	if got, _, err := next(t, u, evals.View{}); err != nil || got.Say != "hello" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, over, err := next(t, u, evals.View{}); !errors.Is(err, evals.ErrUserBudget) || over || len(f.systems) != 1 {
		t.Fatalf("calls %d: %v %v", len(f.systems), over, err)
	}
	if s := u.Stats(); s.RequestChars+s.AnswerChars < 10 || s.ModelCalls != 1 {
		t.Errorf("%+v", s)
	}

	// An invalid answer that crosses it is not retried, and it is a failure of the simulator, not a spent budget.
	f = &fake{answers: []answer{say(" "), say("more")}}
	u = newUser(t, f, func(c *simuser.Config) { c.Budget = 10 })
	if _, _, err := next(t, u, evals.View{}); err == nil || errors.Is(err, evals.ErrUserBudget) ||
		!strings.Contains(err.Error(), "nothing to say") || len(f.systems) != 1 {
		t.Fatalf("calls %d: %v", len(f.systems), err)
	}

	// A refusal for the rate costs nothing.
	f = &fake{answers: []answer{{err: errLimited}, say("hello")}}
	u = newUser(t, f, func(c *simuser.Config) { c.Budget = 10 })
	if got, _, err := next(t, u, evals.View{}); err != nil || got.Say != "hello" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestThePersonasSpeechChangesTheWordsTheSameWayForTheSameText(t *testing.T) {
	persona := &controlplanev1.PersonaSpec{Speech: &controlplanev1.PersonaSpeech{Fillers: []string{"um,", "well,", "so,"}}}
	text := "I would like to book a table for Ada Lovelace tonight at the usual place by the window please"
	run := func(seed int64, texts ...string) []string {
		var answers []answer
		for _, x := range texts {
			answers = append(answers, say(x, "name"))
		}
		u := newUser(t, &fake{answers: answers}, func(c *simuser.Config) { c.Persona, c.Seed = persona, seed })
		var out []string
		for range texts {
			got, _, err := next(t, u, evals.View{})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got.Say, "Ada Lovelace") || !slices.Equal(got.Entities, []string{"Ada Lovelace"}) {
				t.Errorf("an entity was altered: %+v", got)
			}
			out = append(out, got.Say)
		}
		return out
	}
	got := run(1, text, text)
	if got[0] == text {
		t.Errorf("no speech applied: %q", got[0])
	}
	if got[0] != got[1] {
		t.Errorf("an identical step must stay identical, whatever the turn:\n%q\n%q", got[0], got[1])
	}
	var bySeed, byText bool
	for seed := int64(2); seed < 8; seed++ {
		bySeed = bySeed || run(seed, text)[0] != got[0]
		// Another text of the same shape gets its insertions elsewhere for some seed.
		other := strings.Replace(text, "window", "garden", 1)
		byText = byText || run(seed, other)[0] != strings.Replace(run(seed, text)[0], "window", "garden", 1)
	}
	if !bySeed || !byText {
		t.Errorf("the job seed (%v) and the text (%v) must both change the choice", bySeed, byText)
	}
}
