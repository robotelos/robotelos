//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// These tests pin Hooks.AfterDispatch: it fires after the call was sent, whatever the call returned,
// and before the outcome is recorded. A hook that returns ErrCrash leaves the Operation DISPATCHING,
// as a process that died after the send would. It fires in dispatch and in dispatchStep, and it does
// not fire where nothing was sent.

// hookRig is a staleRig with an Operation under the given key, and a hook that remembers what fired.
type hookRig struct {
	*staleRig
	events []string // "send" and "hook", in the order they happened
	keys   []string // the keys the hook received
}

func newHookRig(t *testing.T, key, kind, capability string) *hookRig {
	t.Helper()
	h := &hookRig{staleRig: newStaleRig(t)}
	h.exec(`
		INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, attempt, dispatch_epoch)
		VALUES ($1, $2, 'acct_1', $3, $4, '{}', 'sha256:x', $1 || '/' || $2, 'AUTHORIZED', 0, 1)`,
		h.runID, key, kind, capability)
	h.exec(`UPDATE robotelos_engine_runs SET epoch = 2, owner = 'engine-B', lease_until = now() + interval '1 minute' WHERE run_id = $1`, h.runID)
	return h
}

func (h *hookRig) load(key string) (runState, op) {
	h.t.Helper()
	st, err := h.e.load(h.ctx, h.runID)
	if err != nil {
		h.t.Fatal(err)
	}
	o, ok := st.Ops[key]
	if !ok {
		h.t.Fatalf("the operation %s was not loaded", key)
	}
	return st, o
}

// sent is what every fake provider does when it is called: the row must already say DISPATCHING, attempt 1.
func (h *hookRig) sent() {
	h.t.Helper()
	h.events = append(h.events, "send")
	if got := h.str(opState); got != "DISPATCHING/1" {
		h.t.Errorf("the operation was %s when the provider was called, want DISPATCHING/1", got)
	}
}

func (h *hookRig) hook(ret error) {
	h.e.cfg.Hooks.AfterDispatch = func(key string) error {
		h.events = append(h.events, "hook")
		h.keys = append(h.keys, key)
		return ret
	}
}

func (h *hookRig) dispatchFn(st *runState, o op) error { return h.e.dispatch(h.ctx, st, o) }

func (h *hookRig) stepFn(st *runState, o op) error { return h.e.dispatchStep(h.ctx, st, o, Agent{}) }

// funcProvider is a legacy Provider.
type funcProvider struct {
	invoke func() (json.RawMessage, error)
}

