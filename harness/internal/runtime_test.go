// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"context"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

func assignment(attempt string, epoch uint64, dispatch string) execution.Assignment {
	return execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion,
		ExecutionID:     "run-1",
		AttemptID:       execution.AttemptID(attempt),
		FencingEpoch:    epoch,
		DispatchID:      execution.DispatchID(dispatch),
		PlanRef:         "plan-v1",
		OperationID:     "lookup",
		Input:           map[string]any{"query": "Rome"},
	}
}

func TestStartIsIdempotentPerDispatch(t *testing.T) {
	calls := 0
	runtime := NewRuntime(map[string]Operation{"lookup": func(input map[string]any) (map[string]any, error) {
		calls++
		return map[string]any{"value": input["query"]}, nil
	}})
	a := assignment("attempt-2", 2, "dispatch-1")

	first, err := runtime.Start(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := runtime.Start(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("operation calls = %d, want 1", calls)
	}
	if first.State != execution.StateSucceeded || second.DispatchID != first.DispatchID {
		t.Fatalf("receipts differ: %+v vs %+v", first, second)
	}
}

func TestReusedDispatchWithDifferentIdentityConflicts(t *testing.T) {
	runtime := NewRuntime(map[string]Operation{"lookup": func(map[string]any) (map[string]any, error) { return nil, nil }})
	if _, err := runtime.Start(context.Background(), assignment("attempt-2", 2, "dispatch-1")); err != nil {
		t.Fatal(err)
	}

	_, err := runtime.Start(context.Background(), assignment("attempt-3", 2, "dispatch-1"))

	if !errors.Is(err, execution.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
}

func TestOlderFencingEpochIsRejected(t *testing.T) {
	runtime := NewRuntime(map[string]Operation{"lookup": func(map[string]any) (map[string]any, error) { return nil, nil }})
	if _, err := runtime.Start(context.Background(), assignment("attempt-2", 2, "dispatch-1")); err != nil {
		t.Fatal(err)
	}

	_, err := runtime.Start(context.Background(), assignment("attempt-1", 1, "dispatch-old"))

	if !errors.Is(err, execution.ErrStaleAttempt) {
		t.Fatalf("err = %v, want ErrStaleAttempt", err)
	}
}

func TestUnregisteredOperationIsInvalidRequest(t *testing.T) {
	runtime := NewRuntime(nil)

	_, err := runtime.Start(context.Background(), assignment("attempt-1", 1, "dispatch-1"))

	if !errors.Is(err, execution.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
}

func TestOperationFailureIsReceiptNotError(t *testing.T) {
	runtime := NewRuntime(map[string]Operation{"lookup": func(map[string]any) (map[string]any, error) {
		return nil, errors.New("boom")
	}})

	receipt, err := runtime.Start(context.Background(), assignment("attempt-1", 1, "dispatch-1"))
	if err != nil {
		t.Fatal(err)
	}
	if receipt.State != execution.StateFailed || receipt.ErrorCode != "OPERATION_FAILED" {
		t.Fatalf("receipt = %+v", receipt)
	}
}

func TestInspectUnknownExecutionIsNotFound(t *testing.T) {
	runtime := NewRuntime(nil)

	_, err := runtime.Inspect(context.Background(), "missing")

	if !errors.Is(err, execution.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
