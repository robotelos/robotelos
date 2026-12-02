// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package agent contains the public authoring contract for Robotelos agents.
//
// The SDK deliberately exposes only run-scoped context and typed values. It
// does not expose Runtime persistence, durable-engine, or execution-host APIs.
package agent

import "context"

// Agent is an immutable, versioned unit of agent behavior.
type Agent[I, O any] interface {
	Run(context.Context, Request[I]) (Response[O], error)
}

// Request carries the validated input for one agent invocation.
type Request[I any] struct {
	ExecutionID string
	Input       I
	Context     Context
}

// Response is an agent's proposed output. Runtime remains responsible for
// validating and committing customer-visible results.
type Response[O any] struct {
	Output O
}

// Context contains only run-scoped capabilities explicitly provided by Robotelos.
type Context struct {
	Capabilities CapabilityInvoker
	Checkpoints  CheckpointStore
}

// CapabilityInvoker requests an authorized capability through the Robotelos
// mediation boundary. The implementation records effect identity and outcome.
type CapabilityInvoker interface {
	Invoke(context.Context, string, map[string]any) (map[string]any, error)
}

// CheckpointStore stores agent-owned, serializable state without granting the
// agent access to Harness execution-journal records.
type CheckpointStore interface {
	Load(context.Context, string) ([]byte, error)
	Save(context.Context, string, []byte) error
}
