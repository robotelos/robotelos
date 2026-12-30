// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package scenarios holds the end-to-end scenarios of the Goal, planner and
// behavior-tree work (docs/architecture/goal-planner-behavior-plan.md), and the
// fakes they share.
//
// A scenario runs the real composition: the protocol server, the PostgreSQL stores
// with their migrations and row level security, the goal agent, the engine and its
// loop. Only the edges are faked: the model is scripted and the capability
// providers are in-process. A scenario is done when it passes here; there is no
// other progress measure.
package scenarios

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// ScriptedModel answers planning requests from a script and counts the calls.
type ScriptedModel struct {
	mu       sync.Mutex
	answers  []json.RawMessage
	calls    int
	requests []engine.ModelRequest
	rhythms  []json.RawMessage
	asked    int // the questions for a rhythm
	refers   []json.RawMessage
	referred []engine.ModelRequest // the questions for an earlier thing
	// real, when set, answers every request in place of the script, which still records it: the live lane (robotelos/robotelos#974).
	// The fakes' scripted failures (FailTimes, Overclaim, FailFor, Down) do not apply then; their hooks still run.
	real engine.Model
}

// PlainRhythm and OtherRhythm are the answers to the question whether a schedule repeats in every week.
const (
	PlainRhythm = `{"english":"every week","rhythm":"plain"}`
	OtherRhythm = `{"english":"every other week","rhythm":"other"}`
)

// Rhythm sets the answers to the question for the rhythm of a schedule, in order; the last one is repeated. Without it every rhythm is
// plain.
func (m *ScriptedModel) Rhythm(answers ...string) *ScriptedModel {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range answers {
		m.rhythms = append(m.rhythms, json.RawMessage(a))
	}
	return m
}

// ReferFails is an answer for Refer: the question for a thing fails.
const ReferFails = "FAILS"

// Refer sets the answers to the question which earlier thing a new one is for, in order; the last one is repeated. Without it a new thing
// is for none.
func (m *ScriptedModel) Refer(things ...string) *ScriptedModel {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range things {
		a, _ := json.Marshal(map[string]string{"english": "for it", "thing": t})
		m.refers = append(m.refers, a)
	}
	return m
}

// ReferRequests are the questions for an earlier thing that the model was asked.
func (m *ScriptedModel) ReferRequests() []engine.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.referred)
}

// NewScriptedModel returns a model that gives the answers in order and repeats the
// last one when the script runs out.
func NewScriptedModel(answers ...string) *ScriptedModel {
	m := &ScriptedModel{}
	for _, a := range answers {
		m.answers = append(m.answers, json.RawMessage(a))
	}
	return m
}

// Complete implements engine.Model.
func (m *ScriptedModel) Complete(ctx context.Context, req engine.ModelRequest) (json.RawMessage, error) {
	m.mu.Lock()
	if live := m.real; live != nil {
		switch req.Kind {
		case "rhythm":
			m.asked++
		case "refer":
			m.referred = append(m.referred, req)
		default:
			m.requests = append(m.requests, req)
			m.calls++
		}
		m.mu.Unlock()
		return live.Complete(ctx, req)
	}
	defer m.mu.Unlock()
	if req.Kind == "rhythm" { // a question of its own: it takes no answer of the script and counts as no planning
		m.asked++
		if len(m.rhythms) == 0 {
			return json.RawMessage(PlainRhythm), nil
		}
		a := m.rhythms[0]
		if len(m.rhythms) > 1 {
			m.rhythms = m.rhythms[1:]
		}
		return a, nil
	}
	if req.Kind == "refer" { // as for the rhythm
		m.referred = append(m.referred, req)
		if len(m.refers) == 0 {
			return json.RawMessage(`{"english":"","thing":"none"}`), nil
		}
		a := m.refers[0]
		if len(m.refers) > 1 {
			m.refers = m.refers[1:]
		}
		if bytes.Contains(a, []byte(ReferFails)) {
			return nil, errors.New("the model does not answer")
		}
		return a, nil
	}
	m.requests = append(m.requests, req)
	i := m.calls
	m.calls++
	if i >= len(m.answers) {
		i = len(m.answers) - 1
	}
	return m.answers[i], nil
}

// RhythmCalls is how many times the model was asked for the rhythm of a schedule.
func (m *ScriptedModel) RhythmCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.asked
}

// Calls is how many times the model was asked.
func (m *ScriptedModel) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// Catalog is a fixed set of capabilities. It implements taskplanner.Catalog.
type Catalog map[string]taskplanner.CapabilityDef

// Lookup implements taskplanner.Catalog.
func (c Catalog) Lookup(id string) (taskplanner.CapabilityDef, bool) { d, ok := c[id]; return d, ok }

