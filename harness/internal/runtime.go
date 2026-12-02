// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package harness implements the runtime-to-harness contract for the harness
// that runs inside an execution environment. The core logic here has no
// transport; grpc.go and client.go carry it over gRPC.
package harness

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

// Operation is a named unit of work the harness can run.
type Operation func(input map[string]any) (map[string]any, error)

// Runtime accepts assignments, runs registered operations once per dispatch,
// and fences out older attempts of the same execution.
type Runtime struct {
	mu         sync.Mutex
	operations map[string]Operation
	current    map[execution.ExecutionID]execution.Receipt
	epochs     map[execution.ExecutionID]uint64
}

var _ execution.Harness = (*Runtime)(nil)

// NewRuntime returns a Runtime that can run the given operations.
func NewRuntime(operations map[string]Operation) *Runtime {
	cloned := make(map[string]Operation, len(operations))
	maps.Copy(cloned, operations)
	return &Runtime{
		operations: cloned,
		current:    make(map[execution.ExecutionID]execution.Receipt),
		epochs:     make(map[execution.ExecutionID]uint64),
	}
}

// Start runs an assignment. A repeated dispatch returns the original receipt
// without running the operation again. An assignment with an older fencing
// epoch than one already accepted for the execution returns ErrStaleAttempt.
// A reused dispatch ID with different identity returns ErrConflict.
func (r *Runtime) Start(_ context.Context, assignment execution.Assignment) (execution.Receipt, error) {
	if err := assignment.Validate(); err != nil {
		return execution.Receipt{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if prior, ok := r.current[assignment.ExecutionID]; ok {
		if prior.DispatchID == assignment.DispatchID {
			if prior.AttemptID != assignment.AttemptID || prior.FencingEpoch != assignment.FencingEpoch || prior.OperationID != assignment.OperationID {
				return execution.Receipt{}, execution.ErrConflict
			}
			return prior, nil
		}
		if assignment.FencingEpoch <= r.epochs[assignment.ExecutionID] {
			return execution.Receipt{}, execution.ErrStaleAttempt
		}
	}
	operation, ok := r.operations[assignment.OperationID]
	if !ok {
		return execution.Receipt{}, fmt.Errorf("%w: operation %q is not registered", execution.ErrInvalidRequest, assignment.OperationID)
	}

	result, err := operation(assignment.Input)
	receipt := execution.Receipt{
		ProtocolVersion: execution.ProtocolVersion,
		ExecutionID:     assignment.ExecutionID,
		AttemptID:       assignment.AttemptID,
		FencingEpoch:    assignment.FencingEpoch,
		DispatchID:      assignment.DispatchID,
		OperationID:     assignment.OperationID,
	}
	if err != nil {
		receipt.State = execution.StateFailed
		receipt.ErrorCode = "OPERATION_FAILED"
	} else {
		receipt.State = execution.StateSucceeded
		receipt.Result = result
	}
	r.current[assignment.ExecutionID] = receipt
	r.epochs[assignment.ExecutionID] = assignment.FencingEpoch
	return receipt, nil
}

// Inspect reports the latest receipt for an execution, or ErrNotFound.
func (r *Runtime) Inspect(_ context.Context, id execution.ExecutionID) (execution.Status, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	receipt, ok := r.current[id]
	if !ok {
		return execution.Status{}, execution.ErrNotFound
	}
	return execution.Status{
		ExecutionID:  id,
		AttemptID:    receipt.AttemptID,
		FencingEpoch: receipt.FencingEpoch,
		State:        receipt.State,
		Receipt:      &receipt,
	}, nil
}
