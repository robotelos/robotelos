// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controlplaneapp

import (
	"bytes"
	"strings"
	"testing"
)

// unreachable names a database nothing listens on: a command that connects to it exits with 1, never 2.
const unreachable = "postgres://robotelos_control:secret-password@127.0.0.1:1/robotelos?connect_timeout=1"

func rotate(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = RotateEpoch(t.Context(), args, func(k string) string { return env[k] }, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRotateEpochWithoutConfirmationExplainsAndConnectsToNothing(t *testing.T) {
	// The database is set and unreachable: a connection attempt would exit with 1, so 2 shows none was made.
	code, out, errOut := rotate(t, map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": unreachable})
	if code != 2 || out != "" {
		t.Fatalf("code = %d, stdout = %q, want 2 and nothing on stdout", code, out)
	}
	for _, want := range []string{"--yes", "restoring the control database", "every fleet"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr = %q, want it to contain %q", errOut, want)
		}
	}
}

func TestRotateEpochNeedsTheControlDatabaseVariable(t *testing.T) {
	// ROBOTELOS_DATABASE_URL is the executions role in this binary; it must not stand in.
	code, _, errOut := rotate(t, map[string]string{"ROBOTELOS_DATABASE_URL": unreachable}, "--yes")
	if code != 2 || !strings.Contains(errOut, "ROBOTELOS_CONTROL_DATABASE_URL") {
		t.Fatalf("code = %d, stderr = %q, want 2 naming ROBOTELOS_CONTROL_DATABASE_URL", code, errOut)
	}
}

func TestRotateEpochRejectsUnknownFlagsAndArguments(t *testing.T) {
	env := map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": unreachable}
	for _, args := range [][]string{{"--yes", "--bogus"}, {"--yes", "extra"}, {"-x"}} {
		code, _, errOut := rotate(t, env, args...)
		if code != 2 || !strings.Contains(errOut, "rotate-epoch") {
			t.Errorf("args %v: code = %d, stderr = %q, want 2 and the usage", args, code, errOut)
		}
	}
}

func TestRotateEpochExitsWithOneWhenTheDatabaseIsUnreachableAndNeverPrintsTheURL(t *testing.T) {
	code, out, errOut := rotate(t, map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": unreachable}, "--yes")
	if code != 1 || out != "" {
		t.Fatalf("code = %d, stdout = %q, want 1 and nothing on stdout", code, out)
	}
	if !strings.Contains(errOut, "control database") || strings.Contains(errOut, "secret-password") {
		t.Fatalf("stderr = %q, want the failure named and no password", errOut)
	}
}
