// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"slices"
	"strings"
	"testing"
)

// The parsing rules are tested in platform/roles; this pins what is specific to the data plane:
// the roles it knows, its default and the variable it names.
func TestParseRolesKnowsTheDataPlaneRoles(t *testing.T) {
	for in, want := range map[string][]string{
		"":                {"dispatch"}, // today's behaviour when nothing is said
		"gateway":         {"gateway"},
		"gateway,engine":  {"gateway", "engine"},
		"engine,dispatch": {"engine", "dispatch"},
	} {
		got, err := ParseRoles(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ParseRoles(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	_, err := ParseRoles("worker")
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DATAPLANE_ROLES") || !strings.Contains(err.Error(), "gateway, engine, dispatch") {
		t.Errorf("got %v, want the variable and the valid roles named", err)
	}
}
