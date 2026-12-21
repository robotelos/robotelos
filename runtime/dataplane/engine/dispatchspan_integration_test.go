//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// These tests pin the state the operation span ends with, for every outcome of every send path:
// succeeded, unknown (the call failed and nothing says it did not happen) and failed (the provider
// refused, or the call was never sent). The span is exported, so its state is a contract.
func TestTheOperationSpanEndsWithTheStateOfTheOutcome(t *testing.T) {
	boom := errors.New("the call failed")
	refused := fmt.Errorf("no: %w", ErrRefused)
	model := func(callErr error) func(*hookRig) func(*runState, op) error {
		return func(h *hookRig) func(*runState, op) error {
			h.e.cfg.Model = funcModel(func(context.Context) error { return callErr })
			return h.dispatchFn
		}
	}
	stepModel := func(callErr error) func(*hookRig) func(*runState, op) error {
		return func(h *hookRig) func(*runState, op) error {
			h.e.cfg.StepModel = funcModel(func(context.Context) error { return callErr })
			return h.stepFn
		}
	}
	typed := func(out ProviderOutcome, err error) func(*hookRig) func(*runState, op) error {
		return func(h *hookRig) func(*runState, op) error {
			h.e.cfg.Providers[staleEffect] = outcomeProvider{invoke: func() (ProviderOutcome, error) { return out, err }}
			return h.dispatchFn
		}
	}
	legacy := func(res json.RawMessage, err error) func(*hookRig) func(*runState, op) error {
		return func(h *hookRig) func(*runState, op) error {
			h.e.cfg.Providers[staleEffect] = funcProvider{invoke: func() (json.RawMessage, error) { return res, err }}
			return h.dispatchFn
		}
	}
	applied := ProviderOutcome{Status: OutcomeApplied, Result: json.RawMessage(`{"ok":true}`), EvidenceReference: "receipt-1"}
	cases := []struct {
		name, key, kind, capability, want string
		arm                               func(h *hookRig) func(st *runState, o op) error
	}{
		{"plan_succeeded", "m1", "model", "model.plan", "succeeded", model(nil)},
		{"plan_unknown", "m1", "model", "model.plan", "unknown", model(boom)},
		{"plan_refused", "m1", "model", "model.plan", "failed", model(refused)},
		{"select_succeeded", selectionKey, "model", "planner", "succeeded", model(nil)},
		{"select_unknown", selectionKey, "model", "planner", "unknown", model(boom)},
		{"outcome_succeeded", staleKey, "capability", staleEffect, "succeeded", typed(applied, nil)},
		{"outcome_unknown", staleKey, "capability", staleEffect, "unknown", typed(ProviderOutcome{Status: OutcomeUnknown}, boom)},
		{"outcome_refused", staleKey, "capability", staleEffect, "failed", typed(ProviderOutcome{Status: OutcomeNotApplied, Reason: "not done"}, nil)},
		{"legacy_succeeded", staleKey, "capability", staleEffect, "succeeded", legacy(json.RawMessage(`{"ok":true}`), nil)},
		{"legacy_unknown", staleKey, "capability", staleEffect, "unknown", legacy(nil, boom)},
		{"legacy_refused", staleKey, "capability", staleEffect, "failed", legacy(nil, refused)},
		{"model_step_succeeded", "k1", "model", steps.CapModelStep, "succeeded", stepModel(nil)},
		{"model_step_unknown", "k1", "model", steps.CapModelStep, "unknown", stepModel(boom)},
		{"model_step_refused", "k1", "model", steps.CapModelStep, "failed", stepModel(refused)},
		{
			"model_step_on_goal_path", "k1", "model", steps.CapModelStep, "failed",
			func(h *hookRig) func(*runState, op) error { return h.dispatchFn },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHookRig(t, c.key, c.kind, c.capability)
			ob := obstest.New(t)
			h.e.tel = newTelemetry(ob.Providers)
			send := c.arm(h)
			st, o := h.load(c.key)
			var retry *modelRetry // a failed model call is retried after a pause: that is its recorded outcome
			if err := send(&st, o); err != nil && (c.want != "unknown" || c.kind != "model" || !errors.As(err, &retry)) {
				t.Fatalf("the send returned %v", err)
			}
			spans := ob.SpansNamed("robotelos.operation")
			if len(spans) != 1 {
				t.Fatalf("%d operation spans ended, want 1", len(spans))
			}
			if want := "robotelos.operation " + c.capability; spans[0].Name() != want {
				t.Errorf("span name = %q, want %q", spans[0].Name(), want)
			}
			var got string
			for _, kv := range spans[0].Attributes() {
				if kv.Key == obs.KeyState {
					got = kv.Value.AsString()
				}
			}
			if got != c.want {
				t.Errorf("span state = %q, want %q", got, c.want)
			}
		})
	}
}
