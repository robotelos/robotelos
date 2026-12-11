// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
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

// runMainSplit runs main in a child with a minimal environment and returns the exit status, stdout and stderr apart.
// GOCOVERDIR keeps a coverage build from writing its warning to stderr.
func runMainSplit(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...) //nolint:gosec // the test binary itself
	cmd.Env = []string{"ROBOTELOS_TEST_RUN_MAIN=1", "GOCOVERDIR=" + t.TempDir()}
	for _, name := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "HOME"} {
		if v, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+v)
		}
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("the command did not stop within the timeout; stdout = %q, stderr = %q", out.String(), errOut.String())
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), out.String(), errOut.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, out.String(), errOut.String()
}

func TestHelpPrintsUsageToStdoutAndExitsWithZeroWithoutStartingTheServer(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		t.Run(arg, func(t *testing.T) {
			code, stdout, stderr := runMainSplit(t, arg)
			// Without ROBOTELOS_CONTROLPLANE_ROLES the server would report a configuration problem on stderr.
			if code != 0 || stderr != "" {
				t.Fatalf("code = %d, stderr = %q, want 0 and nothing on stderr", code, stderr)
			}
			for _, want := range []string{"takes no arguments", "environment variables", "ROBOTELOS_CONTROLPLANE_ROLES", "rotate-epoch", "robotelos-control-plane rotate-epoch --help"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout = %q, want it to contain %q", stdout, want)
				}
			}
		})
	}
}

func TestHelpWithAnotherArgumentIsRefused(t *testing.T) {
	code, stdout, stderr := runMainSplit(t, "--help", "extra")
	if code != 2 || stdout != "" || !strings.Contains(stderr, `unknown argument "--help"`) {
		t.Fatalf("code = %d, stdout = %q, stderr = %q, want 2 and the refusal on stderr", code, stdout, stderr)
	}
}

func TestAnUnknownFlagIsRefusedOnStderrWithTwo(t *testing.T) {
	code, stdout, stderr := runMainSplit(t, "--bogus")
	if code != 2 || stdout != "" || !strings.Contains(stderr, `unknown argument "--bogus"`) {
		t.Fatalf("code = %d, stdout = %q, stderr = %q, want 2 and the refusal on stderr", code, stdout, stderr)
	}
}

func TestRotateEpochHelpStillExitsWithZero(t *testing.T) {
	code, stdout, stderr := runMainSplit(t, "rotate-epoch", "--help")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "--yes") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q, want 0 and the rotate-epoch usage on stdout", code, stdout, stderr)
	}
}
