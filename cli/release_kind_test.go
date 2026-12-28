// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A release of an agent is applied and read as a release; the former kind and nouns are refused.
func TestTheCLINamesAnAgentReleaseARelease(t *testing.T) {
	file := func(kind string) string {
		p := filepath.Join(t.TempDir(), "r.yaml")
		if err := os.WriteFile(p, []byte("apiVersion: robotelos.io/v1\nkind: "+kind+"\nmetadata:\n  agent: support\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	build := func(line string) error {
		command, rest, ok := findPlatformCommand(strings.Fields(line))
		if !ok {
			t.Fatalf("no command matches %q", line)
		}
		_, err := buildPlatformForTest(command, rest)
		return err
	}
	if err := build("apply -f " + file("AgentRelease")); err != nil {
		t.Errorf("apply AgentRelease: %v", err)
	}
	if err := build("apply -f " + file("AgentVersion")); err == nil || !strings.Contains(err.Error(), `unknown kind "AgentVersion"`) {
		t.Errorf("apply AgentVersion: err = %v, want an unknown kind", err)
	}
	for _, line := range []string{"get releases support", "get release support/1"} {
		if err := build(line); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
	for _, line := range []string{"get versions support", "get version support/1"} {
		if err := build(line); err == nil || !strings.Contains(err.Error(), "unknown kind") {
			t.Errorf("%s: err = %v, want an unknown kind", line, err)
		}
	}
	if slices.Contains(applyKinds(), "AgentVersion") {
		t.Errorf("apply still knows %v", applyKinds())
	}
}
