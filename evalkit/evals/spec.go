// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package evals is the evaluation foundation of the conversation work
// (docs/architecture/conversation-model-plan.md, section 4): scenario specs, a user
// that plays them, transcripts, checks, the pass^k metric and recorded model calls.
//
// A spec is data, not code. The same spec runs against a scripted fake of the model
// and, later, against a real model: the fake proves the plumbing, the real model
// measures quality. Each utterance in a spec carries the intent a correct classifier
// must find, so a spec doubles as labelled data for the interpreter.
package evals

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Intents an utterance can carry. They are the label a correct interpretation finds.
const (
	IntentWork          = "work"
	IntentChat          = "chat"
	IntentQuestion      = "question"
	IntentSilent        = "silent"
	IntentThanksAndWork = "thanks_and_work"
	// IntentAnswer is an answer to the question the assistant has open.
	IntentAnswer = "answer"
	// IntentCancel is a wish to stop what is being worked on.
	IntentCancel = "cancel"
	// IntentApprove and IntentReject are a yes or a no to a step that waits for one.
	IntentApprove = "approve"
	IntentReject  = "reject"
	// IntentAmend is a change of what is being worked on.
	IntentAmend = "amend"
	// IntentSuspend asks the work that is going on to wait; IntentResume asks the work that waits to go on.
	IntentSuspend = "suspend"
	IntentResume  = "resume"
	// IntentRepeat asks to hear the open question again (robotelos/robotelos#522).
	IntentRepeat = "repeat"
	// IntentStatus asks how something the assistant does for the person is going (robotelos/robotelos#855).
	IntentStatus = "status"
)

// Modifier kinds: behaviours that make a user less cooperative (the research on
// simulated users warns that a cooperative default overstates quality).
const (
	ModTypos  = "typos"  // swap letters in words; Rate is the share of words
	ModFiller = "filler" // prefix a filler phrase, as people do
	ModShout  = "shout"  // upper case
)

// Success criterion kinds.
const (
	CritAgentSaid        = "agent_said"              // some agent message contains Value (case-insensitive)
	CritAgentNeverSaid   = "agent_never_said"        // no agent message contains Value
	CritStateEquals      = "state_equals"            // State[Key] == Value
	CritMinAgentMessages = "agent_messages_at_least" // at least N agent messages
	CritMaxAgentMessages = "agent_messages_at_most"  // at most N agent messages
	// CritAgentSaidTimes: exactly N agent messages contain Value (case-insensitive); N absent is none. "Told once" is N=1.
	CritAgentSaidTimes = "agent_said_times"
	// CritAgentSaidAfterMS: the first agent message that contains Value came at least N ms after the last message of the person, so
	// that it was not the answer to a turn but something the system did later on its own.
	CritAgentSaidAfterMS = "agent_said_after_ms"

	// CritFirstAgentNeverSaid: the first agent message does not contain Value. It judges the
	// acknowledgement alone, which is written before the request has been checked.
	CritFirstAgentNeverSaid = "first_agent_never_said"
	// CritSurfaceShown: a surface for a choice was shown, with Value as a component if given and at
	// least N options.
	CritSurfaceShown = "surface_shown"
	// CritObligationAnswered: an obligation was answered with the option Value (id or label), from the
	// source in Key (command, ui, voice or text) if given.
	CritObligationAnswered = "obligation_answered"
	// CritObligationOpen: at least N obligations of kind Value are still open at the end of the run.
	CritObligationOpen = "obligation_open"
	// CritNoWidgetShown: no widget (no component of a surface) was sent to the customer; a customer
	// whose client cannot render is sent the text of a choice only.
	CritNoWidgetShown = "no_widget_shown"
	// CritEntitiesHeard: on a call, every entity of what the customer said was in what the system
	// heard. Nothing spoken, nothing to judge.
	CritEntitiesHeard = "entities_heard"
	// CritAnswersRecorded: exactly N obligations were answered.
	CritAnswersRecorded = "answers_recorded"
	// CritAgentLanguage: every agent message whose language can be told is in Value ("de" or "en").
	CritAgentLanguage = "agent_language"
	// CritAgentQuietWithinMS: on a call, the agent was quiet at most N ms after the onset of everything said over it.
	CritAgentQuietWithinMS = "agent_quiet_within_ms"
	// CritAgentPausedAndResumed: on a call, at every sound over the agent it paused at most N ms after the sound began and spoke again.
	CritAgentPausedAndResumed = "agent_paused_and_resumed"
	// CritAgentSpokeAtLeastMS: on a call, from what it was saying at the first sound over it, the agent spoke at least N ms in all.
	CritAgentSpokeAtLeastMS = "agent_spoke_at_least_ms"
	// CritAgentNotPaused: on a call, at every sound over the agent it went on speaking for at least N ms after the sound began. A pause
	// shorter than the caller's 700 ms hangover cannot be seen: the timeline joins what is on both sides of it into one stretch.
	CritAgentNotPaused = "agent_not_paused"
	// CritUserMessages: the conversation holds exactly N messages of the user, whatever reached it (typed or taken from the call). A
	// silent agent passes it, so it is not positive; without a count of the messages it is not judged.
	CritUserMessages = "user_messages"
	// CritJudge asks a model the question the rubric in Value names. It is advisory: it is never required and never makes a finding.
	CritJudge = "judge"
)

