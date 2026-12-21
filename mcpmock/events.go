// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// Event changes the answers of one tool after calls of another: once it fired, a call of Flips whose input the base
// table answers gets To instead. It fires after AfterCalls applied calls of Tool whose input matches Input, or when
// Advance names it. An applied call is one Counts.Effects counts: a Result or Refusal answer, or the first answer of
// a LostAnswer fixture under its key; a repeat under a stored key, a protocol error and a call without a fixture are
// not, and concurrent calls under one key count once. One window stays open: if the event fires while concurrent
// calls under one key of a flipped LostAnswer tool are running, one call may claim the lost answer and another may get
// To and apply again, so that key can have two effects.
//
// Input selects the calls of Tool that count. Only a nil or empty Input means any input; otherwise it is one JSON
// value compared as canonical JSON, as MemoryFixtures compares, so {} and null both mean a call without arguments.
// AfterCalls 0 means the event fires only through Advance.
type Event struct {
	Name       string
	Tool       string
	Input      json.RawMessage
	AfterCalls int
	Flips      string
	To         Fixture
}

// EventFixtures is a Fixtures that answers from a base table and applies events to it. The answers of an event's
// Tool never change; only the calls of its Flips do, and only for inputs the base table answers, so an unknown input
// still fails with fixture_not_found. A lost answer of the flipped tool stored before the event fired is repeated as
// it was: the server looks up the idempotency key before it asks Match.
//
// An EventFixtures serves one handler: the constructor of the first handler that declares its tools binds it, a
// second binding is refused, and Match fails while it is unbound. Its state lives in the instance and is safe for
// concurrent use.
//
// It forwards the seams of its base: it is always an AnswerStore, which uses the base's store when the base has one
// and an in-memory store of the instance otherwise; the base's ToolValidator runs before the events are checked and
// bound, and the base's EffectObserver before a call counts towards the events.
type EventFixtures struct {
	base   Fixtures
	memory *memoryAnswers

	mu      sync.Mutex
	bound   bool
	events  []*eventState
	byName  map[string]*eventState
	byFlips map[string]*eventState
}

type eventState struct {
	Event
	anyInput bool
	input    string
	calls    int
	fired    bool
}

// NewEventFixtures decorates base with the events. It refuses a nil base, an empty or repeated event name, an
// event that flips its own tool, a negative AfterCalls, an Input that is not one JSON value, a To that is not a
// Result or Refusal, two events that flip the same tool, and events whose tools flip each other in a cycle.
func NewEventFixtures(base Fixtures, events []Event) (*EventFixtures, error) {
	if base == nil {
		return nil, errors.New("mcpmock: base fixtures are nil")
	}
	ef := &EventFixtures{base: base, memory: newMemoryAnswers(), byName: map[string]*eventState{}, byFlips: map[string]*eventState{}}
	for _, ev := range events {
		st, err := newEventState(ev)
		if err != nil {
			return nil, err
		}
		if ef.byName[ev.Name] != nil {
			return nil, fmt.Errorf("mcpmock: event %q: declared twice", ev.Name)
		}
		if other := ef.byFlips[ev.Flips]; other != nil {
			return nil, fmt.Errorf("mcpmock: event %q: tool %q is flipped by two events (%q and %q)", ev.Name, ev.Flips, other.Name, ev.Name)
		}
		ef.byName[ev.Name] = st
		ef.byFlips[ev.Flips] = st
		ef.events = append(ef.events, st)
	}
	if err := ef.checkCycles(); err != nil {
		return nil, err
	}
	return ef, nil
}

func newEventState(ev Event) (*eventState, error) {
	switch {
	case ev.Name == "":
		return nil, fmt.Errorf("mcpmock: event of tool %q: empty name", ev.Tool)
	case ev.Tool == "" || ev.Flips == "":
		return nil, fmt.Errorf("mcpmock: event %q: Tool and Flips are required", ev.Name)
	case ev.Flips == ev.Tool:
		return nil, fmt.Errorf("mcpmock: event %q: flips its own tool %q", ev.Name, ev.Tool)
	case ev.AfterCalls < 0:
		return nil, fmt.Errorf("mcpmock: event %q: negative AfterCalls %d", ev.Name, ev.AfterCalls)
	case ev.To.Behavior != Result && ev.To.Behavior != Refusal:
		return nil, fmt.Errorf("mcpmock: event %q: behavior %q of To, want %q or %q", ev.Name, ev.To.Behavior, Result, Refusal)
	}
	st := &eventState{Event: ev, anyInput: len(bytes.TrimSpace(ev.Input)) == 0}
	if !st.anyInput {
		canonical, err := CanonicalInput(ev.Input)
		if err != nil {
			return nil, fmt.Errorf("mcpmock: event %q: input: %w", ev.Name, err)
		}
		st.input = string(canonical)
	}
	return st, nil
}