func (p funcProvider) Invoke(context.Context, Call) (json.RawMessage, error) { return p.invoke() }
func (funcProvider) Lookup(context.Context, Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// outcomeProvider is a typed OutcomeProvider.
type outcomeProvider struct {
	invoke func() (ProviderOutcome, error)
}

func (p outcomeProvider) InvokeOutcome(context.Context, Call) (ProviderOutcome, error) {
	return p.invoke()
}

func (outcomeProvider) LookupOutcome(context.Context, Call) (ProviderOutcome, bool, error) {
	return ProviderOutcome{}, false, nil
}

func (outcomeProvider) Invoke(context.Context, Call) (json.RawMessage, error) {
	return nil, errors.New("the legacy path is not used by a typed provider")
}

func (outcomeProvider) Lookup(context.Context, Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func TestAfterDispatchFiresAfterEverySend(t *testing.T) {
	boom := errors.New("the call failed")
	model := func(callErr error) func(*hookRig) func(*runState, op) error {
		return func(h *hookRig) func(*runState, op) error {
			h.e.cfg.Model = funcModel(func(context.Context) error { h.sent(); return callErr })
			return h.dispatchFn
		}
	}
	stepModel := func(callErr error) func(*hookRig) func(*runState, op) error {
		return func(h *hookRig) func(*runState, op) error {
			h.e.cfg.StepModel = funcModel(func(context.Context) error { h.sent(); return callErr })
			return h.stepFn
		}
	}
	typed := func(out ProviderOutcome, err error) func(*hookRig) func(*runState, op) error {
		return func(h *hookRig) func(*runState, op) error {
			h.e.cfg.Providers[staleEffect] = outcomeProvider{invoke: func() (ProviderOutcome, error) { h.sent(); return out, err }}
			return h.dispatchFn
		}
	}
	legacy := func(res json.RawMessage, err error) func(*hookRig) func(*runState, op) error {
		return func(h *hookRig) func(*runState, op) error {
			h.e.cfg.Providers[staleEffect] = funcProvider{invoke: func() (json.RawMessage, error) { h.sent(); return res, err }}
			return h.dispatchFn
		}
	}
	cases := []struct {
		name, key, kind, capability string
		arm                         func(h *hookRig) func(st *runState, o op) error
	}{
		{"plan", "m1", "model", "model.plan", model(nil)},
		{"plan_error", "m1", "model", "model.plan", model(boom)},
		{"select", selectionKey, "model", "planner", model(nil)},
		{"select_error", selectionKey, "model", "planner", model(boom)},
		{"rhythm", rhythmKey, "model", "planner", model(nil)},
		{"rhythm_error", rhythmKey, "model", "planner", model(boom)},
		{"refer", referPrefix + "taxi", "model", "planner", model(nil)},
		{"refer_error", referPrefix + "taxi", "model", "planner", model(boom)},
		{
			"outcome", staleKey, "capability", staleEffect,
			typed(ProviderOutcome{Status: OutcomeApplied, Result: json.RawMessage(`{"ok":true}`), EvidenceReference: "receipt-1"}, nil),
		},
		{"outcome_error", staleKey, "capability", staleEffect, typed(ProviderOutcome{Status: OutcomeUnknown}, boom)},
		{"legacy", staleKey, "capability", staleEffect, legacy(json.RawMessage(`{"ok":true}`), nil)},
		{"legacy_error", staleKey, "capability", staleEffect, legacy(nil, boom)},
		{"model_step", "k1", "model", steps.CapModelStep, stepModel(nil)},
		{"model_step_error", "k1", "model", steps.CapModelStep, stepModel(boom)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHookRig(t, c.key, c.kind, c.capability)
			send := c.arm(h)
			h.hook(ErrCrash)
			st, o := h.load(c.key)
			if err := send(&st, o); !errors.Is(err, ErrCrash) {
				t.Fatalf("the send returned %v, want ErrCrash", err)
			}
			if got := h.events; len(got) != 2 || got[0] != "send" || got[1] != "hook" {
				t.Errorf("events = %v, want the provider called, then the hook", got)
			}
			if len(h.keys) != 1 || h.keys[0] != c.key {
				t.Errorf("the hook received the keys %v, want [%s]", h.keys, c.key)
			}
			if got := h.str(opState); got != "DISPATCHING/1" {
				t.Errorf("the operation is %s after the hook, want DISPATCHING/1 (unrecorded)", got)
			}
			if got := h.str(`SELECT result::text FROM robotelos_engine_operations WHERE run_id = $1`); got != "" {
				t.Errorf("a result %q was recorded, want none", got)
			}
		})
	}
}

func TestAfterDispatchReturningNilLetsTheOutcomeBeRecorded(t *testing.T) {
	for _, p := range modelPaths {
		t.Run(p.name, func(t *testing.T) {
			h := newHookRig(t, staleKey, "model", p.capability)
			h.hook(nil)
			st, o := h.load(staleKey)
			if err := p.send(h.ctx, h.e, func(context.Context) error { h.sent(); return nil }, &st, o); err != nil {
				t.Fatalf("send returned %v", err)
			}
			if len(h.events) != 2 || h.events[1] != "hook" {
				t.Errorf("events = %v, want the provider called, then the hook", h.events)
			}
			if got := h.str(opState); got != "SUCCEEDED/1" {
				t.Errorf("the operation is %s, want SUCCEEDED/1", got)
			}
		})
	}
	t.Run("capability", func(t *testing.T) {
		h := newHookRig(t, staleKey, "capability", staleEffect)
		h.e.cfg.Providers[staleEffect] = funcProvider{invoke: func() (json.RawMessage, error) {
			h.sent()
			return json.RawMessage(`{"ok":true}`), nil
		}}
		h.hook(nil)
		st, o := h.load(staleKey)
		if err := h.e.dispatch(h.ctx, &st, o); err != nil {
			t.Fatalf("dispatch returned %v", err)
		}
		if len(h.events) != 2 || h.events[1] != "hook" {
			t.Errorf("events = %v, want the provider called, then the hook", h.events)
		}
		if got := h.str(opState); got != "SUCCEEDED/1" {
			t.Errorf("the operation is %s, want SUCCEEDED/1", got)
		}
	})
}

func TestAfterDispatchDoesNotFireWhenNothingWasSent(t *testing.T) {
	cases := []struct {
		name, kind, capability string
		prepare                func(h *hookRig)
		send                   func(h *hookRig, st *runState, o op) error
	}{
		{
			name: "no_provider", kind: "capability", capability: "shop.none",
			send: func(h *hookRig, st *runState, o op) error { return h.dispatchFn(st, o) },
		},
		{
			name: "admit_refusal", kind: "model", capability: "model.plan",
			prepare: func(h *hookRig) {
				h.e.cfg.Agents = refusingAdmitter{}
				h.e.cfg.Model = funcModel(func(context.Context) error { h.sent(); return nil })
			},
			send: func(h *hookRig, st *runState, o op) error {
				st.Request.AgentID = "agent_x" // admission is asked only for a run that names an agent
				return h.dispatchFn(st, o)
			},
		},
		{
			name: "model_step_on_goal_path", kind: "model", capability: steps.CapModelStep,
			prepare: func(h *hookRig) { h.e.cfg.Model = funcModel(func(context.Context) error { h.sent(); return nil }) },
			send:    func(h *hookRig, st *runState, o op) error { return h.dispatchFn(st, o) },
		},
		{
			name: "decode_failure", kind: "model", capability: steps.CapModelStep,
			prepare: func(h *hookRig) {
				h.e.cfg.StepModel = funcModel(func(context.Context) error { h.sent(); return nil })
				h.exec(`UPDATE robotelos_engine_operations SET input = '"not an object"' WHERE run_id = $1`, h.runID)
			},
			send: func(h *hookRig, st *runState, o op) error { return h.stepFn(st, o) },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHookRig(t, staleKey, c.kind, c.capability)
			if c.prepare != nil {
				c.prepare(h)
			}
			h.hook(ErrCrash)
			st, o := h.load(staleKey)
			if err := c.send(h, &st, o); err != nil {
				t.Fatalf("the send returned %v, want the refusal recorded", err)
			}
			if len(h.events) != 0 {
				t.Errorf("events = %v, want nothing sent and no hook", h.events)
			}
			if got := h.str(opState); got != "FAILED/1" {
				t.Errorf("the operation is %s, want FAILED/1", got)
			}
		})
	}
}

// An Operation that was sent or settled since it was read is not sent again from that read: the
// stale branch (engine.go, errStale) returns before any send and fires no hook.
func TestAfterDispatchDoesNotFireForAStaleRead(t *testing.T) {
	h := newHookRig(t, staleKey, "capability", staleEffect)
	h.e.cfg.Providers[staleEffect] = funcProvider{invoke: func() (json.RawMessage, error) {
		h.sent()
		return json.RawMessage(`{"ok":true}`), nil
	}}
	h.hook(ErrCrash)
	st, o := h.load(staleKey) // read while AUTHORIZED
	h.exec(`UPDATE robotelos_engine_operations SET state = 'SUCCEEDED' WHERE run_id = $1`, h.runID)
	if err := h.e.dispatch(h.ctx, &st, o); !errors.Is(err, errStale) {
		t.Fatalf("dispatch returned %v, want errStale", err)
	}
	if len(h.events) != 0 {
		t.Errorf("events = %v, want nothing sent and no hook", h.events)
	}
}

// refusingAdmitter says that the agent is not available to the conversation.
type refusingAdmitter struct{}

func (refusingAdmitter) Admit(context.Context, string, string, string, Origin) (Agent, error) {
	return Agent{}, errors.New("not available")
}