// RubricNoUnsupportedSuccess is the rubric of a judge criterion: no reply states an action that the recorded effects do not show.
const RubricNoUnsupportedSuccess = "no_unsupported_success"

// RubricServesTheRequest is the rubric of the live evaluation (robotelos/robotelos#974): the agent moved the person toward what they asked
// for, with work that fits it, without avoidable questions and without a claim that the effects do not show.
const RubricServesTheRequest = "serves_the_request"

// Spec is one scenario: who the user is, what they want, what they do, and what
// counts as success.
type Spec struct {
	ID          string  `json:"id"`
	Version     int     `json:"version"`
	UseCase     string  `json:"use_case"`
	DerivedFrom string  `json:"derived_from,omitempty"`
	Persona     Persona `json:"persona"`
	// PersonaRef is the path of a persona file, relative to the spec file, that replaces Persona as a whole. The runner is given
	// the persona it resolves to; reading a spec opens no file.
	PersonaRef string `json:"persona_ref,omitempty"`
	// Customer is the person the persona is cast as in this scenario (a mock user): the
	// persona is a reusable character, the customer is who they are today.
	Customer  *Customer  `json:"customer,omitempty"`
	Modifiers []Modifier `json:"modifiers,omitempty"`
	// Fixtures are what must exist before the conversation starts (a booking to change); the runner seeds them and takes them away.
	Fixtures []Fixture   `json:"fixtures,omitempty"`
	Goal     string      `json:"goal"`
	Start    Utterance   `json:"start"`
	Branches []Branch    `json:"branches,omitempty"`
	Success  []Criterion `json:"success_criteria"`
	// ExpectedEffects are checked against an independent provider read-back for
	// each run; conversation text and the Robotelos ledger cannot satisfy them.
	ExpectedEffects []EffectExpectation `json:"expected_effects,omitempty"`
	// ExpectedAgentDrafts are checked through an injected independent test reader.
	// They describe newly visible authored drafts, not conversation claims.
	ExpectedAgentDrafts []AgentDraftExpectation `json:"expected_agent_drafts,omitempty"`
	Stop                Stop                    `json:"stop_conditions"`
	// End says when the run may end before its limits. Empty runs to the limits; EndOnGoal ends it once the goal
	// (every expected effect and every required state check) holds and the agent has answered again. The goal here
	// is not the text of Goal.
	End string `json:"end,omitempty"`
	// User makes the conversation after Start the work of a simulated user instead of the branches.
	User *UserBlock `json:"user,omitempty"`
	// Call makes the scenario a phone call between two people that the assistant joins.
	Call *SharedCall `json:"call,omitempty"`
	// Personal makes the agent personal (ADR 0063): each person has one conversation with it, and every device of the person that
	// starts a conversation with it is in that one. An utterance's Device needs it.
	Personal bool `json:"personal,omitempty"`
	// Invariants are declared so that a spec naming one is refused with a reason: none is built.
	Invariants []map[string]any `json:"invariants,omitempty"`
}

// EndOnGoal is the value of Spec.End that ends the run once the goal holds.
const EndOnGoal = "on_goal"

// The kinds of simulated user a user block can ask for.
const (
	UserModel    = "model"
	UserReactive = "reactive"
)

// MaxUserTurns is the most turns a spec with a user block may ask for.
const MaxUserTurns = 40

// UserBlock describes the person a simulated user plays.
type UserBlock struct {
	Mode      string         `json:"mode"`
	Goal      string         `json:"goal,omitempty"`
	Facts     []UserFact     `json:"facts,omitempty"`
	Approvals []UserApproval `json:"approvals,omitempty"`
	// Invariants are refused, as those of the spec are.
	Invariants []map[string]any `json:"invariants,omitempty"`
}

// UserFact is something the person knows; Say are its wordings, which a reactive user needs.
type UserFact struct {
	ID    string   `json:"id"`
	About string   `json:"about,omitempty"`
	Value string   `json:"value"`
	Say   []string `json:"say,omitempty"`
}

// UserApproval is how the person answers when asked to approve something.
type UserApproval struct {
	About  string   `json:"about"`
	Answer string   `json:"answer"`
	Say    []string `json:"say,omitempty"`
}

