// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package simuser plays the user of a scenario with a model (DESIGN-PERSONAS-AND-MODEL-USER.md, section 3). The model decides one
// step per turn; code checks it. The package holds no word list of any language: the only natural language is the prompt.
package simuser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
)

// Model is one structured call: an instruction, the data and the schema the answer follows (the shape of models.Models.Propose).
type Model interface {
	Propose(ctx context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error)
}

// Config is what a ModelUser is made of. A ModelUser plays one trial.
type Config struct {
	Model   Model
	Block   evals.UserBlock
	Persona *controlplanev1.PersonaSpec // may be nil
	Seed    int64                       // of the job; it chooses where the persona's speech goes
	// RateLimited says whether an error of the model is a refusal for its rate. Nil: none is.
	RateLimited func(error) bool
	// Sleep waits before a retry. Nil: a timer that ends with the context.
	Sleep func(context.Context, time.Duration) error
	// Budget is the most characters of requests plus answers of the trial; 0: no limit.
	Budget int
	// Rules are the behaviour rules in place of BuiltinRules; empty: the built-in ones. The answer contract and schema always follow them.
	Rules string
}

// Stats is what a ModelUser did in its trial.
type Stats struct {
	Turns            int // valid steps decided, done included
	ModelCalls       int // every call, refused ones included
	InvalidAnswers   int
	RateLimitRetries int
	FactsUsed        []string // ids of the facts in the steps, sorted
	RequestChars     int      // of the calls charged to the budget: all but those refused for the rate
	AnswerChars      int
}

// The waits before the retries of a call refused for its rate.
var rateWaits = [...]time.Duration{15 * time.Second, 30 * time.Second, 60 * time.Second}

// attempts is how often a turn asks for a valid answer.
const attempts = 2

// ModelUser is a user played by a model.
type ModelUser struct {
	c      Config
	system string
	facts  map[string]evals.UserFact

	mu    sync.Mutex // guards stats and used
	stats Stats
	used  map[string]bool
}

// New returns the user of one trial.
func New(c Config) (*ModelUser, error) {
	if c.Model == nil {
		return nil, errors.New("model user: a model is required")
	}
	if c.RateLimited == nil {
		c.RateLimited = func(error) bool { return false }
	}
	if c.Sleep == nil {
		c.Sleep = sleep
	}
	u := &ModelUser{c: c, system: systemPrompt(c.Rules, c.Block, c.Persona), facts: map[string]evals.UserFact{}, used: map[string]bool{}}
	for _, f := range c.Block.Facts {
		u.facts[f.ID] = f
	}
	return u, nil
}

// Next implements evals.SimulatedUser. A model user has no branches. When the budget is used up it returns evals.ErrUserBudget
// without calling the model.
func (u *ModelUser) Next(ctx context.Context, v evals.View) (evals.Utterance, string, bool, error) {
	data := userPrompt(v)
	var invalid error
	prompt := data
	for range attempts {
		raw, err := u.ask(ctx, prompt)
		if err != nil {
			// A spent budget does not hide an answer that was refused: that is a failure of the simulator.
			if invalid != nil && errors.Is(err, evals.ErrUserBudget) {
				return evals.Utterance{}, "", false, fmt.Errorf("model user: no budget to retry an invalid answer: %w", invalid)
			}
			return evals.Utterance{}, "", false, fmt.Errorf("model user: %w", err)
		}
		d, err := u.read(raw, v)
		if err != nil {
			invalid = err
			prompt = data + refusal(err)
			u.count(func(s *Stats) { s.InvalidAnswers++ })
			continue
		}
		u.count(func(s *Stats) {
			s.Turns++
			for _, id := range d.facts {
				u.used[id] = true
			}
		})
		return d.step, "", d.done, nil
	}
	return evals.Utterance{}, "", false, fmt.Errorf("model user: %d invalid answers: %w", attempts, invalid)
}

// Stats returns what was done so far.
func (u *ModelUser) Stats() Stats {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.stats
	s.FactsUsed = slices.Sorted(maps.Keys(u.used))
	return s
}

func (u *ModelUser) count(change func(*Stats)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	change(&u.stats)
}

