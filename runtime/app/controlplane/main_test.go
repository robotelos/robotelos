// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controlplaneapp

import "testing"

func TestExecuteRejectsUnknownRole(t *testing.T) {
	t.Setenv("ROBOTELOS_CONTROLPLANE_ROLES", "unknown-role")
	if got := Execute(); got != 2 {
		t.Fatalf("Execute() = %d, want configuration failure (2)", got)
	}
}
