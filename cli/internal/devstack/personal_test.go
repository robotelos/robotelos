// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"os"
	"strings"
	"testing"
)

func lookupFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// The setting of the operator reaches the data plane's environment as it is, and an unset setting leaves the variable out, so the
// gateway keeps its own default (robotelos/robotelos#1150, the value of AC-01 and the default of AC-04).
func TestThePersonalAgentSettingReachesTheDataPlaneOnlyWhenSet(t *testing.T) {
	t.Cleanup(func() { lookupEnv = os.Getenv })
	const key = "ROBOTELOS_GATEWAY_PERSONAL_AGENTS"
	lookupEnv = lookupFrom(map[string]string{key: "concierge"})
	env, err := dataPlaneEnv(Options{}, "postgres://owner@127.0.0.1:1/x", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if env[key] != "concierge" {
		t.Errorf("%s = %q, want concierge", key, env[key])
	}
	lookupEnv = lookupFrom(nil)
	env, err = dataPlaneEnv(Options{}, "postgres://owner@127.0.0.1:1/x", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := env[key]; ok {
		t.Errorf("%s = %q although the operator did not set it", key, v)
	}
}

// Only the goal agent can be personal, and only under its own id. Every other setting is refused before anything starts, and the
// message names the id (robotelos/robotelos#1150, AC-05). The cases of the goal agent are in the devtools build.
func TestUpRefusesAPersonalAgentThatIsNotTheGoalAgentBeforeAnythingStarts(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"concierge with the mock agent", map[string]string{"ROBOTELOS_GATEWAY_AGENT": "mock", "ROBOTELOS_GATEWAY_PERSONAL_AGENTS": "concierge"}, []string{"concierge", "goal"}},
		{"concierge with no agent set", map[string]string{"ROBOTELOS_GATEWAY_PERSONAL_AGENTS": "concierge"}, []string{"concierge", "goal"}},
		{"mock is never personal", map[string]string{"ROBOTELOS_GATEWAY_AGENT": "mock", "ROBOTELOS_GATEWAY_PERSONAL_AGENTS": "mock"}, []string{"mock", "goal"}},
		{"an empty id", map[string]string{"ROBOTELOS_GATEWAY_AGENT": "mock", "ROBOTELOS_GATEWAY_PERSONAL_AGENTS": "concierge,,"}, []string{"empty", "ROBOTELOS_GATEWAY_PERSONAL_AGENTS"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { lookupEnv = os.Getenv })
			lookupEnv = lookupFrom(tc.env)
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := testOptions(t, dir)
			err := upOnce(t, o)
			if err == nil {
				t.Fatal("the setting must be refused")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal lacks %q: %v", want, err)
				}
			}
			assertNothingStarted(t, o, record)
		})
	}
}
