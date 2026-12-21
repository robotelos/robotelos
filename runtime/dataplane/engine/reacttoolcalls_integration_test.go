//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

const toolCalls = "robotelos.react.tool.calls"

// An Operation that is UNKNOWN can still be recorded as SUCCEEDED when the reconciliation finds the
// result. The counter counts every outcome a call reaches, so that one call is counted twice: once as
// unknown and once as ok. This pins that known gap (REACT-STRATEGY-TASKS.md, task 5).
func TestAToolCallThatIsUnknownAndThenSucceedsIsCountedTwice(t *testing.T) {
	h := newHookRig(t, "m1/t0", "capability", steps.ToolKindMCP)
	ob := obstest.New(t)
	h.e.tel = newTelemetry(ob.Providers)
	h.exec(`UPDATE robotelos_engine_operations SET state = 'DISPATCHING', attempt = 1 WHERE run_id = $1`, h.runID)
	st, o := h.load("m1/t0")

	if err := h.e.recordTx(h.ctx, &st, o, 1, steps.StateUnknown, "lost", nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.e.recordTx(h.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(`{"text":"pong"}`), nil, ""); err != nil {
		t.Fatal(err)
	}
	// A late repeat changes nothing in the ledger and counts nothing.
	if err := h.e.recordTx(h.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(`{"text":"pong"}`), nil, ""); err != nil {
		t.Fatal(err)
	}

	if n := ob.Count(toolCalls, "robotelos.tool.kind", "mcp", "robotelos.outcome", "unknown"); n != 1 {
		t.Errorf("unknown: %d, want 1", n)
	}
	if n := ob.Count(toolCalls, "robotelos.tool.kind", "mcp", "robotelos.outcome", "ok"); n != 1 {
		t.Errorf("ok: %d, want 1", n)
	}
}

// Every outcome of the closed set, from the state an Operation of the mcp capability reaches.
func TestAToolCallIsCountedByItsOutcome(t *testing.T) {
	cases := []struct {
		name, want string
		state      steps.OpState
		result     string
	}{
		{"ok", "ok", steps.StateSucceeded, `{"text":"pong"}`},
		{"error_result", "error_result", steps.StateSucceeded, `{"is_error":true,"text":"bad"}`},
		{"unknown", "unknown", steps.StateUnknown, ""},
		{"refused", "refused", steps.StateFailed, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHookRig(t, "m1/t0", "capability", steps.ToolKindMCP)
			ob := obstest.New(t)
			h.e.tel = newTelemetry(ob.Providers)
			h.exec(`UPDATE robotelos_engine_operations SET state = 'DISPATCHING', attempt = 1 WHERE run_id = $1`, h.runID)
			st, o := h.load("m1/t0")
			var result json.RawMessage
			if c.result != "" {
				result = json.RawMessage(c.result)
			}
			if err := h.e.recordTx(h.ctx, &st, o, 1, c.state, "x", result, nil, ""); err != nil {
				t.Fatal(err)
			}
			if n := ob.Count(toolCalls, "robotelos.tool.kind", "mcp", "robotelos.outcome", c.want); n != 1 {
				t.Errorf("%s: %d, want 1", c.want, n)
			}
			if bad := ob.UnboundedMetricAttributes(); len(bad) != 0 {
				t.Errorf("unbounded attributes: %v", bad)
			}
		})
	}
}

// Another capability never reaches the counter.
func TestAnotherCapabilityIsNotCountedAsAToolCall(t *testing.T) {
	h := newHookRig(t, staleKey, "capability", staleEffect)
	ob := obstest.New(t)
	h.e.tel = newTelemetry(ob.Providers)
	h.exec(`UPDATE robotelos_engine_operations SET state = 'DISPATCHING', attempt = 1 WHERE run_id = $1`, h.runID)
	st, o := h.load(staleKey)
	if err := h.e.recordTx(h.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(`{"ok":true}`), nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := ob.Metric(toolCalls); ok {
		t.Error("a goal-path capability was counted as a react tool call")
	}
}