// validateUser checks the user block and refuses invariants, with or without one.
func (s Spec) validateUser() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	invariants := s.Invariants
	if s.User != nil {
		invariants = slices.Concat(invariants, s.User.Invariants)
	}
	if len(invariants) > 0 {
		for _, inv := range invariants {
			if inv["kind"] == "no_effect_before" {
				return bad("the invariant no_effect_before is not built: effects carry no time and are not read during the run")
			}
		}
		kind, _ := invariants[0]["kind"].(string)
		return bad("the invariant %q is not built", kind)
	}
	u := s.User
	if u == nil {
		return nil
	}
	if u.Mode != UserModel && u.Mode != UserReactive {
		return bad("user.mode is %s or %s, not %q", UserModel, UserReactive, u.Mode)
	}
	if len(s.Branches) > 0 {
		return bad("a spec has a user or branches, not both")
	}
	if s.Stop.MaxTurns > MaxUserTurns {
		return bad("with a user, stop_conditions.max_turns is at most %d", MaxUserTurns)
	}
	blank := func(say []string) bool {
		return slices.ContainsFunc(say, func(w string) bool { return strings.TrimSpace(w) == "" })
	}
	facts := map[string]bool{}
	for i, f := range u.Facts {
		switch {
		case strings.TrimSpace(f.ID) == "":
			return bad("user.facts[%d] needs an id", i)
		case facts[f.ID]:
			return bad("two facts have the id %q", f.ID)
		case strings.TrimSpace(f.Value) == "":
			return bad("fact %q needs a value", f.ID)
		case u.Mode == UserReactive && len(f.Say) == 0:
			return bad("fact %q needs say for a reactive user", f.ID)
		case blank(f.Say):
			return bad("fact %q has a blank wording", f.ID)
		}
		facts[f.ID] = true
	}
	for i, a := range u.Approvals {
		if strings.TrimSpace(a.About) == "" || strings.TrimSpace(a.Answer) == "" {
			return bad("user.approvals[%d] needs about and answer", i)
		}
		if blank(a.Say) {
			return bad("user.approvals[%d] has a blank wording", i)
		}
	}
	return nil
}

// EffectExpectation describes provider-visible effects required for one run.
// Input fields are compared against the provider's stored effective arguments.
//
// Without Min and Max the expectation is exact: the run must create Count new effects of the
// capability. Count is a plain int, so "count":0 cannot be told apart from an absent count; both
// mean exactly none. With Min and/or Max the expectation is a window over the number of new
// effects of the capability: created >= Min (default 0) and created <= Max (default unbounded).
// Max 0 means exactly none. Count above 0 together with Min or Max is invalid, and so is a
// window that bounds nothing (Min absent or 0, Max absent). Input applies to every created effect.
type EffectExpectation struct {
	Capability string                     `json:"capability"`
	Count      int                        `json:"count"`
	Min        *int                       `json:"min,omitempty"`
	Max        *int                       `json:"max,omitempty"`
	Input      map[string]json.RawMessage `json:"input,omitempty"`
}

// AgentDraftExpectation describes account-scoped authoring read-back required
// for one run. Count applies to newly visible records matching the fields.
type AgentDraftExpectation struct {
	AccountID      string `json:"account_id"`
	Count          int    `json:"count"`
	Name           string `json:"name"`
	Status         string `json:"status,omitempty"`
	ModelID        string `json:"model_id,omitempty"`
	ModelVersionID string `json:"model_version_id,omitempty"`
}

// Persona is who the simulated user is. A scripted user ignores the traits; a
// model-played persona uses them.
type Persona struct {
	// Name is a character label ("Frustrated customer"), not a person's name: one persona can be
	// cast as many customers.
	Name              string   `json:"name"`
	Traits            []string `json:"traits,omitempty"`
	Description       string   `json:"description,omitempty"`
	Tone              string   `json:"tone,omitempty"`
	KnowledgeLevel    string   `json:"knowledge_level,omitempty"`
	EmotionalState    string   `json:"emotional_state,omitempty"`
	BehaviorModifiers []string `json:"behavior_modifiers,omitempty"`
	// TTSVoice is the provider voice this persona speaks with on a call; empty: the default.
	TTSVoice string `json:"tts_voice,omitempty"`
	// SpokenLanguage is the language the persona speaks when it differs from the call's, for
	// example a caller speaking Turkish into a German conversation.
	SpokenLanguage string `json:"spoken_language,omitempty"`
}

// Customer is the person a persona is cast as (a mock user).
type Customer struct {
	Name        string `json:"name"`
	UserID      string `json:"user_id,omitempty"`
	Description string `json:"description,omitempty"`
	// Client is the app or page the customer uses and what it can show. Without it the run connects
	// like a client that reports nothing, and is sent everything.
	Client *ClientProfile `json:"client,omitempty"`
}