// List returns the capabilities, for the model's prompt.
func (c Catalog) List() []taskplanner.CapabilityDef {
	out := make([]taskplanner.CapabilityDef, 0, len(c))
	for _, d := range c {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AllowAll is a policy that allows everything and records what it was asked, so a
// scenario can assert that admission happened.
type AllowAll struct {
	mu     sync.Mutex
	Asked  []string
	denied map[string]bool
	// rules, when set, answers what was not denied.
	rules taskplanner.Policy
}

// Deny makes the policy refuse a capability for every account.
func (p *AllowAll) Deny(capability string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.denied == nil {
		p.denied = map[string]bool{}
	}
	p.denied[capability] = true
}

// Refused are the capabilities the policy was asked for and refused, each once, in the order they were first asked.
func (p *AllowAll) Refused() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, a := range p.Asked {
		_, capability, _ := strings.Cut(a, ":")
		if p.denied[capability] && !slices.Contains(out, capability) {
			out = append(out, capability)
		}
	}
	return out
}

// Authorize implements taskplanner.Policy.
func (p *AllowAll) Authorize(ctx context.Context, q taskplanner.Question) (taskplanner.Ruling, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Asked = append(p.Asked, q.Account+":"+q.Capability)
	if p.denied[q.Capability] {
		return taskplanner.Ruling{}, taskplanner.ErrNotAuthorized
	}
	if p.rules != nil {
		return p.rules.Authorize(ctx, q)
	}
	return taskplanner.Ruling{}, nil
}

// Restaurant is a fake reservation service. It honours the idempotency key like a
// well-behaved provider, and counts the reservations that really took effect.
type Restaurant struct {
	mu           sync.Mutex
	byKey        map[string]json.RawMessage
	Reservations int // effects that happened
	Invocations  int // calls received, including repeats
}

// Invoke implements engine.Provider.
func (r *Restaurant) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Invocations++
	if r.byKey == nil {
		r.byKey = map[string]json.RawMessage{}
	}
	if res, ok := r.byKey[c.IdempotencyKey]; ok {
		return res, nil // the same request again: no second reservation
	}
	r.Reservations++
	res := json.RawMessage(`{"status":"confirmed","reservation_id":"R-` + string(rune('0'+r.Reservations)) + `"}`)
	r.byKey[c.IdempotencyKey] = res
	return res, nil
}

// Lookup implements engine.Provider.
func (r *Restaurant) Lookup(_ context.Context, c engine.Call) (json.RawMessage, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	res, ok := r.byKey[c.IdempotencyKey]
	return res, ok, nil
}

// Counts returns the reservations that took effect and the calls received.
func (r *Restaurant) Counts() (reservations, invocations int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Reservations, r.Invocations
}

// ReserveProposal is what the scripted model answers for "book a table".
const ReserveProposal = `{
  "planFormat": "semantic-v1", "intent": "GOAL",
  "goal": {"statement": "Reserve a table for two at 19:00",
           "successCriteria": [{"key": "reserved", "fact": "reservation.status", "op": "equals", "value": "confirmed"}]},
  "steps": [{"key": "reserve", "capability": "restaurant.reserve", "input": {"date": "2030-06-15", "party_size": 2, "time": "19:00"},
             "dependsOn": [], "produces": {"reservation.status": "status", "reservation.id": "reservation_id"}}]
}`

// bookingOnRequest is a capability of the product as the scenarios about something else use it: a table and a taxi are booked on the
// person's request, without the yes that the product asks for (robotelos/robotelos#874), so that a scenario about a crash, a lost answer
// or a change of mind is about that and not about the question. The scenarios of the yes use the product's own (bookingyes_test.go).
func bookingOnRequest(d taskplanner.CapabilityDef) taskplanner.CapabilityDef {
	if d.ID == capabilities.RestaurantReserve || d.ID == capabilities.TaxiBook {
		d.Approval = taskplanner.AskUnattended
	}
	return d
}

// RestaurantCatalog has the capabilities the scenarios use: a table and a taxi, booked on the person's request (bookingOnRequest).
func RestaurantCatalog() Catalog {
	reg := capabilities.Registry()
	out := Catalog{}
	for _, id := range []string{capabilities.RestaurantReserve, capabilities.TaxiBook} {
		def, _ := reg.Lookup(id)
		out[id] = bookingOnRequest(def)
	}
	// The cancel exists for tests only, so it comes from the catalog for tests.
	cancel, _ := capabilities.RegistryWithTest().Lookup(capabilities.RestaurantCancel)
	out[capabilities.RestaurantCancel] = cancel
	return out
}

// ScriptedInterpreter answers interpretation requests from a script keyed by the exact
// turn text, counts the calls, and can fail a number of times first. A turn with no
// script is an error, so a scenario never gets an answer it did not write down.
type ScriptedInterpreter struct {
	mu      sync.Mutex
	answers map[string]string
	fail    map[string]int
	calls   int
	seen    []string
	open    [][]string // what each call was told was open
	// approvals is what each call was told the person is asked to say yes or no to.
	approvals [][]string
	// works is what each call was told is being worked on.
	works [][]string
	// goals is what each call was told the person can ask about.
	goals [][]interaction.KnownGoal
	// stopped is what each call was told stopped by itself and can only be dropped, and paused what waits because the person said so.
	stopped [][]string
	paused  [][]string
	// fields is what each call was told the assistant waits for, by name, and known what it was told the person may change.
	fields [][]interaction.OpenField
	known  [][]interaction.KnownField
	// capabilities is what each call was told the assistant could use.
	capabilities [][]string
	// hooks run once, inside Infer, before the answer is given: what happens to the open question while the model is asked.
	hooks map[string]func(context.Context)
	// real, when set, answers every turn in place of the script, which still records it: the live lane.
	real interaction.Model
}

// OnceDuring registers f to run once, inside the first call of Infer for the turn, before the call is answered. The agent has read
// the open questions before it asks the interpreter, so f can change a question (with the engine's own calls) between that read and
// the person's answer. A later call for the same turn, a retry for example, does not run it again.
func (s *ScriptedInterpreter) OnceDuring(turn string, f func(ctx context.Context)) *ScriptedInterpreter {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hooks == nil {
		s.hooks = map[string]func(context.Context){}
	}
	s.hooks[turn] = f
	return s
}

// takeHook removes and returns the hook of a turn.
func (s *ScriptedInterpreter) takeHook(turn string) func(context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.hooks[turn]
	delete(s.hooks, turn)
	return f
}

