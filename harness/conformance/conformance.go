// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package conformance is the transport-independent test suite for the
// runtime-to-harness contract. Any execution.Harness implementation must pass
// it, whether it runs in-process, in a container, or in a WASI module.
package conformance

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

// Run executes the contract checks against h. Each subtest uses its own
// execution ID, so a single harness instance can serve all of them.
func Run(t *testing.T, h execution.Harness) {
	t.Helper()
	ctx := context.Background()

	t.Run("start runs the operation and returns a succeeded receipt", func(t *testing.T) {
		id := executionID(t)
		receipt, err := h.Start(ctx, assignment(id, "attempt-1", 1, "dispatch-1", "lookup", map[string]any{"query": "Rome"}))
		if err != nil {
			t.Fatal(err)
		}
		if receipt.State != execution.StateSucceeded {
			t.Fatalf("state = %q, want SUCCEEDED", receipt.State)
		}
		if receipt.ExecutionID != id || receipt.DispatchID != "dispatch-1" || receipt.OperationID != "lookup" {
			t.Fatalf("receipt identity mismatch: %+v", receipt)
		}
		if receipt.Result["value"] != "Rome" {
			t.Fatalf("result = %v, want value Rome", receipt.Result)
		}
	})

	t.Run("repeating a dispatch returns the original receipt", func(t *testing.T) {
		id := executionID(t)
		a := assignment(id, "attempt-1", 1, "dispatch-1", "lookup", map[string]any{"query": "Rome"})
		first, err := h.Start(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		second, err := h.Start(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		if first.State != second.State || first.DispatchID != second.DispatchID || first.Result["value"] != second.Result["value"] {
			t.Fatalf("repeat differs: %+v vs %+v", first, second)
		}
	})

	t.Run("reusing a dispatch ID for a different attempt conflicts", func(t *testing.T) {
		id := executionID(t)
		if _, err := h.Start(ctx, assignment(id, "attempt-2", 2, "dispatch-1", "lookup", nil)); err != nil {
			t.Fatal(err)
		}
		_, err := h.Start(ctx, assignment(id, "attempt-3", 2, "dispatch-1", "lookup", nil))
		if !errors.Is(err, execution.ErrConflict) {
			t.Fatalf("err = %v, want ErrConflict", err)
		}
	})

	t.Run("an older fencing epoch is rejected as stale", func(t *testing.T) {
		id := executionID(t)
		if _, err := h.Start(ctx, assignment(id, "attempt-2", 2, "dispatch-1", "lookup", nil)); err != nil {
			t.Fatal(err)
		}
		_, err := h.Start(ctx, assignment(id, "attempt-1", 1, "dispatch-old", "lookup", nil))
		if !errors.Is(err, execution.ErrStaleAttempt) {
			t.Fatalf("err = %v, want ErrStaleAttempt", err)
		}
	})

	t.Run("an unregistered operation is an invalid request", func(t *testing.T) {
		_, err := h.Start(ctx, assignment(executionID(t), "attempt-1", 1, "dispatch-1", "no-such-operation", nil))
		if !errors.Is(err, execution.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
	})

	t.Run("an assignment with the wrong protocol version is an invalid request", func(t *testing.T) {
		a := assignment(executionID(t), "attempt-1", 1, "dispatch-1", "lookup", nil)
		a.ProtocolVersion = "v0"
		_, err := h.Start(ctx, a)
		if !errors.Is(err, execution.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
	})

	t.Run("a failing operation yields a FAILED receipt, not an error", func(t *testing.T) {
		receipt, err := h.Start(ctx, assignment(executionID(t), "attempt-1", 1, "dispatch-1", "fail", nil))
		if err != nil {
			t.Fatal(err)
		}
		if receipt.State != execution.StateFailed || receipt.ErrorCode == "" {
			t.Fatalf("receipt = %+v, want FAILED with an error code", receipt)
		}
	})

	t.Run("inspect returns the latest receipt after start", func(t *testing.T) {
		id := executionID(t)
		if _, err := h.Start(ctx, assignment(id, "attempt-1", 1, "dispatch-1", "lookup", map[string]any{"query": "Rome"})); err != nil {
			t.Fatal(err)
		}
		status, err := h.Inspect(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if status.State != execution.StateSucceeded || status.Receipt == nil || status.Receipt.DispatchID != "dispatch-1" {
			t.Fatalf("status = %+v", status)
		}
	})

	t.Run("inspect of an unknown execution is not found", func(t *testing.T) {
		_, err := h.Inspect(ctx, executionID(t))
		if !errors.Is(err, execution.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
}

// executionID derives a unique, transport-safe ID from the subtest name.
func executionID(t *testing.T) execution.ExecutionID {
	t.Helper()
	return execution.ExecutionID(strings.ToLower(strings.ReplaceAll(t.Name(), " ", "-")))
}

func assignment(id execution.ExecutionID, attempt string, epoch uint64, dispatch, operation string, input map[string]any) execution.Assignment {
	return execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion,
		ExecutionID:     id,
		AttemptID:       execution.AttemptID(attempt),
		FencingEpoch:    epoch,
		DispatchID:      execution.DispatchID(dispatch),
		PlanRef:         "plan-v1",
		OperationID:     operation,
		Input:           input,
	}
}