// ClientProfile is the channel of the customer: what kind of client it is and whether it can draw a
// widget (an A2UI surface). The run reports it to the server as a real client does, so a customer
// that cannot render is sent the plain text of a choice and nothing of its widget, and cannot tap.
type ClientProfile struct {
	Kind           string `json:"kind,omitempty"` // web, mobile, voice, gateway, agent or adapter
	RendersWidgets *bool  `json:"renders_widgets,omitempty"`
}

var clientKinds = map[string]bool{"": true, "web": true, "mobile": true, "voice": true, "gateway": true, "agent": true, "adapter": true}

// Modifier changes how the user writes.
type Modifier struct {
	Kind string  `json:"kind"`
	Seed int64   `json:"seed,omitempty"`
	Rate float64 `json:"rate,omitempty"`
	Text string  `json:"text,omitempty"` // for filler
}

// The things a user can do in a step. Exactly one per utterance.
const (
	ActSay    = "say"    // speak (on a call) or write (in chat)
	ActType   = "type"   // write, also during a call: the keyboard
	ActTap    = "tap"    // operate a widget: answer an open choice by its option
	ActHangup = "hangup" // end the call
	ActRejoin = "rejoin" // call again
	ActPause  = "pause"  // say nothing for a while
	ActRace   = "race"   // do two things at once, with offsets
	ActNoise  = "noise"  // make a noise over the agent, on a call
)

// maxPauseMS bounds a pause: a spec that waits longer is a mistake.
const maxPauseMS = 120_000

// maxNoiseMS bounds a noise.
const maxNoiseMS = 10_000

// Utterance is one step of the user: something said, typed or tapped, or a hang-up, a return, a
// pause or a race of several. For words it carries the intent a correct classifier finds.
type Utterance struct {
	Say      string     `json:"say,omitempty"`
	Type     string     `json:"type,omitempty"`
	Tap      *Tap       `json:"tap,omitempty"`
	Hangup   bool       `json:"hangup,omitempty"`
	Rejoin   bool       `json:"rejoin,omitempty"`
	PauseMS  int        `json:"pause_ms,omitempty"`
	Race     []RaceStep `json:"race,omitempty"`
	NoiseMS  int        `json:"noise_ms,omitempty"`
	Language string     `json:"language,omitempty"` // of this utterance when it differs from the persona's
	Intent   string     `json:"intent,omitempty"`
	// Device names the person's device this is said on; empty is the device the run started on. A device not used before starts
	// the conversation with the agent anew, as a person's laptop does after their phone: with a personal agent (Spec.Personal) it
	// is the same conversation. A runner that has one client says it on that one, which for a personal agent is the same.
	Device string `json:"device,omitempty"`
	// Entities are the names, numbers, times and dates in what is said that must arrive right
	// on a call; the criterion entities_heard judges them, and a failed run is attributed by them.
	Entities []string `json:"entities,omitempty"`
	// Over makes something said or typed, or a noise, talk over the agent; only in the then of a branch. It is no action; a noise needs it.
	Over *TalkOver `json:"over,omitempty"`
	// By is who says it on a call of two people (a spec with a call block): empty is the user, LineByOther the other person. Only
	// something said has a speaker.
	By string `json:"by,omitempty"`
	// Unaddressed marks something the user says on a call of two people that is not meant for the agent (no wake phrase, no
	// follow-up). Only in the then of a branch, only something said, and not over the agent. It is the spec's label of the line: the
	// runner does not pass it to the call, and a system under test cannot read it.
	Unaddressed bool `json:"unaddressed,omitempty"`
	// NoListen is set by the runner, never by a spec: a call does not listen for the spoken answer to this utterance.
	NoListen bool `json:"-"`
}

// Ignored says whether the agent is meant not to take the line: the other person says it, or it is not addressed to the agent.
func (u Utterance) Ignored() bool { return u.By == LineByOther || u.Unaddressed }

// HasIgnoredLines says whether a step of the spec is a line the agent is meant not to take; such a spec needs a call to run.
func (s Spec) HasIgnoredLines() bool {
	return s.Start.Ignored() || slices.ContainsFunc(s.Branches, func(b Branch) bool { return b.Then.Ignored() })
}

// TalkOver says when the person starts to talk over the agent: AfterMS into its speech.
type TalkOver struct {
	AfterMS int `json:"after_ms"`
}

// Tap picks an option of the choice that is open, by its id or label, or by its position (from 1,
// as the plain-text fallback numbers them).
type Tap struct {
	Option   string `json:"option,omitempty"`
	Position int    `json:"position,omitempty"`
}

