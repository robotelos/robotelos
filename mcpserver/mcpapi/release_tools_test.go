// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"slices"
	"testing"
)

func TestTheAgentReleaseToolsAreNamedAfterReleases(t *testing.T) {
	var names []string
	for _, name := range AuthoringToolForMethod {
		names = append(names, name)
	}
	for _, want := range []string{"create_agent_release", "list_agent_releases", "get_agent_release"} {
		if !slices.Contains(names, want) {
			t.Errorf("no tool %q", want)
		}
	}
	for _, gone := range []string{"create_agent_version", "list_agent_versions"} {
		if slices.Contains(names, gone) {
			t.Errorf("the tool %q is still there", gone)
		}
	}
}
