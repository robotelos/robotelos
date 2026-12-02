// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/devstack"
)

func TestDoctorTextMarksEachCheck(t *testing.T) {
	var out bytes.Buffer
	writeDoctorText(&out, []devstack.CheckResult{
		{Name: "docker", OK: true, Detail: "server 27.0.1"},
		{Name: "gateway http port", OK: false, Detail: "127.0.0.1:8787 is in use"},
	})
	got := out.String()
	for _, want := range []string{"ok    docker", "FAIL  gateway http port", "127.0.0.1:8787 is in use"} {
		if !strings.Contains(got, want) {
			t.Fatalf("report lacks %q:\n%s", want, got)
		}
	}
}

func TestDevDoctorRejectsExtraArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"dev", "doctor", "surprise"}, &out, &errOut, func(string) string { return "" })
	if err == nil {
		t.Fatal("doctor takes no positional arguments")
	}
}

// With the goal agent, up also runs the engine and the sandbox of the table and the taxi; the help says so, and names the flag that moves
// or switches off the sandbox.
func TestDevHelpTellsWhatTheGoalAgentStackRunsAndHowToMoveTheSandbox(t *testing.T) {
	var out strings.Builder
	if err := run(t.Context(), []string{"help", "dev"}, &out, &out, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--sandbox ADDR", "engine", "ROBOTELOS_GATEWAY_AGENT=goal", "/v1/effects", "--inspect-url", "-tags devtools"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the help of dev lacks %q:\n%s", want, out.String())
		}
	}
}