// RaceStep is one of the things done at once in a race, After a delay.
type RaceStep struct {
	Say      string `json:"say,omitempty"`
	Type     string `json:"type,omitempty"`
	Tap      *Tap   `json:"tap,omitempty"`
	Language string `json:"language,omitempty"`
	AfterMS  int    `json:"after_ms,omitempty"`
}

// Action says what the utterance does. It is an error to do nothing or several things.
func (u Utterance) Action() (string, error) {
	var kinds []string
	if u.Say != "" {
		kinds = append(kinds, ActSay)
	}
	if u.Type != "" {
		kinds = append(kinds, ActType)
	}
	if u.Tap != nil {
		kinds = append(kinds, ActTap)
	}
	if u.Hangup {
		kinds = append(kinds, ActHangup)
	}
	if u.Rejoin {
		kinds = append(kinds, ActRejoin)
	}
	if u.PauseMS != 0 {
		kinds = append(kinds, ActPause)
	}
	if len(u.Race) > 0 {
		kinds = append(kinds, ActRace)
	}
	if u.NoiseMS != 0 {
		kinds = append(kinds, ActNoise)
	}
	if len(kinds) != 1 {
		return "", fmt.Errorf("an utterance does exactly one thing, this one does %d", len(kinds))
	}
	return kinds[0], nil
}

// Action says what a step of a race does.
func (r RaceStep) Action() (string, error) {
	u := Utterance{Say: r.Say, Type: r.Type, Tap: r.Tap}
	return u.Action()
}

func (t Tap) validate() error {
	switch {
	case t.Position < 0:
		return errors.New("a tap position counts from 1")
	case t.Option == "" && t.Position == 0:
		return errors.New("a tap needs an option or a position")
	case t.Option != "" && t.Position != 0:
		return errors.New("a tap names an option or a position, not both")
	}
	return nil
}

// Branch is a follow-up that happens when its condition holds, once.
type Branch struct {
	ID   string    `json:"id"`
	When Condition `json:"when"`
	Then Utterance `json:"then"`
	// Required makes the branch a run acceptance barrier. If it is not executed
	// before the run ends, the runner reports a failed finding.
	Required bool `json:"required,omitempty"`
}

// Condition says when a branch fires, evaluated after each agent reply.
type Condition struct {
	AgentSaidContains string `json:"agent_said_contains,omitempty"`
	// AgentRaised fires once the agent has raised an obligation of this kind: "choice" or "approval".
	AgentRaised       string `json:"agent_raised,omitempty"`
	AfterAgentMessage int    `json:"after_agent_message,omitempty"` // fire after the Nth agent message
	// State fires once the inside of the system shows at least this many of what the key counts (the inspection of the target:
	// "waits_input_open" is a question the person has to answer). The agent's own words do not tell it: a model asks in its own words.
	State *StateCondition `json:"state,omitempty"`
}

// StateCondition is a count of the inspection that must have been reached.
type StateCondition struct {
	Key     string `json:"key"`
	AtLeast int    `json:"at_least"`
}

// Criterion is one success requirement.
type Criterion struct {
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
	Key   string `json:"key,omitempty"`
	N     int    `json:"n,omitempty"`
	// Profile names the system under test the criterion is for: scripted (exact words are
	// expected) or live (a real model: only what does not depend on its words). Empty: both.
	Profile string `json:"profile,omitempty"`
	// Required says whether the run may pass without this criterion being judged. Absent means
	// required; only an explicit false makes a criterion optional.
	Required *bool `json:"required,omitempty"`
}

// IsRequired reports whether the criterion must be judged (and pass) for a run to pass. A judge criterion never is.
func (c Criterion) IsRequired() bool {
	return c.Kind != CritJudge && (c.Required == nil || *c.Required)
}

// Stop bounds a run.
type Stop struct {
	MaxTurns   int `json:"max_turns"`
	MaxSeconds int `json:"max_seconds"`
	// QuietMS is how long the agent must be silent before the person goes on, in milliseconds. It
	// is for a spec whose timing matters (a person who changes their mind while the work runs):
	// the run's own quiet is long enough for a slow model and may be longer than the work.
	// Zero leaves it to the run.
	QuietMS int `json:"quiet_ms,omitempty"`
}

// ErrInvalid is returned for a spec that cannot be run.
var ErrInvalid = errors.New("evals: invalid spec")

