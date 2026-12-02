// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !devtools

package devstack

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
)

// A release build does not carry the sandbox: the goal agent is refused first, naming the variable and the build that has it,
// before anything is checked or started (no state, no secrets, no container).
func TestAReleaseBuildRefusesTheGoalAgentBeforeAnythingStarts(t *testing.T) {
	t.Cleanup(func() { lookupEnv = os.Getenv })
	lookupEnv = func(k string) string { return map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal"}[k] }
	dir := t.TempDir()
	t.Setenv("PATH", "") // a docker CLI is not found, so an attempt to start anything would fail with another message
	err := Up(t.Context(), Options{StateDir: dir, ConfigPath: dir + "/config.json"}, slog.New(slog.NewTextHandler(io.Discard, nil)), io.Discard)
	if err == nil {
		t.Fatal("the goal agent was accepted in a release build")
	}
	for _, want := range []string{"ROBOTELOS_GATEWAY_AGENT", "-tags devtools", "./runtime/cmd/robotelos"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal lacks %q: %v", want, err)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("the refusal came after something was written: %v", entries)
	}
}

// The mock agent is not refused: the stack goes on to its own checks (here the missing docker).
func TestAReleaseBuildDoesNotRefuseTheMockAgent(t *testing.T) {
	t.Cleanup(func() { lookupEnv = os.Getenv })
	lookupEnv = func(string) string { return "" }
	t.Setenv("PATH", "")
	err := Up(t.Context(), Options{StateDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)), io.Discard)
	if err != nil && strings.Contains(err.Error(), "-tags devtools") {
		t.Errorf("the mock agent was refused as a goal agent: %v", err)
	}
}
