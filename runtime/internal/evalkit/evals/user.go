// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"context"
	"hash/fnv"
	"math/rand"
	"strings"
	"time"
	"unicode"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
)

// Entry is one message of a transcript.
type Entry struct {
	Seq    int       `json:"seq"`
	Role   string    `json:"role"` // "user" or "agent"
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	Intent string    `json:"intent,omitempty"` // the label of a user utterance
	Branch string    `json:"branch,omitempty"` // the branch that produced it
	// Raised is set on an "event" entry: the kind of obligation the agent raised ("choice" or
	// "approval"). Events are not messages; Agent() skips them.
	Raised string `json:"raised,omitempty"`
}

// Transcript is the conversation so far, in order.
type Transcript []Entry

// Agent returns the agent's messages.
func (t Transcript) Agent() []Entry {
	var out []Entry
	for _, e := range t {
		if e.Role == "agent" {
			out = append(out, e)
		}
	}
	return out
}

// User plays the user of a scenario. Next returns the next utterance and whether
// there is one; false ends the conversation from the user's side. A scripted user
// and a model-played persona implement it alike.
type User interface {
	Next(t Transcript) (Utterance, string, bool)
}

// View is what a simulated user is shown when it is asked for its next step: the conversation so
// far, the obligations that are open and the surfaces it was shown.
type View struct {
	Transcript Transcript
	Open       []ObligationFact
	Surfaces   []SurfaceFact
}

// SimulatedUser plays the user of a scenario from what it can see, and may fail, for example when a
// model behind it does. done means there is no further step: a step returned with it is ignored.
type SimulatedUser interface {
	Next(ctx context.Context, v View) (step Utterance, branch string, done bool, err error)
}

// Simulated lets a User be asked as a SimulatedUser: it is given the transcript and never fails.
func Simulated(u User) SimulatedUser { return simulated{u} }

type simulated struct{ user User }

func (s simulated) Next(_ context.Context, v View) (Utterance, string, bool, error) {
	step, branch, ok := s.user.Next(v.Transcript)
	return step, branch, !ok, nil
}

// ScriptedUser follows the spec: the start utterance, then each branch whose condition
// holds, once. Modifiers are applied with the seed of the spec, so a run is repeatable.
type ScriptedUser struct {
	spec    Spec
	started bool
	fired   map[string]bool
	state   map[string]int // what the inspection last showed, for the branches that wait for a state
	speech  *controlplanev1.PersonaSpeech
}

// Speaks gives the user the persona it plays. Only its speech has an effect on a script: the fillers and self-corrections are put
// into what is said, not into what is typed or raced. Nil changes nothing.
func (u *ScriptedUser) Speaks(p *controlplanev1.PersonaSpec) { u.speech = p.GetSpeech() }

// speechSalt keeps the seed of the speech apart from other uses of the same words.
const speechSalt = "robotelos.scripted.speech.v1"

// speechSeed follows the spec and the words, so a run is repeatable and the same words are said the same way.
func speechSeed(specID, text string) int64 {
	words := fnv.New64a()
	_, _ = words.Write([]byte(text))
	h := fnv.New64a()
	_, _ = h.Write([]byte(specID + "\x00" + speechSalt + "\x00"))
	_, _ = h.Write(words.Sum(nil))
	return int64(h.Sum64()) //nolint:gosec // G115: any bits make a seed
}

// NewScriptedUser returns a user that plays the spec.
func NewScriptedUser(spec Spec) *ScriptedUser {
	return &ScriptedUser{spec: spec, fired: map[string]bool{}}
}

// Next implements User. The returned string is the id of the branch ("" for the start).
func (u *ScriptedUser) Next(t Transcript) (Utterance, string, bool) {
	if !u.started {
		u.started = true
		return u.modify(u.spec.Start, 0), "", true
	}
	agent := t.Agent()
	for i, b := range u.spec.Branches {
		if u.fired[b.ID] {
			continue
		}
		if u.holds(b.When, agent, t) {
			u.fired[b.ID] = true
			return u.modify(b.Then, i+1), b.ID, true
		}
	}
	return Utterance{}, "", false
}

// SetState gives the user what the inspection of the target shows now.
func (u *ScriptedUser) SetState(counts map[string]int) { u.state = counts }

// AwaitsState says whether a branch that has not fired waits for a state of the system: only then the runner has to inspect between turns.
func (u *ScriptedUser) AwaitsState() bool {
	for _, b := range u.spec.Branches {
		if !u.fired[b.ID] && b.When.State != nil {
			return true
		}
	}
	return false
}

// StateHolds says whether the state of one of the branches that wait for one has been reached.
func (u *ScriptedUser) StateHolds() bool {
	for _, b := range u.spec.Branches {
		if !u.fired[b.ID] && b.When.State != nil && u.state[b.When.State.Key] >= b.When.State.AtLeast {
			return true
		}
	}
	return false
}

func (u *ScriptedUser) holds(c Condition, agent []Entry, all Transcript) bool {
	if s := c.State; s != nil && u.state[s.Key] < s.AtLeast {
		return false
	}
	if c.AgentRaised != "" {
		found := false
		for _, e := range all {
			found = found || (e.Role == "event" && e.Raised == c.AgentRaised)
		}
		if !found {
			return false
		}
	}
	if c.AfterAgentMessage > 0 && len(agent) < c.AfterAgentMessage {
		return false
	}
	if c.AgentSaidContains != "" {
		found := false
		for _, e := range agent {
			found = found || strings.Contains(strings.ToLower(e.Text), strings.ToLower(c.AgentSaidContains))
		}
		return found
	}
	return true
}

// modify writes the words of the utterance the way this user does. Taps, hang-ups, returns and
// pauses have no words and stay as they are.
func (u *ScriptedUser) modify(x Utterance, salt int) Utterance {
	words := func(s string, salt int) string {
		if s == "" {
			return ""
		}
		return ApplyModifiersProtecting(s, u.spec.Modifiers, salt, x.Entities)
	}
	x.Say = words(x.Say, salt)
	if x.Say != "" {
		x.Say = personas.Apply(x.Say, x.Entities, u.speech, speechSeed(u.spec.ID, x.Say))
	}
	x.Type = words(x.Type, salt)
	if len(x.Race) > 0 {
		steps := make([]RaceStep, len(x.Race))
		for i, st := range x.Race {
			st.Say = words(st.Say, salt+i)
			st.Type = words(st.Type, salt+i)
			steps[i] = st
		}
		x.Race = steps
	}
	return x
}

// ApplyModifiers writes text the way a less cooperative user would. It is
// deterministic: the same text, modifiers and salt always give the same result.
func ApplyModifiers(text string, mods []Modifier, salt int) string {
	return ApplyModifiersProtecting(text, mods, salt, nil)
}

// typos swaps two neighbouring letters in about rate of the words that have at least
// four letters, as fast typing does, and leaves the words that carry a value alone.
func typos(text string, rate float64, seed int64, prot protection) string {
	rng := rand.New(rand.NewSource(seed))
	words := strings.Fields(text)
	for i, w := range words {
		r := []rune(w)
		if len(r) < 4 || prot.holds(w) || rng.Float64() >= rate {
			continue
		}
		j := 1 + rng.Intn(len(r)-2) // never the first or the last letter
		if unicode.IsLetter(r[j]) && unicode.IsLetter(r[j+1]) {
			r[j], r[j+1] = r[j+1], r[j]
			words[i] = string(r)
		}
	}
	return strings.Join(words, " ")
}
