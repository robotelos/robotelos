// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package hosts contains Runtime-owned contracts for compute and isolation.
// Provider-specific SDK and Kubernetes types remain in host adapters.
package hosts

import (
	"context"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

// Endpoint says how Runtime reaches a Harness hosted by an execution host.
// Metadata carries per-call routing information for shared ingress; direct
// endpoints may leave it empty. When Tunnel is set, Address is a proxy that
// must first open an HTTP CONNECT tunnel to Tunnel.Authority.
type Endpoint struct {
	Address  string
	Metadata map[string]string
	Tunnel   *Tunnel
}

// Tunnel describes an HTTP CONNECT tunnel through a shared proxy to one
// listener of a hosted workload. Authority is the host:port named on the
// CONNECT request, and Headers are sent on that CONNECT request only.
type Tunnel struct {
	Authority string
	Headers   map[string]string
}

// ExecutionHost manages compute and isolation for a logical Robotelos execution.
// It does not own execution identity, the journal, or business effects.
type ExecutionHost interface {
	Ensure(context.Context, execution.ExecutionID) (execution.ActorID, error)
	Resume(context.Context, execution.ActorID) error
	Suspend(context.Context, execution.ActorID) error
	Inspect(context.Context, execution.ActorID) (execution.Status, error)
	Endpoint(context.Context, execution.ActorID) (Endpoint, error)
}