// OpenKnown is, for every call in order, the values the interpreter was told the person may change.
func (s *ScriptedInterpreter) OpenKnown() [][]interaction.KnownField {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]interaction.KnownField(nil), s.known...)
}

// OpenFields is, for every call in order, the fields the interpreter was told the assistant waits for.
func (s *ScriptedInterpreter) OpenFields() [][]interaction.OpenField {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]interaction.OpenField(nil), s.fields...)
}

// NewScriptedInterpreter returns an interpreter with an empty script.
func NewScriptedInterpreter() *ScriptedInterpreter {
	return &ScriptedInterpreter{answers: map[string]string{}, fail: map[string]int{}}
}

// On scripts the answer for a turn.
func (s *ScriptedInterpreter) On(turn, answer string) *ScriptedInterpreter {
	s.answers[turn] = answer
	return s
}

// FailTimes makes the first n calls for a turn fail, as an overloaded model does.
func (s *ScriptedInterpreter) FailTimes(turn string, n int) *ScriptedInterpreter {
	s.fail[turn] = n
	return s
}

// Infer implements interaction.Model.
func (s *ScriptedInterpreter) Infer(ctx context.Context, req interaction.Request) (json.RawMessage, error) {
	if f := s.takeHook(req.TurnText); f != nil {
		f(ctx) // outside the lock: it takes as long as the engine does
	}
	if live := s.record(req); live != nil {
		return live.Infer(ctx, req) // outside the lock: a real model takes seconds
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail[req.TurnText] > 0 {
		s.fail[req.TurnText]--
		return nil, errors.New("the model is overloaded")
	}
	a, ok := s.answers[req.TurnText]
	if !ok {
		return nil, fmt.Errorf("no script for turn %q", req.TurnText)
	}
	return json.RawMessage(a), nil
}

// record keeps what a call was told and returns the real model of the live lane, if there is one.
func (s *ScriptedInterpreter) record(req interaction.Request) interaction.Model {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.seen = append(s.seen, req.TurnText)
	s.open = append(s.open, req.OpenInput)
	s.approvals = append(s.approvals, req.OpenApproval)
	s.works = append(s.works, req.OpenWork)
	s.stopped = append(s.stopped, req.OpenStopped)
	s.paused = append(s.paused, req.OpenPaused)
	s.goals = append(s.goals, req.Goals)
	s.fields = append(s.fields, req.OpenFields)
	s.known = append(s.known, req.KnownFields)
	s.capabilities = append(s.capabilities, req.Capabilities)
	return s.real
}

// Capabilities is, for every call in order, the ids the interpreter was told the assistant could use.
func (s *ScriptedInterpreter) Capabilities() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.capabilities...)
}

// Seen is the text of every turn the interpreter was given, in order.
func (s *ScriptedInterpreter) Seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.seen)
}

// OpenWorks is, for every call in order, what the interpreter was told is being worked on.
func (s *ScriptedInterpreter) OpenWorks() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.works...)
}

// Goals is, for every call in order, what the interpreter was told the person can ask about.
func (s *ScriptedInterpreter) Goals() [][]interaction.KnownGoal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]interaction.KnownGoal(nil), s.goals...)
}

// OpenPaused is, for every call in order, the work the interpreter was told waits because the person asked it to.
func (s *ScriptedInterpreter) OpenPaused() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.paused...)
}

// OpenStopped is, for every call in order, what the interpreter was told stopped by itself.
func (s *ScriptedInterpreter) OpenStopped() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.stopped...)
}

// OpenApprovals is, for every call in order, what the interpreter was told the person is asked to
// say yes or no to.
func (s *ScriptedInterpreter) OpenApprovals() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.approvals...)
}

// OpenInputs is, for every call in order, what the interpreter was told the assistant waits for.
func (s *ScriptedInterpreter) OpenInputs() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.open...)
}

// Calls is how many times the interpreter model was asked.
func (s *ScriptedInterpreter) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// Interpretations as the model would return them.
const (
	// InterpretWork is a plain request for work.
	InterpretWork = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"reserve a table"}]}`
	// InterpretThanksAndWork is a thank-you with a request attached.
	InterpretThanksAndWork = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"},{"key":"b","kind":"REQUEST_WORK","objective":"reserve a table"}]}`
	// InterpretAnswer is an answer to the question that is open.
	InterpretAnswer = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT"}]}`
	// InterpretAnswerFour is an answer that gives the number of people. The model reports strings; the engine types them.
	InterpretAnswerFour = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"party_size","value":"4"}]}]}`
	// InterpretCancel is a wish to stop what is being worked on.
	InterpretCancel = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"CANCEL_WORK"}]}`
	// InterpretApprove and InterpretReject are the person's yes and no to the step that waits for it.
	InterpretApprove = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"APPROVE"}]}`
	InterpretReject  = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REJECT"}]}`
	// InterpretAmend is the person changing what is being worked on.
	InterpretAmend = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"AMEND_WORK"}]}`
	// InterpretSuspend and InterpretResume are the person asking the work to wait, and to go on.
	InterpretSuspend = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SUSPEND_WORK"}]}`
	InterpretResume  = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"RESUME_WORK"}]}`
	// InterpretRepeat is the person asking to hear the open question again (robotelos/robotelos#522).
	InterpretRepeat = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REPEAT_QUESTION"}]}`
	// InterpretStatus is the person asking how something is going (robotelos/robotelos#855), and InterpretApproveAndStatus a yes with it.
	InterpretStatus           = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ASK_STATUS"}]}`
	InterpretApproveAndStatus = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"APPROVE"},{"key":"b","kind":"ASK_STATUS"}]}`
	// InterpretSilent is a turn that was not for the assistant.
	InterpretSilent = `{"format":"interaction-v1","disposition":"SILENT","acts":[]}`
)

// InterpretChat is small talk.
func InterpretChat() string {
	return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`
}