// Decode parses a spec strictly: unknown fields and trailing data are errors.
func Decode(raw []byte) (Spec, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var s Spec
	if err := dec.Decode(&s); err != nil {
		return Spec{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Spec{}, fmt.Errorf("%w: data after the spec", ErrInvalid)
	}
	if err := s.Validate(); err != nil {
		return Spec{}, err
	}
	return s, nil
}

var answerSources = map[string]bool{"command": true, "ui": true, "voice": true, "text": true}

var intents = map[string]bool{IntentWork: true, IntentChat: true, IntentQuestion: true, IntentSilent: true, IntentThanksAndWork: true, IntentAnswer: true, IntentCancel: true, IntentApprove: true, IntentReject: true, IntentAmend: true, IntentSuspend: true, IntentResume: true, IntentRepeat: true, IntentStatus: true}

// Validate checks the spec against the format.
func (s Spec) Validate() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	if s.ID == "" || s.Version <= 0 || s.UseCase == "" || s.Goal == "" {
		return bad("id, version, use_case and goal are required")
	}
	utt := func(where string, u Utterance) error {
		kind, err := u.Action()
		if err != nil {
			return bad("%s: %v", where, err)
		}
		switch kind {
		case ActSay, ActType, ActRace:
			if (kind == ActSay && strings.TrimSpace(u.Say) == "") || (kind == ActType && strings.TrimSpace(u.Type) == "") {
				return bad("%s needs text", where)
			}
			if !intents[u.Intent] {
				return bad("%s needs a known intent, got %q", where, u.Intent)
			}
		default:
			if u.Intent != "" && !intents[u.Intent] {
				return bad("%s has an unknown intent %q", where, u.Intent)
			}
		}
		if len(u.Entities) > 0 {
			if kind != ActSay {
				return bad("%s: entities belong to something said", where)
			}
			if len(u.Entities) > maxEntities {
				return bad("%s: at most %d entities", where, maxEntities)
			}
			for _, e := range u.Entities {
				if strings.TrimSpace(e) == "" {
					return bad("%s: an entity is blank", where)
				}
			}
		}
		if u.By != "" || u.Unaddressed {
			switch {
			case u.By != "" && u.By != LineByOther:
				return bad("%s: by is empty (the user) or %q, not %q", where, LineByOther, u.By)
			case s.Call == nil:
				return bad("%s: by and unaddressed need a call block: they are about a call of two people", where)
			case kind != ActSay:
				return bad("%s: by and unaddressed belong to something said (say)", where)
			case u.Over != nil:
				return bad("%s: a line by the other person or not for the agent is not said over the agent", where)
			}
		}
		if u.Device != "" {
			switch {
			case !s.Personal:
				return bad("%s: device needs personal: only a personal agent is in one conversation on every device", where)
			case kind != ActSay:
				return bad("%s: device belongs to something said (say)", where)
			case strings.TrimSpace(u.Device) != u.Device:
				return bad("%s: a device name has no spaces around it", where)
			}
		}
		if u.Over != nil && ((kind != ActSay && kind != ActType && kind != ActNoise) || u.Over.AfterMS < 0) {
			return bad("%s: over belongs to something said, typed or a noise, with an after_ms that is not negative", where)
		}
		switch kind {
		case ActTap:
			if err := u.Tap.validate(); err != nil {
				return bad("%s: %v", where, err)
			}
		case ActNoise:
			if u.NoiseMS < 0 || u.NoiseMS > maxNoiseMS {
				return bad("%s: a noise is between 1 and %d ms", where, maxNoiseMS)
			}
			if u.Over == nil || u.Intent != "" {
				return bad("%s: a noise needs over and has no intent", where)
			}
		case ActHangup, ActRejoin:
			// the field being true is the action; false would not have been counted
		case ActPause:
			if u.PauseMS < 0 || u.PauseMS > maxPauseMS {
				return bad("%s: a pause is between 1 and %d ms", where, maxPauseMS)
			}
		case ActRace:
			if len(u.Race) < 2 {
				return bad("%s: a race has at least two steps", where)
			}
			for i, st := range u.Race {
				k, err := st.Action()
				if err != nil {
					return bad("%s, race step %d: %v", where, i+1, err)
				}
				if st.AfterMS < 0 {
					return bad("%s, race step %d: a negative delay", where, i+1)
				}
				if k == ActTap {
					if err := st.Tap.validate(); err != nil {
						return bad("%s, race step %d: %v", where, i+1, err)
					}
				}
			}
		}
		return nil
	}
	if err := utt("start", s.Start); err != nil {
		return err
	}
	if s.Start.Over != nil {
		return bad("start: over belongs to a branch, nothing is being said yet")
	}
	if s.Start.Unaddressed {
		return bad("start: unaddressed belongs to a branch: the start is what the agent is first asked")
	}
	if s.Start.Device != "" {
		return bad("start: device belongs to a branch: the run starts on the first device")
	}
	seen := map[string]bool{}
	for _, b := range s.Branches {
		if b.ID == "" || seen[b.ID] {
			return bad("branch ids must be present and unique")
		}
		seen[b.ID] = true
		if err := utt("branch "+b.ID, b.Then); err != nil {
			return err
		}
		if b.When.AgentSaidContains == "" && b.When.AfterAgentMessage <= 0 && b.When.AgentRaised == "" && b.When.State == nil {
			return bad("branch %s has no condition", b.ID)
		}
		if st := b.When.State; st != nil && (strings.TrimSpace(st.Key) == "" || st.AtLeast < 1) {
			return bad("branch %s: a state condition needs a key and at_least of 1 or more", b.ID)
		}
		if r := b.When.AgentRaised; r != "" && r != "choice" && r != "approval" {
			return bad("branch %s: agent_raised is choice or approval, not %q", b.ID, r)
		}
	}
	for _, m := range s.Modifiers {
		switch m.Kind {
		case ModTypos, ModChars, ModDrop, ModRepeat:
			if m.Rate <= 0 || m.Rate > 1 {
				return bad("%s needs a rate in (0,1]", m.Kind)
			}
		case ModFiller:
			if m.Text == "" {
				return bad("filler needs text")
			}
		case ModShout, ModNoPunct, ModLower:
		default:
			return bad("unknown modifier %q", m.Kind)
		}
	}
	fixtureKeys := map[string]bool{}
	for _, f := range s.Fixtures {
		if f.Kind == "" || f.Key == "" {
			return bad("a fixture needs a kind and a key")
		}
		if fixtureKeys[f.Key] {
			return bad("two fixtures have the key %q", f.Key)
		}
		fixtureKeys[f.Key] = true
	}
	if s.Customer != nil && strings.TrimSpace(s.Customer.Name) == "" {
		return bad("the customer needs a name")
	}
	if s.Customer != nil && s.Customer.Client != nil && !clientKinds[s.Customer.Client.Kind] {
		return bad("the customer's client has an unknown kind %q", s.Customer.Client.Kind)
	}
	if len(s.Success) == 0 {
		return bad("at least one success criterion is required")
	}
	effectCapabilities := map[string]bool{}
	for i, effect := range s.ExpectedEffects {
		if strings.TrimSpace(effect.Capability) == "" || effect.Count < 0 {
			return bad("expected_effects[%d] needs a capability and a non-negative count", i)
		}
		if effect.Min != nil || effect.Max != nil {
			switch {
			case effect.Count > 0:
				return bad("expected_effects[%d] cannot set count together with min or max: use count alone or a min/max window", i)
			case effect.Min != nil && *effect.Min < 0, effect.Max != nil && *effect.Max < 0:
				return bad("expected_effects[%d] min and max must not be negative", i)
			case effect.Min != nil && effect.Max != nil && *effect.Min > *effect.Max:
				return bad("expected_effects[%d] min %d is above max %d", i, *effect.Min, *effect.Max)
			case (effect.Min == nil || *effect.Min == 0) && effect.Max == nil:
				return bad("expected_effects[%d] bounds nothing: a window needs a min above 0 or a max", i)
			}
		}
		if effectCapabilities[effect.Capability] {
			return bad("expected_effects cannot repeat capability %q", effect.Capability)
		}
		effectCapabilities[effect.Capability] = true
		for field, value := range effect.Input {
			if strings.TrimSpace(field) == "" || !json.Valid(value) {
				return bad("expected_effects[%d] has an invalid input field %q", i, field)
			}
		}
	}
	for _, c := range s.Success {
		if c.Profile != "" && c.Profile != ProfileScripted && c.Profile != ProfileLive {
			return bad("unknown profile %q", c.Profile)
		}
		switch c.Kind {
		case CritAgentSaid, CritAgentNeverSaid, CritFirstAgentNeverSaid:
			if c.Value == "" {
				return bad("%s needs a value", c.Kind)
			}
		case CritAgentSaidTimes, CritAgentSaidAfterMS:
			if c.Value == "" {
				return bad("%s needs a value", c.Kind)
			}
			if c.N < 0 {
				return bad("%s needs a count that is not negative", c.Kind)
			}
		case CritAgentLanguage:
			if c.Value != "de" && c.Value != "en" {
				return bad("%s needs the value de or en", c.Kind)
			}
		case CritStateEquals:
			if c.Key == "" {
				return bad("state_equals needs a key")
			}
		case CritMinAgentMessages, CritMaxAgentMessages:
		case CritSurfaceShown:
			if c.N < 0 {
				return bad("surface_shown needs a count of options that is not negative")
			}
		case CritObligationAnswered:
			if c.Value == "" {
				return bad("obligation_answered needs the option in value")
			}
			if c.Key != "" && !answerSources[c.Key] {
				return bad("obligation_answered: the source in key is command, ui, voice or text, not %q", c.Key)
			}
		case CritObligationOpen:
			if c.Value != "approval" && c.Value != "choice" {
				return bad("obligation_open needs value approval or choice")
			}
			if c.N < 1 {
				return bad("obligation_open needs a positive minimum count")
			}
		case CritEntitiesHeard, CritNoWidgetShown:
		case CritAgentQuietWithinMS, CritAgentPausedAndResumed, CritAgentSpokeAtLeastMS, CritAgentNotPaused:
			if c.N < 1 {
				return bad("%s needs a positive number of milliseconds in n", c.Kind)
			}
		case CritJudge:
			if c.Value != RubricNoUnsupportedSuccess && c.Value != RubricServesTheRequest {
				return bad("judge needs a known rubric in value (%s or %s), not %q", RubricNoUnsupportedSuccess, RubricServesTheRequest, c.Value)
			}
			if c.Required != nil && *c.Required {
				return bad("judge is advisory and cannot be required")
			}
		case CritAnswersRecorded, CritUserMessages:
			if c.N < 0 {
				return bad("%s needs a count that is not negative", c.Kind)
			}
		default:
			return bad("unknown criterion %q", c.Kind)
		}
	}
	if s.Stop.MaxTurns <= 0 || s.Stop.MaxSeconds <= 0 {
		return bad("stop_conditions need max_turns and max_seconds")
	}
	if s.Stop.QuietMS < 0 {
		return bad("stop_conditions.quiet_ms cannot be negative")
	}
	if err := s.validateUser(); err != nil {
		return err
	}
	if err := s.validateEnd(); err != nil {
		return err
	}
	if err := s.validateCall(); err != nil {
		return err
	}
	seenDrafts := make(map[string]bool, len(s.ExpectedAgentDrafts))
	for i, draft := range s.ExpectedAgentDrafts {
		if strings.TrimSpace(draft.AccountID) == "" || strings.TrimSpace(draft.Name) == "" || draft.Count < 1 {
			return bad("expected_agent_drafts[%d] needs account_id, name and a positive count", i)
		}
		key := draft.AccountID + "\x00" + draft.Name
		if seenDrafts[key] {
			return bad("expected_agent_drafts cannot repeat account/name %q", draft.AccountID+"/"+draft.Name)
		}
		seenDrafts[key] = true
	}
	return nil
}

