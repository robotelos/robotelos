// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package server is the control plane server: one process that runs the roles named in
// ROBOTELOS_CONTROLPLANE_ROLES. The accounts role serves the Control API, the browser login and the
// conversation tokens; the executions role serves the Runtime command and query API; the reconciler role advances fleets' desired-state revisions and settles rollouts; the fleets role serves the fleet agents; the usage role forwards usage to the meter. Each role keeps
// its own configuration and database role, so a deployment runs the same binary with the roles it
// needs. Decision: docs/adr/0011.
package server

import "github.com/robotelos/robotelos/runtime/internal/platform/roles"

// Roles a control plane process can run.
const (
	RoleAccounts   = "accounts"
	RoleExecutions = "executions"
	// RoleReconciler turns the outbox into per-fleet revisions and settles deployments and
	// promotions from what the fleets observed. It serves no network port.
	RoleReconciler = "reconciler"
	// RoleFleets is the fleet coordinator: the gRPC endpoint fleet agents dial.
	RoleFleets = "fleets"
	// RoleUsage provisions the meter's customers and forwards the reported usage rows to the meter. It serves no network port.
	RoleUsage = "usage"
)

// RolesVar is the environment variable that lists the roles of a process.
const RolesVar = "ROBOTELOS_CONTROLPLANE_ROLES"

// spec: empty means the executions role alone, which is what the control plane command was before
// roles existed. The accounts role has required settings, so it is asked for by name.
var spec = roles.Spec{Var: RolesVar, Known: []string{RoleAccounts, RoleExecutions, RoleFleets, RoleReconciler, RoleUsage}, Default: RoleExecutions}

// ParseRoles reads the comma separated role list. An unknown, repeated or empty entry is an error
// that names the variable.
func ParseRoles(s string) ([]string, error) { return spec.Parse(s) }