// InterpretQuestion is a question.
func InterpretQuestion(question string) string {
	return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"QUESTION","question":` + jsonString(question) + `}]}`
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ScriptedNarrator stands in for the narrator's model. It writes a message from the
// facts it is given, so it can only say what the facts say, the way a good model
// should; a scenario can script the words for a turn, make it fail, or make it claim
// more than the facts support to prove that the claim check holds. It is a fake of the
// model, not of the narrator: the narrator's own checks run for real.
type ScriptedNarrator struct {
	mu        sync.Mutex
	texts     map[string]string // user's words → the message to write
	calls     int
	fail      int                 // fail this many calls first, as an overloaded model does
	overclaim int                 // answer this many calls with a claim the facts do not support
	failKinds map[string]bool     // fail every call whose facts include one of these kinds
	copies    string              // tell a reached goal with every text of its outputs that holds this, word for word
	asks      map[string][]string // the contact details that a person asks for, by their words
	requests  []narrator.Request
	// real and realContacts, when set, write every message and find every asked contact in place of the script, which still records the
	// requests: the live lane.
	real         narrator.Model
	realContacts narrator.ContactModel
}

// NewScriptedNarrator returns a narrator model with default wording.
func NewScriptedNarrator() *ScriptedNarrator { return &ScriptedNarrator{texts: map[string]string{}} }

// On scripts the words for a reply to the given user message.
func (s *ScriptedNarrator) On(userText, message string) *ScriptedNarrator {
	s.texts[userText] = message
	return s
}

// FailTimes makes the first n calls fail.
func (s *ScriptedNarrator) FailTimes(n int) *ScriptedNarrator { s.fail = n; return s }

// FailFor makes every call fail whose facts include a fact of the given kind.
func (s *ScriptedNarrator) FailFor(kind string) *ScriptedNarrator {
	if s.failKinds == nil {
		s.failKinds = map[string]bool{}
	}
	s.failKinds[kind] = true
	return s
}

// Heal ends FailFor for the given kind: the model can write such a message again.
func (s *ScriptedNarrator) Heal(kind string) *ScriptedNarrator {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failKinds, kind)
	return s
}

// Overclaim makes the first n calls claim that the goal is done whatever the facts say.
func (s *ScriptedNarrator) Overclaim(n int) *ScriptedNarrator { s.overclaim = n; return s }

// Copies makes the model a poor one: it repeats every text of the outputs of a reached goal that holds part, as it stands, whatever it is
// told about it.
func (s *ScriptedNarrator) Copies(part string) *ScriptedNarrator { s.copies = part; return s }

// Asks scripts which contact details the person asks for with these words; any other words ask for none.
func (s *ScriptedNarrator) Asks(words string, kinds ...string) *ScriptedNarrator {
	s.asks = map[string][]string{words: kinds}
	return s
}

// Contacts implements narrator.ContactModel.
func (s *ScriptedNarrator) Contacts(ctx context.Context, words string) ([]string, error) {
	s.mu.Lock()
	live, asks := s.realContacts, s.asks[words]
	s.mu.Unlock()
	if live != nil {
		return live.Contacts(ctx, words)
	}
	return asks, nil
}

// textsWith are the texts anywhere in v that hold part.
func textsWith(v any, part string) []string {
	var out []string
	switch v := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			out = append(out, textsWith(v[k], part)...)
		}
	case []any:
		for _, e := range v {
			out = append(out, textsWith(e, part)...)
		}
	case string:
		if strings.Contains(v, part) {
			out = append(out, v)
		}
	}
	return out
}

// Calls is how many times the narrator model was asked.
func (s *ScriptedNarrator) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// Requests are the requests the model received, in order.
func (s *ScriptedNarrator) Requests() []narrator.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]narrator.Request(nil), s.requests...)
}

// Generate implements narrator.Model.
func (s *ScriptedNarrator) Generate(ctx context.Context, req narrator.Request) (json.RawMessage, error) {
	s.mu.Lock()
	if live := s.real; live != nil {
		s.calls++
		s.requests = append(s.requests, req)
		s.mu.Unlock()
		return live.Generate(ctx, req)
	}
	defer s.mu.Unlock()
	s.calls++
	s.requests = append(s.requests, req)
	for _, f := range req.Facts {
		if s.failKinds[f.Kind] {
			return nil, errors.New("the model is overloaded for this kind of message")
		}
	}
	if s.fail > 0 {
		s.fail--
		return nil, errors.New("the model is overloaded")
	}
	by := map[string]narrator.Fact{}
	var userText string
	for _, f := range req.Facts {
		if _, ok := by[f.Kind]; !ok {
			by[f.Kind] = f
		}
		if f.Kind == narrator.KindUserMessage {
			userText, _ = f.Data["text"].(string)
		}
	}
	if s.overclaim > 0 {
		s.overclaim--
		return answer("Done, everything is booked and paid.", narrator.AssertGoalAchieved, req.Facts[0].ID), nil
	}
	if aa, ok := by[narrator.KindApprovalAskedAgain]; ok {
		// The whole question again, after a spoken yes that did not follow a question heard in full (robotelos/robotelos#522).
		return answer("Nothing was approved yet. Shall I go ahead with this? Please answer yes or no.", narrator.AssertAsksApprovalAgain, aa.ID), nil
	}
	if ar, ok := by[narrator.KindApprovalRepeated]; ok {
		// The whole question again, because the person asked to hear it again (robotelos/robotelos#522).
		return answer("Here is the question again. Shall I go ahead with this? Please answer yes or no.", narrator.AssertAsksApprovalAgain, ar.ID), nil
	}
	if sy, ok := by[narrator.KindSpokenYesGaveUp]; ok {
		// A spoken yes that approved nothing is told whatever else the turn carries (robotelos/robotelos#522); a question that is still
		// open goes with it.
		asserts := []map[string]string{{"kind": narrator.AssertSpokenYesGaveUp, "fact": sy.ID}}
		text := "Nothing was approved, and nothing was done."
		if ni, ok := by[narrator.KindPlanNeedsInput]; ok {
			asserts = append(asserts, map[string]string{"kind": narrator.AssertNeedsInput, "fact": ni.ID})
			text += " And one more question is still open."
		}
		b, _ := json.Marshal(map[string]any{"text": text, "asserts": asserts})
		return b, nil
	}
	if gs, ok := by[narrator.KindGoalStatus]; ok {
		// How the goals stand (robotelos/robotelos#855), and the question that is still open, if there is one.
		asserts := []map[string]string{{"kind": narrator.AssertGoalStatus, "fact": gs.ID}}
		text := statusText(gs)
		if ni, ok := by[narrator.KindPlanNeedsInput]; ok {
			asserts = append(asserts, map[string]string{"kind": narrator.AssertNeedsInput, "fact": ni.ID})
			text += " And my question is still open."
		}
		b, _ := json.Marshal(map[string]any{"text": text, "asserts": asserts})
		return b, nil
	}
	if ni, ok := by[narrator.KindPlanNeedsInput]; ok {
		// The narrator speaks from the asks, as the real one does: what each value means.
		var qs []string
		if asks, _ := ni.Data["ask"].([]any); len(asks) > 0 { // the facts travel as JSON
			for _, a := range asks {
				m, _ := a.(map[string]any)
				s, _ := m["description"].(string)
				qs = append(qs, s)
			}
		}
		opening := "Quick question: "
		if reminder, _ := ni.Data["reminder"].(bool); reminder {
			opening = "A reminder: "
		} else if handoff, _ := ni.Data["handoff"].(bool); handoff {
			// What was prepared is handed over in the words of the fact, in a fixed order.
			prepared, _ := ni.Data["prepared"].(map[string]any)
			parts := []string{"Over to you. "}
			for _, name := range slices.Sorted(maps.Keys(prepared)) {
				parts = append(parts, fmt.Sprintf("[%v] ", prepared[name]))
			}
			opening = strings.Join(parts, "")
		}
		return answer(opening+strings.Join(qs, " "), narrator.AssertNeedsInput, ni.ID), nil
	}
	if wc, ok := by[narrator.KindWorkCancelled]; ok {
		obj, _ := wc.Data["objective"].(string)
		text := "Stopped: " + obj + "."
		if effects, _ := wc.Data["effects"].([]any); len(effects) > 0 {
			text += " Already done: it took effect before I could stop it."
		}
		if uncertain, _ := wc.Data["uncertain"].([]any); len(uncertain) > 0 {
			text += " May have been done: I do not know whether it went through, and I will not repeat it."
		}
		return answer(text, narrator.AssertCancelled, wc.ID), nil
	}
	if ap, ok := by[narrator.KindApprovalRequested]; ok {
		if reported, _ := ap.Data["reported_undone"].(bool); reported {
			return answer("I was told that it no longer stands, unchecked. "+madeForWords(ap.Data)+"Shall I do it again? Please answer yes or no.", narrator.AssertAsksApproval, ap.ID), nil
		}
		// Overlaps are said before the question, as the real one does (narrator rule 13).
		before := ""
		if o := overlapWords(ap.Data["overlaps"]); o != "" {
			before = o + " "
		}
		return answer(before+madeForWords(ap.Data)+"Shall I go ahead with this? Please answer yes or no.", narrator.AssertAsksApproval, ap.ID), nil
	}
	if rv, ok := by[narrator.KindWorkRevised]; ok {
		return answer("Because something changed, I am planning the rest again.", narrator.AssertWorkRevised, rv.ID), nil
	}
	if wl, ok := by[narrator.KindWorkLimit]; ok {
		return answer("There is too much open at once. Finish or drop something first.", narrator.AssertWorkLimit, wl.ID), nil
	}
	if ww, ok := by[narrator.KindWhichWork]; ok {
		return answer("Which one do you mean?", narrator.AssertWhichWork, ww.ID), nil
	}
	if wr, ok := by[narrator.KindWorkRequested]; ok {
		text, _ := narrator.Fallback(wr)
		return answer(text, narrator.AssertWorkRequested, wr.ID), nil
	}
	if td, ok := by[narrator.KindThingDue]; ok {
		// What the person asked to be told about, from the values of the fact, and that it is late when it is.
		text := "Due: " + strings.Join(textsWith(td.Data["values"], ""), "; ")
		if late, _ := td.Data["late"].(bool); late {
			text += " (this comes late)"
		}
		return answer(text, narrator.AssertThingDue, td.ID), nil
	}
	if ws, ok := by[narrator.KindWorkStopped]; ok {
		switch ws.Data["reason"] {
		case narrator.StopNothingFound:
			return answer("I looked and found nothing that fits.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopDeclined:
			return answer("I did not do it, as you said no.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopUnanswered:
			return answer("I asked for it and got no answer in time, so it is not confirmed.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopDisputed, narrator.StopCancelledWait, narrator.StopTermsChanged, narrator.StopNothingToCancel:
			text, _ := narrator.Fallback(ws)
			return answer(text, narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopUndone:
			return answer("The other side cancelled what I had arranged, so I stopped here.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopExpired:
			return answer("I did not do it, because I did not get an answer in time.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopWatchEnded:
			return answer("I stopped watching: what you waited for did not happen before the end of the time I was given.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopMissed:
			return answer("I did not do it: the time for it had passed while I could not act, and doing it late was not what you asked.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopUnobservable:
			return answer("I stopped watching because I could not read it, and nothing was changed.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopStandingOverlap:
			return answer("I skipped this round because the one before it was still running.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopStandingFull:
			return answer("I skipped this round because you have too much work open at once.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopStandingBudget:
			return answer("I paused this because the number of rounds you allowed is used up.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopStandingLate:
			return answer("I skipped this round because it was too late for it by the time I could act.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopStandingFailed:
			return answer("I paused this schedule because the last round did not work.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopStandingLimit:
			return answer("I skipped this round because it already ran as often as you allowed for now.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopNotAllowed:
			return answer("I am not allowed to do that.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopApprovalWithdrawn:
			return answer("I did not do it: the permission you gave me no longer covers it, and nothing was sent.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopCapabilityChanged:
			return answer("I did not do it: what it can do changed since I planned it, and nothing was sent.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopFrozen:
			return answer("I stopped watching: what I read did not change for as long as I allowed, so the source looks dead, and nothing was changed.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopQuarantined:
			return answer("I paused this because working on it kept failing on my side; someone needs to look at it before it goes on.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopRefused:
			return answer("I could not do it: it was refused, and nothing was done.", narrator.AssertWorkStopped, ws.ID), nil
		case narrator.StopUncertain:
			return answer("I am not sure whether it went through, so I will not repeat it.", narrator.AssertWorkStopped, ws.ID), nil
		}
		return answer("I had to stop.", narrator.AssertWorkStopped, ws.ID), nil
	}
	if sc, ok := by[narrator.KindStandingCreated]; ok {
		task, _ := sc.Data["task"].(string)
		until, _ := sc.Data["until"].(string)
		if on, ok := sc.Data["on"].([]any); ok && len(on) > 0 {
			return answer(fmt.Sprintf("Set up: %s, each time it changes, at most %v times a day, until %s.", task, sc.Data["per_day"], until), narrator.AssertStandingCreated, sc.ID), nil
		}
		return answer("Set up: "+task+", until "+until+".", narrator.AssertStandingCreated, sc.ID), nil
	}
	if wn, ok := by[narrator.KindWorkNone]; ok {
		return answer("There is nothing to stop.", narrator.AssertNothingToCancel, wn.ID), nil
	}
	if bl, ok := by[narrator.KindPlanBlocked]; ok {
		return answer("I still lack a value, so I cannot go on without it.", narrator.AssertCannotDo, bl.ID), nil
	}
	if un, ok := by[narrator.KindPlanUnsupported]; ok {
		reason, _ := un.Data["reason"].(string)
		return answer(madeForWords(un.Data)+"I cannot do that: "+reason, narrator.AssertCannotDo, un.ID), nil
	}
	if st, ok := by[narrator.KindProgressStep]; ok {
		step, _ := st.Data["step"].(string)
		return answer("Done with "+step+", moving on.", narrator.AssertProgress, st.ID), nil
	}
	if pl, ok := by[narrator.KindProgressPlan]; ok {
		return answer("Here is the plan, I am starting.", narrator.AssertProgress, pl.ID), nil
	}
	if done, ok := by[narrator.KindGoalAchieved]; ok {
		obj, _ := done.Data["objective"].(string)
		if clash := overlapWords(done.Data["overlaps"]); clash != "" {
			return answer(clash+" Done: "+obj+".", narrator.AssertGoalAchieved, done.ID), nil
		}
		if again, _ := done.Data["again"].(bool); again {
			return answer("It was undone, so I did it again. Done: "+obj+".", narrator.AssertGoalAchieved, done.ID), nil
		}
		text := "Done: " + obj + "."
		if s.copies != "" {
			text = strings.Join(append([]string{text}, textsWith(done.Data["outputs"], s.copies)...), " ")
		}
		return answer(text, narrator.AssertGoalAchieved, done.ID), nil
	}
	if acc, ok := by[narrator.KindWorkAccepted]; ok {
		text := "On it. I will tell you when it is done."
		if _, thanked := by[narrator.KindUserAct]; thanked {
			text = "Okay. " + text
		}
		return answer(text, narrator.AssertWorkAccepted, acc.ID), nil
	}
	if act, ok := by[narrator.KindUserAct]; ok {
		text, scripted := s.texts[userText]
		if !scripted {
			switch act.Data["kind"] {
			case "CANCEL_WORK":
				text = "Okay, I will stop that."
			case "ACKNOWLEDGEMENT":
				text = "You're welcome."
			case "QUESTION":
				text = "I can help with that."
			default:
				text = "Hello! Good to hear from you."
			}
		}
		return answer(text, narrator.AssertReply, act.ID), nil
	}
	return nil, errors.New("nothing to say")
}

// statusText says how the goals of a goal.status fact stand, each as "goal: STATE" with what the state has, so that a scenario can read
// from the reply what the narrator was given.
func statusText(f narrator.Fact) string {
	var data struct { // as the model reads it
		About     string           `json:"about"`
		Goals     []map[string]any `json:"goals"`
		Unchanged bool             `json:"unchanged"`
	}
	raw, _ := json.Marshal(f.Data)
	if err := json.Unmarshal(raw, &data); err != nil {
		return "I cannot read how it stands."
	}
	if len(data.Goals) == 0 {
		return "I am not working on anything."
	}
	parts := make([]string, len(data.Goals))
	for i, m := range data.Goals {
		parts[i] = fmt.Sprintf("%v: %v", m["goal"], m["state"])
		for _, key := range []string{"reason", "asks", "told", "others", "handoff"} {
			if v, ok := m[key]; ok {
				parts[i] += fmt.Sprintf(" (%s: %v)", key, v)
			}
		}
		if round, ok := m["round"].(map[string]any); ok {
			parts[i] += fmt.Sprintf(" (last round: %v)", round["state"])
		}
	}
	head := "All I have: "
	if data.About == "ONE" {
		head = "That one: "
	}
	if data.Unchanged {
		head = "Not changed. " + head
	}
	return head + strings.Join(parts, "; ") + "."
}

func answer(text, kind, fact string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"text": text, "asserts": []map[string]string{{"kind": kind, "fact": fact}}})
	return b
}

// TripProposal is what the scripted model answers for "book a table and a taxi": two steps,
// so that a run has something to report on the way.
const TripProposal = `{
  "planFormat": "semantic-v1", "intent": "GOAL",
  "goal": {"statement": "Reserve a table for two at 19:00 and a taxi at 18:30",
           "successCriteria": [{"key": "reserved", "fact": "reservation.status", "op": "equals", "value": "confirmed"},
                               {"key": "taxi", "fact": "taxi.status", "op": "equals", "value": "confirmed"}]},
  "steps": [
    {"key": "reserve", "capability": "restaurant.reserve", "input": {"date": "2030-06-15", "party_size": 2, "time": "19:00"},
     "dependsOn": [], "produces": {"reservation.status": "status", "reservation.id": "reservation_id"}},
    {"key": "taxi", "capability": "taxi.book", "input": {"date": "2030-06-15", "time": "18:30"},
     "dependsOn": ["reserve"], "produces": {"taxi.status": "status"}}]
}`

// CallsWithKind counts the requests whose facts include a fact of the given kind.
func (s *ScriptedNarrator) CallsWithKind(kind string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.requests {
		for _, f := range r.Facts {
			if f.Kind == kind {
				n++
				break
			}
		}
	}
	return n
}

// Requests returns what the model was asked, in order.
func (m *ScriptedModel) Requests() []engine.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]engine.ModelRequest(nil), m.requests...)
}

// RestaurantRegistry is the catalog of the planner scenarios: the product's own, less the calendar, so that a scenario plans with what the
// agent has, and with bookings made on the person's request (bookingOnRequest).
func RestaurantRegistry() *taskplanner.Registry {
	// The calendar's capabilities play no part in the suites built on this catalog; without them their catalogs stay under
	// taskplanner.SelectionThreshold, so that the scripted planner answers in one call (the appointment scenarios use familyCatalog).
	defs := slices.DeleteFunc(capabilities.Registry().List(), func(d taskplanner.CapabilityDef) bool {
		return d.ID == capabilities.CalendarBusy || d.ID == capabilities.AppointmentRecord
	})
	for i := range defs {
		defs[i] = bookingOnRequest(defs[i])
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		panic(err) // the product's catalog less two is well formed
	}
	return reg
}

// Answers of the scripted planner in the semantic-v2 form: what a model writes, without
// criteria, produced facts or dependencies.
const (
	ReserveAnswer = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table for two at 19:00"},
	  "steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}}]}`
	// Three answers that are wrong in three different ways.
	BadPartySize = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table"},"steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":99}}]}`
	NoTime       = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table"},"steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","party_size":2}}]}`
	ExtraField   = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table"},"steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2,"vip":true}}]}`
	AskForTime   = `{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"restaurant.reserve","field":"time"}],"questions":["At what time would you like the table?"]}`
	// A plan that fills a required value with a default: the labels say it was not given.
	GuessedParty = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table"},"steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":1},"provenance":{"party_size":{"source":"default","confidence":0.2},"time":{"source":"user","confidence":1}}}]}`
	// The party is a guess the person can confirm.
	MaybeTwo = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table for two"},"steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2},"provenance":{"party_size":{"source":"inferred","confidence":0.4},"time":{"source":"user","confidence":1}}}]}`
	// HoldAnswer is a plan of one step that only waits.
	HoldAnswer     = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Wait thirty seconds"},"steps":[{"key":"wait","capability":"test.hold","input":{"seconds":30},"provenance":{"seconds":{"source":"user","confidence":1,"quote":"thirty seconds"}}}]}`
	CannotSendMail = `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability can send email."}`
)

