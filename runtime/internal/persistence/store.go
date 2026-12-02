// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

var (
	ErrNotFound     = errors.New("execution not found")
	ErrCommandReuse = errors.New("command ID reused with a different request")
	ErrNoDispatch   = errors.New("no dispatch is ready")
	ErrLeaseLost    = errors.New("dispatch lease is no longer held")
)

type NewExecution struct {
	TenantID        string
	ExecutionID     execution.ExecutionID
	CommandID       string
	RequestHash     []byte
	AgentVersionRef string
	Assignment      execution.Assignment
}

type Execution struct {
	TenantID         string
	ExecutionID      execution.ExecutionID
	CommandID        string
	AgentVersionRef  string
	State            execution.State
	OutcomeCertainty string
	Result           map[string]any
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type DispatchClaim struct {
	TenantID    string
	ExecutionID execution.ExecutionID
	DispatchID  execution.DispatchID
	Assignment  execution.Assignment
	Token       string
}

// Store commits accepted commands and dispatch intent together, leases pending
// work, and atomically projects validated receipts.
type Store interface {
	Admit(context.Context, NewExecution) (Execution, error)
	Claim(context.Context, time.Duration) (DispatchClaim, error)
	Complete(context.Context, DispatchClaim, execution.Receipt) error
	MarkUnknown(context.Context, DispatchClaim, string) error
	Release(context.Context, DispatchClaim, string) error
	Get(context.Context, string, execution.ExecutionID) (Execution, error)
}
