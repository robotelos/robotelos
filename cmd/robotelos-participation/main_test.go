// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The test binary runs main when the variable is set, so the tests below see the real exit status and output.
func TestMain(m *testing.M) {
	if os.Getenv("ROBOTELOS_TEST_RUN_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// runMain runs main in a child process with a minimal environment (no configuration) and a timeout, so a server that
// started by mistake fails the test instead of hanging it.
func runMain(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...) //nolint:gosec // the test binary itself
	// A coverage build of the child warns on stderr unless it has a directory for its data (CI runs the tests with coverage).
	cmd.Env = []string{"ROBOTELOS_TEST_RUN_MAIN=1", "GOCOVERDIR=" + t.TempDir()}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("main did not return within the timeout; stderr: %q", errOut.String())
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), out.String(), errOut.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, out.String(), errOut.String()
}

func TestAnUnexpectedArgumentIsRefusedBeforeTheServerStarts(t *testing.T) {
	code, stdout, stderr := runMain(t, "--verbose")
	want := `robotelos-participation: unexpected argument "--verbose"; robotelos-participation takes no arguments, it is configured by environment variables. Run 'robotelos-participation --help' for where they are documented.` + "\n"
	if code != 2 || stderr != want || stdout != "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q; want 2 and only the refusal %q", code, stdout, stderr, want)
	}
}

func TestVersionStillPrintsAndExitsWithZero(t *testing.T) {
	code, stdout, stderr := runMain(t, "--version")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "robotelos-participation ") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestHelpPointsToTheEnvironmentAndExitsWithZero(t *testing.T) {
	code, stdout, stderr := runMain(t, "--help")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "robotelos-participation takes no arguments") ||
		!strings.Contains(stdout, "ROBOTELOS_PARTICIPATION_") || !strings.Contains(stdout, "Nothing deploys this process yet") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

// The log of the process goes to standard output (telemetry setup), so the problems are there.
func TestMissingSettingsExitWith2AndNameEachOne(t *testing.T) {
	code, stdout, stderr := runMain(t)
	if code != 2 || stderr != "" || !strings.Contains(stdout, "ROBOTELOS_PARTICIPATION_DATABASE_URL") ||
		!strings.Contains(stdout, "ROBOTELOS_PARTICIPATION_SEARCH_PARALLEL") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}