// Plans with more than one step that waits for a value of the person (step E of the task contract).
const (
	// TwoOpen is a table and a taxi after it; the number of people and the time of the taxi are not the person's.
	TwoOpen = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table and a taxi"},"steps":[` +
		`{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":1},"provenance":{"party_size":{"source":"default","confidence":0,"quote":""},"time":{"source":"user","confidence":1,"quote":"19:00"}}},` +
		`{"key":"taxi","capability":"taxi.book","dependsOn":["reserve"],"input":{"date":"2030-06-15","time":"18:30"},"provenance":{"time":{"source":"default","confidence":0,"quote":""}}}]}`
	// TwoTables is two reservations of one capability; both leave the number of people to the person, so the field name alone is
	// ambiguous.
	TwoTables = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve two tables"},"steps":[` +
		`{"key":"early","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":1},"provenance":{"party_size":{"source":"default","confidence":0,"quote":""},"time":{"source":"user","confidence":1,"quote":"19:00"}}},` +
		`{"key":"late","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"21:00","party_size":1},"provenance":{"party_size":{"source":"default","confidence":0,"quote":""},"time":{"source":"user","confidence":1,"quote":"21:00"}}}]}`
)

// InterpretValues is an answer that gives the listed values, each as {field, value}.
func InterpretValues(pairs ...string) string {
	var b strings.Builder
	b.WriteString(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[`)
	for i := 0; i+1 < len(pairs); i += 2 {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"field":%q,"value":%q}`, pairs[i], pairs[i+1])
	}
	b.WriteString(`]}]}`)
	return b.String()
}