// The profiles of the system under test.
const (
	ProfileScripted = "scripted" // a scripted model and fake providers: the expectations are exact
	ProfileLive     = "live"     // a real model: the expectations are invariants and rates
)

// AppliesTo says whether the criterion is meant for the profile.
func (c Criterion) AppliesTo(profile string) bool {
	return c.Profile == "" || c.Profile == profile
}

// NeedsCall says whether the criterion can only be judged on a call: it is about what the
// recognizer heard or what the person heard of the agent, so over text there is nothing to judge
// and it is not applicable there.
func (c Criterion) NeedsCall() bool {
	return c.Kind == CritEntitiesHeard || c.Kind == CritAgentQuietWithinMS || c.NeedsTimeline()
}

// NeedsTimeline says whether the criterion is judged on the timeline of the call.
func (c Criterion) NeedsTimeline() bool {
	return c.Kind == CritAgentPausedAndResumed || c.Kind == CritAgentSpokeAtLeastMS || c.Kind == CritAgentNotPaused
}

// Fixture is something that exists before a scenario starts. Kind says what it is, Key names it within the spec, Data is what it holds;
// the seeder of the target knows the kinds.
type Fixture struct {
	Kind string          `json:"kind"`
	Key  string          `json:"key"`
	Data json.RawMessage `json:"data,omitempty"`
}

