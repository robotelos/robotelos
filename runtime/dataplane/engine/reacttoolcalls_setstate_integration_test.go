//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// toolRig is a hookRig whose Operation has the given state and attempt, with a fresh observer.
func toolRig(t *testing.T, kind, capability string, state steps.OpState, attempt int) (*hookRig, *obstest.Observer) {
	t.Helper()
	h := newHookRig(t, "m1/t0", kind, capability)
	ob := obstest.New(t)
	h.e.tel = newTelemetry(ob.Providers)
	h.exec(`UPDATE robotelos_engine_operations SET state = $2, attempt = $3 WHERE run_id = $1`, h.runID, string(state), attempt)
	return h, ob
}

// wantCalls asserts the whole counter: ok, error_result, unknown, refused.
func wantCalls(t *testing.T, ob *obstest.Observer, ok, unknown, refused int64) {
	t.Helper()
	for outcome, want := range map[string]int64{"ok": ok, "error_result": 0, "unknown": unknown, "refused": refused} {
		if got := ob.Count(toolCalls, "robotelos.tool.kind", "mcp", "robotelos.outcome", outcome); got != want {
			t.Errorf("%s: %d, want %d", outcome, got, want)
		}
	}
}

func (h *hookRig) abandon() {
	h.t.Helper()
	h.exec(`
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason, status, outcome)
		VALUES ('cmd_tool', 'acct_1', 'conv_stale', $1, 'ABANDON', 'stop', 'APPLIED', 'ABANDONED')`, h.runID)
}

func (h *hookRig) settle() {
	h.t.Helper()
	st, _ := h.load("m1/t0")
	if _, err := h.e.settleAbandoned(h.ctx, &st); err != nil {
		h.t.Fatal(err)
	}
}

// Crash recovery moves a DISPATCHING call to UNKNOWN, and with no provider to ask the same pass moves
// it on to FAILED: one call, counted as unknown and then as refused (the documented double count).
func TestCrashRecoveryOfAToolCallCountsUnknown(t *testing.T) {
	h, ob := toolRig(t, "capability", steps.ToolKindMCP, steps.StateDispatching, 1)
	st, o := h.load("m1/t0")
	if err := h.e.advanceOp(h.ctx, &st, o); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, ob, 0, 1, 1)
}

// Abandoning a call that may have been sent counts it unknown; settling it again, with no provider
// to ask, makes it FAILED, so it counts refused after unknown.
func TestAbandoningAToolCallCountsUnknownThenRefused(t *testing.T) {
	for _, c := range []struct {
		name    string
		state   steps.OpState
		attempt int
	}{
		{"dispatching", steps.StateDispatching, 1},
		{"authorized after an attempt", steps.StateAuthorized, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, ob := toolRig(t, "capability", steps.ToolKindMCP, c.state, c.attempt)
			h.abandon()
			h.settle()
			wantCalls(t, ob, 0, 1, 0)
			h.settle()
			wantCalls(t, ob, 0, 1, 1)
		})
	}
}

// A call that was never sent and is cancelled counts nothing.
func TestCancellingAnUnsentToolCallCountsNothing(t *testing.T) {
	h, ob := toolRig(t, "capability", steps.ToolKindMCP, steps.StateAuthorized, 0)
	h.abandon()
	h.settle()
	if got := h.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1`); got != "CANCELLED" {
		t.Fatalf("state %s, want CANCELLED", got)
	}
	if _, ok := ob.Metric(toolCalls); ok {
		t.Error("a cancelled call was counted")
	}
}

// A model step that fails is not a tool call.
func TestAFailedModelStepIsNotCountedAsAToolCall(t *testing.T) {
	h, ob := toolRig(t, "model", "model.step", steps.StateUnknown, maxModelAttempts)
	st, o := h.load("m1/t0")
	if err := h.e.advanceOp(h.ctx, &st, o); err != nil {
		t.Fatal(err)
	}
	if got := h.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1`); got != "FAILED" {
		t.Fatalf("state %s, want FAILED", got)
	}
	if _, ok := ob.Metric(toolCalls); ok {
		t.Error("a failed model step was counted")
	}
}

// A decision that is stale, or fenced off by a newer epoch, changes nothing and counts nothing.
func TestARefusedStateChangeCountsNothing(t *testing.T) {
	t.Run("stale", func(t *testing.T) {
		h, ob := toolRig(t, "capability", steps.ToolKindMCP, steps.StateDispatching, 1)
		st, o := h.load("m1/t0")
		h.exec(`UPDATE robotelos_engine_operations SET state = 'SUCCEEDED' WHERE run_id = $1`, h.runID)
		if err := h.e.setState(h.ctx, &st, o, steps.StateUnknown, ""); !errors.Is(err, errStale) {
			t.Errorf("got %v, want errStale", err)
		}
		if _, ok := ob.Metric(toolCalls); ok {
			t.Error("a stale change was counted")
		}
	})
	t.Run("fenced", func(t *testing.T) {
		h, ob := toolRig(t, "capability", steps.ToolKindMCP, steps.StateDispatching, 1)
		st, o := h.load("m1/t0")
		h.exec(`UPDATE robotelos_engine_runs SET epoch = epoch + 1 WHERE run_id = $1`, h.runID)
		if err := h.e.setState(h.ctx, &st, o, steps.StateUnknown, ""); !errors.Is(err, errFenced) {
			t.Errorf("got %v, want errFenced", err)
		}
		if _, ok := ob.Metric(toolCalls); ok {
			t.Error("a fenced change was counted")
		}
	})
}

// A stored result that does not have the shape of a tool output is counted as ok, and does not panic.
func TestACorruptToolResultIsCountedAsOk(t *testing.T) {
	for _, result := range []string{`"text"`, `[1,2]`, `{"is_error":"yes"}`, `null`} {
		t.Run(result, func(t *testing.T) {
			h, ob := toolRig(t, "capability", steps.ToolKindMCP, steps.StateDispatching, 1)
			st, o := h.load("m1/t0")
			if err := h.e.recordTx(h.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(result), nil, ""); err != nil {
				t.Fatal(err)
			}
			wantCalls(t, ob, 1, 0, 0)
		})
	}
}