// Plans for an answer that carries a change (the person answers and changes a value of another step in one sentence).
const (
	// TableOpenTaxiKnown is a table whose number of people is open, and a taxi after it whose time is already in the plan.
	TableOpenTaxiKnown = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table and a taxi"},"steps":[` +
		`{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":1},"provenance":{"party_size":{"source":"default","confidence":0,"quote":""},"time":{"source":"user","confidence":1,"quote":"19:00"}}},` +
		`{"key":"taxi","capability":"taxi.book","dependsOn":["reserve"],"input":{"date":"2030-06-15","time":"19:00"},"provenance":{"time":{"source":"user","confidence":1,"quote":"19:00"}}}]}`
	// TaxiThenTableOpen is a taxi that goes first, so that it has taken effect when the table's number of people is asked.
	TaxiThenTableOpen = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a taxi and a table"},"steps":[` +
		`{"key":"taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:00"},"provenance":{"time":{"source":"user","confidence":1,"quote":"18:00"}}},` +
		`{"key":"reserve","capability":"restaurant.reserve","dependsOn":["taxi"],"input":{"date":"2030-06-15","time":"19:00","party_size":1},"provenance":{"party_size":{"source":"default","confidence":0,"quote":""},"time":{"source":"user","confidence":1,"quote":"19:00"}}}]}`
)

