// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"slices"
	"testing"
)

// The three capabilities whose outputs follow the merged agent release message are version 2; every other stays 1.
func TestTheAgentReleaseCapabilitiesAreVersionTwo(t *testing.T) {
	defs, err := Defs()
	if err != nil {
		t.Fatal(err)
	}
	outputs := map[string][]string{
		"platform.agents.get":           {"id", "name", "description", "currentReleaseId", "version", "category", "scope", "ownerUserId", "createTime", "updateTime"},
		"platform.agents.versions.list": {"releases", "nextPageToken", "totalSize"},
		"platform.agents.publish":       {"id", "agentId", "number", "status", "publishTime"},
	}
	seen := 0
	for _, d := range defs {
		want, changed := outputs[d.ID]
		if !changed {
			if d.Version != "1" {
				t.Errorf("%s: version %q, want 1", d.ID, d.Version)
			}
			continue
		}
		seen++
		if d.Version != "2" {
			t.Errorf("%s: version %q, want 2", d.ID, d.Version)
		}
		if !slices.Equal(d.Outputs, want) {
			t.Errorf("%s: outputs %v, want %v", d.ID, d.Outputs, want)
		}
	}
	if seen != len(outputs) {
		t.Errorf("found %d of %d capabilities", seen, len(outputs))
	}
}
