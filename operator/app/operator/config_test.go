// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package operatorapp

import (
	"io"
	"strings"
	"testing"
)

func TestConfigIsValidatedAtStartupAndEveryProblemIsReported(t *testing.T) {
	if c, err := parseConfig([]string{"--namespace", "robotelos"}, io.Discard); err != nil || c.namespace != "robotelos" || !c.leaderElection {
		t.Fatalf("valid config = %+v, %v", c, err)
	}
	_, err := parseConfig([]string{"--health-probe-bind-address", "nonsense", "--metrics-bind-address", "also bad"}, io.Discard)
	if err == nil {
		t.Fatal("an invalid config was accepted")
	}
	for _, want := range []string{"--namespace is required", "--health-probe-bind-address", "--metrics-bind-address"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not mention %q: %v", want, err)
		}
	}
	if _, err := parseConfig([]string{"--namespace", "m", "--leader-election-id", ""}, io.Discard); err == nil {
		t.Fatal("leader election without an id was accepted")
	}
	if _, err := parseConfig([]string{"--namespace", "m", "--metrics-bind-address", "0"}, io.Discard); err != nil {
		t.Fatalf("disabling metrics: %v", err)
	}
	if _, err := parseConfig([]string{"--bogus"}, io.Discard); err == nil {
		t.Fatal("an unknown flag was accepted")
	}
}
