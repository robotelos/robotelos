// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package a2abinding serves A2A 1.0 for task-based agents (ADR 0038, ADR 0039, docs/architecture/a2a-migration-plan.md).
//
// It is the only package that imports github.com/a2aproject/a2a-go; internal/architecture fails
// the build if another package does. The binding translates; it owns no task state. The engine's
// ledger stays the record of a task (ADR 0002).
//
// The gateway mounts it the way it mounts the inspection route: Binding.Middleware returns a
// func(http.Handler) http.Handler that answers /a2a/v1/agents/... and passes every other request
// on. What the binding needs from the gateway is two small things, both given at construction:
// Authenticate (auth.HTTP of the gateway's authenticator) and a Directory, the read side of the
// agents an account has published.
//
// Slice 1 (this one) serves the agent card and refuses every operation. Operations follow in M2.
package a2abinding