// ask makes one call, again after each wait while the model refuses it for its rate. A call is started only while the budget has
// room, so the one that crosses it still counts.
func (u *ModelUser) ask(ctx context.Context, data string) (json.RawMessage, error) {
	for retry := 0; ; retry++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if s := u.Stats(); u.c.Budget > 0 && s.RequestChars+s.AnswerChars >= u.c.Budget {
			return nil, evals.ErrUserBudget
		}
		u.count(func(s *Stats) { s.ModelCalls++ })
		raw, err := u.c.Model.Propose(ctx, u.system, data, json.RawMessage(answerSchema))
		limited := err != nil && u.c.RateLimited(err)
		if !limited {
			u.count(func(s *Stats) {
				s.RequestChars += utf8.RuneCountInString(u.system) + utf8.RuneCountInString(data) + utf8.RuneCountInString(answerSchema)
				s.AnswerChars += utf8.RuneCount(raw)
			})
		}
		switch {
		case err == nil:
			return raw, nil
		case !limited || retry == len(rateWaits):
			return nil, fmt.Errorf("ask the model: %w", err)
		}
		if err := u.c.Sleep(ctx, rateWaits[retry]); err != nil {
			return nil, fmt.Errorf("wait for the rate limit: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		u.count(func(s *Stats) { s.RateLimitRetries++ })
	}
}

// decision is a valid answer of the model.
type decision struct {
	step  evals.Utterance
	done  bool
	facts []string
}

// read checks an answer against the facts and what the user can see.
func (u *ModelUser) read(raw json.RawMessage, v evals.View) (decision, error) {
	var a struct {
		Action    string   `json:"action"`
		Text      string   `json:"text"`
		Choice    string   `json:"choice"`
		FactsUsed []string `json:"facts_used"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return decision{}, fmt.Errorf("the answer is not the object asked for: %w", err)
	}
	for _, id := range a.FactsUsed {
		if _, ok := u.facts[id]; !ok {
			return decision{}, fmt.Errorf("unknown fact %q", id)
		}
	}
	switch a.Action {
	case "done":
		return decision{done: true}, nil
	case "tap":
		choice := strings.TrimSpace(a.Choice)
		if !offered(v.Open, choice) {
			return decision{}, fmt.Errorf("no open choice has the option %q", choice)
		}
		return decision{step: evals.Utterance{Tap: &evals.Tap{Option: choice}}}, nil
	case "say":
		return u.say(strings.TrimSpace(a.Text), a.FactsUsed, v)
	}
	return decision{}, fmt.Errorf("unknown action %q", a.Action)
}

// say checks the numbers of the text and that each fact the model lists is in it, and writes the text as the persona speaks. The
// facts used are all those in the text, listed or not.
func (u *ModelUser) say(text string, listed []string, v evals.View) (decision, error) {
	if text == "" {
		return decision{}, errors.New("nothing to say")
	}
	if n, ok := uncovered(text, sources(u.c.Block, v)); ok {
		return decision{}, fmt.Errorf("the number %q is not written as in your facts or in what you were told", n)
	}
	var ids, entities []string
	// The entities are in the order of the facts of the spec.
	for _, f := range u.c.Block.Facts {
		found, ok := wordingIn(text, f)
		switch {
		case ok:
			ids, entities = append(ids, f.ID), append(entities, found)
		case slices.Contains(listed, f.ID):
			return decision{}, fmt.Errorf("the text does not state fact %q as given", f.ID)
		}
	}
	// The seed follows the model's own words, not the turn: an identical step stays identical, so the stop rule for a user that
	// repeats itself still sees it.
	h := fnv.New64a()
	_, _ = h.Write([]byte(text))
	seed := u.c.Seed ^ int64(h.Sum64()) //nolint:gosec // G115: any bits make a seed
	said := personas.Apply(text, entities, u.c.Persona.GetSpeech(), seed)
	return decision{step: evals.Utterance{Say: said, Entities: entities}, facts: ids}, nil
}

// sources are the texts whose numbers the user may say: what the spec gives the person and what the person was shown.
func sources(b evals.UserBlock, v evals.View) []string {
	out := []string{b.Goal}
	for _, f := range b.Facts {
		out = append(append(out, f.Value), f.Say...)
	}
	for _, a := range b.Approvals {
		out = append(append(out, a.Answer), a.Say...)
	}
	for _, e := range v.Transcript.Agent() {
		out = append(out, e.Text)
	}
	for _, ob := range v.Open {
		if ob.Kind != "choice" || ob.Status != "open" {
			continue
		}
		for _, o := range ob.Options {
			out = append(out, o.ID, o.Label)
		}
	}
	for _, s := range v.Surfaces {
		out = append(out, s.Fallback)
	}
	return out
}

// offered says whether an open choice has the option, by id or label, as a tap is carried out.
func offered(open []evals.ObligationFact, choice string) bool {
	for _, ob := range open {
		if ob.Kind != "choice" || ob.Status != "open" || choice == "" {
			continue
		}
		for _, o := range ob.Options {
			if strings.EqualFold(o.ID, choice) || strings.EqualFold(o.Label, choice) {
				return true
			}
		}
	}
	return false
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