// checkCycles refuses events whose tools flip each other in a cycle. Each tool is flipped by at most one event, so
// a walk backwards from a tool through the events that flip it either ends or comes back.
func (e *EventFixtures) checkCycles() error {
	for _, start := range e.events {
		seen := map[string]bool{start.Flips: true}
		for st := start; st != nil; st = e.byFlips[st.Tool] {
			if seen[st.Tool] {
				return fmt.Errorf("mcpmock: event %q: the events flip their tools in a cycle", start.Name)
			}
			seen[st.Tool] = true
		}
	}
	return nil
}

// Match implements Fixtures.
func (e *EventFixtures) Match(ctx context.Context, c Call) (Fixture, bool, error) {
	e.mu.Lock()
	bound := e.bound
	e.mu.Unlock()
	if !bound {
		return Fixture{}, false, errors.New("mcpmock: event fixtures are not bound to a handler")
	}
	fixture, ok, err := e.base.Match(ctx, c)
	if err != nil || !ok {
		return fixture, ok, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if st := e.byFlips[c.Tool]; st != nil && st.fired {
		return st.To, true, nil
	}
	return fixture, true, nil
}

// Advance fires the named event now. Firing a fired event again does nothing; an unknown name is an error.
func (e *EventFixtures) Advance(name string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := e.byName[name]
	if st == nil {
		return fmt.Errorf("mcpmock: unknown event %q", name)
	}
	st.fired = true
	return nil
}

// ObserveEffect implements EffectObserver: the base observes the call first, if it observes calls, and only when it
// accepts it does the call count towards the events of its tool.
func (e *EventFixtures) ObserveEffect(ctx context.Context, c Call) error {
	if o, ok := e.base.(EffectObserver); ok {
		if err := o.ObserveEffect(ctx, c); err != nil {
			return fmt.Errorf("mcpmock: base fixtures: %w", err)
		}
	}
	canonical := canonicalOrRaw(c.Input)
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, st := range e.events {
		if st.Tool != c.Tool || st.fired || st.AfterCalls == 0 || (!st.anyInput && st.input != canonical) {
			continue
		}
		st.calls++
		if st.calls >= st.AfterCalls {
			st.fired = true
		}
	}
	return nil
}

// ValidateTools implements ToolValidator: the base validates the tools first, if it validates them; then every event
// must name declared tools, and the instance binds to the handler being built.
func (e *EventFixtures) ValidateTools(tools []string) error {
	if v, ok := e.base.(ToolValidator); ok {
		if err := v.ValidateTools(tools); err != nil {
			return fmt.Errorf("base fixtures: %w", err)
		}
	}
	for _, st := range e.events {
		for _, name := range []string{st.Tool, st.Flips} {
			if !slices.Contains(tools, name) {
				return fmt.Errorf("event %q: tool %q is not declared", st.Name, name)
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.bound {
		return errors.New("event fixtures are already bound to a handler")
	}
	e.bound = true
	return nil
}

// answers is the AnswerStore of the base when it has one, else the in-memory store of the instance.
func (e *EventFixtures) answers() AnswerStore {
	if s, ok := e.base.(AnswerStore); ok {
		return s
	}
	return e.memory
}

// Lookup implements AnswerStore by forwarding to the base's store, or to the instance's in-memory store.
func (e *EventFixtures) Lookup(ctx context.Context, c Call, canonicalInput string) (StoredAnswer, ClaimResult, error) {
	a, r, err := e.answers().Lookup(ctx, c, canonicalInput)
	if err != nil {
		return a, r, fmt.Errorf("mcpmock: lookup: %w", err)
	}
	return a, r, nil
}

// Claim implements AnswerStore by forwarding to the base's store, or to the instance's in-memory store.
func (e *EventFixtures) Claim(ctx context.Context, c Call, canonicalInput string, a StoredAnswer) (StoredAnswer, ClaimResult, error) {
	stored, r, err := e.answers().Claim(ctx, c, canonicalInput, a)
	if err != nil {
		return stored, r, fmt.Errorf("mcpmock: claim: %w", err)
	}
	return stored, r, nil
}

// Dropped implements AnswerStore by forwarding to the base's store, or to the instance's in-memory store.
func (e *EventFixtures) Dropped(ctx context.Context, key string) error {
	if err := e.answers().Dropped(ctx, key); err != nil {
		return fmt.Errorf("mcpmock: dropped: %w", err)
	}
	return nil
}
