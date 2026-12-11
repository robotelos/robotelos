// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/db"
)

// result is one command line run in process: the exit status and both streams.
type result struct {
	code           int
	stdout, stderr string
}

func runCLI(t *testing.T, vars map[string]string, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), args, Env{
		Getenv: func(k string) string { return vars[k] },
		Stdout: &out, Stderr: &errOut, FS: db.Migrations,
		Now: func() time.Time { return time.Date(2026, 12, 4, 10, 11, 12, 0, time.UTC) },
	})
	return result{code: code, stdout: out.String(), stderr: errOut.String()}
}

// runErr runs a command line and returns its standard output, and for a non-zero exit status an error that holds
// the status, standard error and standard output (where the JSON failure line is), so a test finds the message
// wherever the command reported it.
func runErr(t *testing.T, vars map[string]string, args ...string) (string, error) {
	t.Helper()
	r := runCLI(t, vars, args...)
	if r.code == 0 {
		return r.stdout, nil
	}
	return r.stdout, fmt.Errorf("exit status %d: %s%s", r.code, r.stderr, r.stdout)
}

func TestWithoutArgumentsTheCommandIsUpAndNeedsTheDatabaseURL(t *testing.T) {
	// The charts and scripts/judged-stack.ps1 run the command without an argument.
	_, err := runErr(t, nil)
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DATABASE_URL is required") {
		t.Fatalf("no argument, no URL: err = %v", err)
	}
	_, err = runErr(t, nil, "up")
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DATABASE_URL is required") {
		t.Fatalf("up, no URL: err = %v", err)
	}
}

func TestAChainNameWithTheVariableFailsBeforeTheDatabaseIsTouched(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_MIGRATIONS_DIR": "/migrations/data", "ROBOTELOS_DATABASE_URL": "postgres://127.0.0.1:1/x"}
	for _, args := range [][]string{{"up", "data"}, {"status", "data"}, {"repair", "data", "--status", "applied", "--yes", "20261118090000"}} {
		_, err := runErr(t, vars, args...)
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MIGRATIONS_DIR") {
			t.Fatalf("%v: err = %v", args, err)
		}
	}
}

func TestUnknownSubcommandAndUnknownChainAreUsageErrors(t *testing.T) {
	if _, err := runErr(t, nil, "frobnicate"); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("unknown command: err = %v", err)
	}
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": "postgres://127.0.0.1:1/x"}
	if _, err := runErr(t, vars, "up", "billing"); err == nil || !strings.Contains(err.Error(), "engine, control or data") {
		t.Fatalf("unknown chain: err = %v", err)
	}
	if _, err := runErr(t, vars, "up", "data", "control"); err == nil {
		t.Fatal("two chains were accepted")
	}
}

func TestHelpPrintsUsageWithoutAnError(t *testing.T) {
	out, err := runErr(t, nil, "help")
	if err != nil || !strings.Contains(out, "robotelos-migrate up") || !strings.Contains(out, "ROBOTELOS_MIGRATIONS_DIR") {
		t.Fatalf("help = %q, %v", out, err)
	}
}

func TestRepairRefusesWithoutYesAndWithoutAStatusBeforeTheDatabaseIsTouched(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": "postgres://127.0.0.1:1/x"}
	if _, err := runErr(t, vars, "repair", "data", "--status", "applied", "20261118090000"); err == nil || !strings.Contains(err.Error(), "not confirmed") {
		t.Fatalf("no --yes: err = %v", err)
	}
	if _, err := runErr(t, vars, "repair", "data", "--status", "bogus", "--yes", "20261118090000"); err == nil {
		t.Fatal("a bogus status was accepted")
	}
	if _, err := runErr(t, vars, "repair", "data", "--status", "applied", "--yes"); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("no version: err = %v", err)
	}
}

func TestStatusRefusesAnUnknownOutputFormat(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": "postgres://127.0.0.1:1/x"}
	if _, err := runErr(t, vars, "status", "-o", "yaml"); err == nil || !strings.Contains(err.Error(), "unknown output format") {
		t.Fatalf("status -o yaml: err = %v", err)
	}
}

func TestNewCreatesAFileInTheChainDirectory(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.MkdirAll(filepath.Join("db", "data", "migrations"), 0o750); err != nil {
		t.Fatal(err)
	}
	out, err := runErr(t, nil, "new", "data", "create_things")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("db", "data", "migrations", "20261204101112_create_things.sql")
	if _, err := os.Stat(want); err != nil || !strings.Contains(out, "created") {
		t.Fatalf("new: %q, stat %v", out, err)
	}
	// An existing file is never overwritten.
	if _, err := runErr(t, nil, "new", "data", "create_things"); err == nil {
		t.Fatal("a second new in the same second overwrote the file")
	}
}

func TestNewNeedsAChainOrADirectoryAndAValidName(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := runErr(t, nil, "new", "create_things"); err == nil || !strings.Contains(err.Error(), "chain") {
		t.Fatalf("new without a chain: err = %v", err)
	}
	dir := t.TempDir()
	if _, err := runErr(t, nil, "new", "--dir", dir, "create_things"); err != nil {
		t.Fatalf("new --dir: %v", err)
	}
	if _, err := runErr(t, nil, "new", "--dir", dir, "Bad Name"); err == nil {
		t.Fatal("a bad name was accepted")
	}
	if _, err := runErr(t, map[string]string{"ROBOTELOS_MIGRATIONS_DIR": dir}, "new", "data", "x"); err == nil {
		t.Fatal("a chain name with the variable was accepted")
	}
}

func TestAnInvalidLockTimeoutFailsBeforeTheDatabaseIsTouched(t *testing.T) {
	// No database URL is set: an error about the bound, not about the URL, proves nothing else ran first.
	for _, args := range [][]string{
		{"up", "--lock-timeout", "0"},
		{"up", "--dry-run", "--lock-timeout", "0s"},
		{"repair", "--status", "applied", "--yes", "--lock-timeout", "-1s", "20261118090000"},
	} {
		_, err := runErr(t, nil, args...)
		if err == nil || !strings.Contains(err.Error(), "lock timeout") || strings.Contains(err.Error(), "ROBOTELOS_DATABASE_URL") {
			t.Fatalf("%v: err = %v", args, err)
		}
	}
}