// FirstInList makes a ScriptedChooser name whatever is first in the list, as a small model does when the turn names nothing.
const FirstInList = "first in the list"

// ScriptedChooser answers which piece of work a turn is about, by the text of the turn: the ref it is told to give, or none. A turn it was
// not told about is answered with none. It remembers what it was asked.
type ScriptedChooser struct {
	mu      sync.Mutex
	answers map[string]string
	asked   []interaction.ChooseRequest
	down    bool
	real    interaction.ChooserModel // when set, answers in place of the script, which still records the question: the live lane
}

// NewScriptedChooser returns a chooser that knows no turn.
func NewScriptedChooser() *ScriptedChooser { return &ScriptedChooser{answers: map[string]string{}} }

// On makes the chooser give ref for turns with this text.
func (s *ScriptedChooser) On(text, ref string) *ScriptedChooser {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[text] = ref
	return s
}

// Down makes every call fail from now on, as a model that cannot be reached does.
func (s *ScriptedChooser) Down() { s.mu.Lock(); defer s.mu.Unlock(); s.down = true }

// Asked is what the chooser was asked, in order.
func (s *ScriptedChooser) Asked() []interaction.ChooseRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]interaction.ChooseRequest(nil), s.asked...)
}

// Choose implements interaction.ChooserModel.
func (s *ScriptedChooser) Choose(ctx context.Context, req interaction.ChooseRequest) (json.RawMessage, error) {
	s.mu.Lock()
	if live := s.real; live != nil {
		s.asked = append(s.asked, req)
		s.mu.Unlock()
		return live.Choose(ctx, req)
	}
	defer s.mu.Unlock()
	s.asked = append(s.asked, req)
	if s.down {
		return nil, errors.New("the model is unavailable")
	}
	ref, ok := s.answers[req.TurnText]
	if !ok {
		ref = interaction.None
	}
	if ref == FirstInList {
		ref = req.Candidates[0].Ref
	} else if n := len(s.asked); n > 1 && req.Candidates[0].Number > 1 {
		// The same question in another order, with the refs given anew: the same work is meant.
		for _, was := range s.asked[n-2].Candidates {
			for _, is := range req.Candidates {
				if was.Ref == s.answers[req.TurnText] && was.Number == is.Number {
					ref = is.Ref
				}
			}
		}
	}
	return json.RawMessage(`{"ref":"` + ref + `"}`), nil
}

