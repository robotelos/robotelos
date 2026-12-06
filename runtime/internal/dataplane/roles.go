// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package dataplane is the data plane server: one process that runs the roles named in
// ROBOTELOS_DATAPLANE_ROLES. The gateway role serves the conversation protocol to clients and
// channels; the engine role advances accepted work. A deployment runs the same binary with the
// roles it needs, so that each scales on its own load. Decision: docs/adr/0011.
package dataplane

import "github.com/robotelos/robotelos/runtime/internal/platform/roles"

// Roles a data plane process can run.
const (
	RoleGateway = "gateway"
	RoleEngine  = "engine"
	// RoleDispatch is the worker that starts AgentExecutions on the execution host. It was called
	// "engine" before the engine of ADR 0002 existed; it is the bridge to the harness.
	RoleDispatch = "dispatch"
	// RoleIntake is the fleet's own credential intake: it takes a value for a grant and stores it encrypted.
	RoleIntake = "intake"
)

// RolesVar is the environment variable that lists the roles of a process.
const RolesVar = "ROBOTELOS_DATAPLANE_ROLES"

// spec: empty means the dispatch worker alone, which is what the data plane was before roles existed.
var spec = roles.Spec{Var: RolesVar, Known: []string{RoleGateway, RoleEngine, RoleDispatch, RoleIntake}, Default: RoleDispatch}

// ParseRoles reads the comma separated role list. An unknown, repeated or empty entry is an error
// that names the variable: a deployment that quietly runs no gateway is worse than one that does
// not start.
func ParseRoles(s string) ([]string, error) { return spec.Parse(s) }
