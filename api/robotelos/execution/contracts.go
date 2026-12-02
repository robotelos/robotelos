// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package execution defines Robotelos-owned execution contracts. Provider-specific
// SDK and wire types belong in adapters, not in this package.
package execution

import (
	"context"
	"errors"
	"fmt"
)

const ProtocolVersion = "v1"

var (
	ErrNotFound       = errors.New("execution not found")
	ErrConflict       = errors.New("execution identity conflict")
	ErrStaleAttempt   = errors.New("stale execution attempt")
	ErrNoCapacity     = errors.New("execution host has no capacity")
	ErrInvalidRequest = errors.New("invalid execution request")
)

type (
	ExecutionID string
	AttemptID   string
	DispatchID  string
	ActorID     string
)

type State string

const (
	StateAccepted  State = "ACCEPTED"
	StateRunning   State = "RUNNING"
	StateWaiting   State = "WAITING"
	StateSucceeded State = "SUCCEEDED"
	StateFailed    State = "FAILED"
	StateUnknown   State = "UNKNOWN"
)

type Assignment struct {
	ProtocolVersion string         `json:"protocolVersion"`
	ExecutionID     ExecutionID    `json:"executionId"`
	AttemptID       AttemptID      `json:"attemptId"`
	FencingEpoch    uint64         `json:"fencingEpoch"`
	DispatchID      DispatchID     `json:"dispatchId"`
	PlanRef         string         `json:"planRef"`
	OperationID     string         `json:"operationId"`
	Input           map[string]any `json:"input"`
	InputSchema     string         `json:"inputSchema,omitempty"`
}

func (a Assignment) Validate() error {
	if a.ProtocolVersion != ProtocolVersion {
		return fmt.Errorf("%w: unsupported protocol version %q", ErrInvalidRequest, a.ProtocolVersion)
	}
	if a.ExecutionID == "" || a.AttemptID == "" || a.DispatchID == "" || a.OperationID == "" || a.PlanRef == "" {
		return fmt.Errorf("%w: execution, attempt, dispatch, operation, and plan identifiers are required", ErrInvalidRequest)
	}
	if a.FencingEpoch == 0 {
		return fmt.Errorf("%w: fencing epoch must be positive", ErrInvalidRequest)
	}
	return nil
}

type Receipt struct {
	ProtocolVersion string         `json:"protocolVersion"`
	ExecutionID     ExecutionID    `json:"executionId"`
	AttemptID       AttemptID      `json:"attemptId"`
	FencingEpoch    uint64         `json:"fencingEpoch"`
	DispatchID      DispatchID     `json:"dispatchId"`
	OperationID     string         `json:"operationId"`
	State           State          `json:"state"`
	Result          map[string]any `json:"result,omitempty"`
	ErrorCode       string         `json:"errorCode,omitempty"`
}

type Status struct {
	ExecutionID  ExecutionID `json:"executionId"`
	AttemptID    AttemptID   `json:"attemptId"`
	FencingEpoch uint64      `json:"fencingEpoch"`
	ActorID      ActorID     `json:"actorId,omitempty"`
	State        State       `json:"state"`
	Receipt      *Receipt    `json:"receipt,omitempty"`
}

// Harness runs an accepted, Robotelos-produced assignment inside an execution actor.
type Harness interface {
	Start(context.Context, Assignment) (Receipt, error)
	Inspect(context.Context, ExecutionID) (Status, error)
}
