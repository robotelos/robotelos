// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The test binary runs main when the variable is set, so the tests below see the real exit status of the command.
func TestMain(m *testing.M) {
	if os.Getenv("ROBOTELOS_TEST_RUN_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func runMain(t *testing.T, args ...string) (int, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], args...) //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), "ROBOTELOS_TEST_RUN_MAIN=1")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), out.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, out.String()
}

func TestAMistypedSubcommandExitsWithTwoAndDoesNotStartTheServer(t *testing.T) {
	code, out := runMain(t, "rotatee")
	if code != 2 || !strings.Contains(out, `unknown argument "rotatee"`) || !strings.Contains(out, "rotate-epoch") {
		t.Fatalf("code = %d, output = %q, want 2 and a message naming the argument and the subcommand", code, out)
	}
}

func TestRotateEpochWithoutConfirmationExitsWithTwo(t *testing.T) {
	code, out := runMain(t, "rotate-epoch")
	if code != 2 || !strings.Contains(out, "--yes") {
		t.Fatalf("code = %d, output = %q, want 2 and the --yes explanation", code, out)
	}
}

func TestVersionStillPrintsAndExitsWithZero(t *testing.T) {
	code, out := runMain(t, "--version")
	if code != 0 || !strings.Contains(out, "robotelos-control-plane") {
		t.Fatalf("code = %d, output = %q", code, out)
	}
}