// overlapWords says each overlap of a goal.achieved fact as the narrator's rule 28 asks: both sides by their words, first.
func overlapWords(v any) string {
	list, _ := v.([]any)
	var parts []string
	for _, o := range list {
		m, _ := o.(map[string]any)
		name := func(side string) string {
			s, _ := m[side].(map[string]any)
			if l, _ := s["label"].(string); l != "" {
				return l
			}
			f, _ := s["fact"].(string)
			return f
		}
		on := ""
		if h, _ := m["holder"].(string); h != "" {
			on = " on " + h
		}
		parts = append(parts, name("a")+" overlaps "+name("b")+on+".")
	}
	return strings.Join(parts, " ")
}

// madeForWords names what was made for a thing that is gone or would go, as the narrator's rule 40 asks.
func madeForWords(data map[string]any) string {
	list, _ := data["made_for_it"].([]any)
	var parts []string
	for _, x := range list {
		m, _ := x.(map[string]any)
		parts = append(parts, fmt.Sprintf("%v at %v", m["type"], m["starts"]))
	}
	text := ""
	if len(parts) > 0 {
		text = "Made for it: " + strings.Join(parts, ", ") + ". "
	}
	if n, _ := data["made_for_it_private"].(float64); n > 0 {
		text += fmt.Sprintf("Private ones: %v. ", n)
	}
	return text
}