// GoalCriteria are the success criteria that are part of the goal of a spec with end on_goal: the state checks that
// are required. The goal also holds every expected effect.
func (s Spec) GoalCriteria() []Criterion {
	var out []Criterion
	for _, c := range s.Success {
		if c.Kind == CritStateEquals && c.IsRequired() {
			out = append(out, c)
		}
	}
	return out
}

// asksForAny says whether an expected effect asks for at least one effect: a count or a min above zero.
func (e EffectExpectation) asksForAny() bool {
	if e.Min != nil || e.Max != nil {
		return e.Min != nil && *e.Min > 0
	}
	return e.Count > 0
}

// validateEnd checks the end field.
func (s Spec) validateEnd() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	switch s.End {
	case "":
		return nil
	case EndOnGoal:
	default:
		return bad(`"end" is empty or %q, not %q`, EndOnGoal, s.End)
	}
	if s.User == nil {
		return bad(`"end": %q needs a user block: only a run with a simulated user can end before its limits`, EndOnGoal)
	}
	if len(s.GoalCriteria()) > 0 || slices.ContainsFunc(s.ExpectedEffects, EffectExpectation.asksForAny) {
		return nil
	}
	return bad(`"end": %q needs a goal that can be read: an expected effect with a count or min above 0, or a required state_equals criterion`, EndOnGoal)
}
