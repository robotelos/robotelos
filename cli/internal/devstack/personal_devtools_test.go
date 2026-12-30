// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devtools

package devstack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With the goal agent, the id of the goal agent is accepted and reaches the data plane's config file (AC-01).
func TestUpWithTheGoalAgentPassesThePersonalSettingToTheDataPlane(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	o.SandboxAddr = "off"
	t.Cleanup(func() { lookupEnv = os.Getenv })
	lookupEnv = lookupFrom(map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal", "ROBOTELOS_GATEWAY_PERSONAL_AGENTS": "concierge"})
	startUp(t, o)
	waitStack(t, record)
	conf, err := os.ReadFile(filepath.Join(o.StateDir, "config", "data-plane.env"))
	if err != nil {
		t.Fatal(err)
	}
	if got := robotelosVars(string(conf))["ROBOTELOS_GATEWAY_PERSONAL_AGENTS"]; got != "concierge" {
		t.Errorf("the data plane gets ROBOTELOS_GATEWAY_PERSONAL_AGENTS=%q, want concierge:\n%s", got, conf)
	}
}

// With the goal agent, any other id is refused, and the message names it (AC-03).
func TestUpRefusesAnUnknownPersonalIDWithTheGoalAgentBeforeAnythingStarts(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"an unknown id", "concierge,sales-bot", "sales-bot"},
		{"mock beside the goal agent", "mock", "mock"},
		{"an empty id", "concierge,", "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { lookupEnv = os.Getenv })
			lookupEnv = lookupFrom(map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal", "ROBOTELOS_GATEWAY_PERSONAL_AGENTS": tc.value})
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := testOptions(t, dir)
			err := upOnce(t, o)
			if err == nil {
				t.Fatal("the setting must be refused")
			}
			if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "goal agent") {
				t.Errorf("the refusal must name %q and say only the goal agent can be personal: %v", tc.want, err)
			}
			assertNothingStarted(t, o, record)
		})
	}
}
