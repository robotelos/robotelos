// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// badURL fails to parse in postgres.Open at once, so a test reaches the failure path of a command without a
// database and without waiting for a connection.
const badURL = "postgres://127.0.0.1:1/x?sslmode=bogus"

// wantUsage checks a usage error: exit status 2, nothing on stdout (so no command ran and nothing was logged),
// and one report on stderr: a first line "robotelos-migrate: <message>" (Cobra may add suggestions after it) and,
// last, the hint to run --help.
func wantUsage(t *testing.T, r result, args []string, message string) {
	t.Helper()
	if r.code != 2 {
		t.Fatalf("%q: exit status %d, want 2 (stdout %q, stderr %q)", args, r.code, r.stdout, r.stderr)
	}
	if r.stdout != "" {
		t.Fatalf("%q: a usage error wrote to stdout: %q", args, r.stdout)
	}
	lines := strings.Split(strings.TrimSuffix(r.stderr, "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(lines[0], "robotelos-migrate: ") || !strings.Contains(lines[0], message) ||
		strings.Count(r.stderr, "robotelos-migrate: ") != 1 || strings.Count(r.stderr, "for usage.") != 1 ||
		!strings.HasPrefix(last, "Run 'robotelos-migrate") || !strings.HasSuffix(last, "--help' for usage.") {
		t.Fatalf("%q: stderr = %q, want one line with %q and the help hint", args, r.stderr, message)
	}
}

// wantFailure checks a failure: exit status 1, exactly one JSON line on stdout that names the failure, and nothing
// on stderr, so the failure is reported once.
func wantFailure(t *testing.T, r result, args []string, message string) {
	t.Helper()
	if r.code != 1 {
		t.Fatalf("%q: exit status %d, want 1 (stdout %q, stderr %q)", args, r.code, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("%q: a failure also wrote to stderr: %q", args, r.stderr)
	}
	lines := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("%q: stdout = %q, want exactly one JSON line", args, r.stdout)
	}
	var line struct {
		Level string `json:"level"`
		Msg   string `json:"msg"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &line); err != nil {
		t.Fatalf("%q: stdout is not a JSON line: %q (%v)", args, r.stdout, err)
	}
	if line.Level != "ERROR" || line.Msg != "database migration failed" || !strings.Contains(line.Error, message) {
		t.Fatalf("%q: JSON line = %+v, want the failure %q", args, line, message)
	}
}

func TestHelpExitsZeroOnStdoutAndDocumentsTheEnvironment(t *testing.T) {
	root := []string{"ROBOTELOS_DATABASE_URL", "ROBOTELOS_MIGRATIONS_DIR", "ROBOTELOS_ROLE_PASSWORD_", "robotelos-migrate up", "Available Commands"}
	chains := []string{"ROBOTELOS_DATABASE_URL", "ROBOTELOS_MIGRATIONS_DIR", "engine, control or data"}
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"-h"}, root},
		{[]string{"--help"}, root},
		{[]string{"help"}, root},
		{[]string{"up", "--help"}, append([]string{"--dry-run"}, chains...)},
		{[]string{"help", "up"}, append([]string{"--dry-run"}, chains...)},
		{[]string{"status", "-h"}, append([]string{"-o, --output"}, chains...)},
		{[]string{"repair", "--help"}, append([]string{"--status", "--yes"}, chains...)},
		{[]string{"new", "--help"}, []string{"--dir", "ROBOTELOS_MIGRATIONS_DIR"}},
		{[]string{"roles", "--help"}, []string{"--role", "--password-dir", "--wait", "ROBOTELOS_DATABASE_URL", "ROBOTELOS_ROLE_PASSWORD_"}},
		{[]string{"help", "roles"}, []string{"--role", "ROBOTELOS_ROLE_PASSWORD_"}},
		{[]string{"fleets", "--help"}, []string{"--fleet", "name=NAME,class=CLASS,hash=HASH[,id=UUID]", "ROBOTELOS_DATABASE_URL"}},
		{[]string{"dev-grants", "--help"}, []string{"ROBOTELOS_ENVIRONMENT", "development", "ROBOTELOS_DATABASE_URL"}},
		{[]string{"--help"}, []string{"robotelos-migrate fleets", "robotelos-migrate dev-grants", "robotelos-migrate rotate-participation-epoch --yes"}},
		{[]string{"rotate-participation-epoch", "--help"}, []string{
			"--yes", "ROBOTELOS_DATABASE_URL", "After a restore", "After a failover",
			"old primary", "robotelos-migrate up", "gateway", "robotelos-control-plane rotate-epoch",
		}},
	} {
		r := runCLI(t, nil, c.args...)
		if r.code != 0 || r.stderr != "" || !strings.Contains(r.stdout, "Usage:") {
			t.Fatalf("%q: code %d, stdout %q, stderr %q", c.args, r.code, r.stdout, r.stderr)
		}
		for _, w := range c.want {
			if !strings.Contains(r.stdout, w) {
				t.Fatalf("%q: help lacks %q:\n%s", c.args, w, r.stdout)
			}
		}
	}
}

func TestNoSubcommandIsUpAndTakesTheFlagsOfUp(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": badURL}
	for _, args := range [][]string{nil, {"up"}, {"--dry-run"}, {"up", "--dry-run"}, {"up", "data"}, {"up", "data", "--dry-run"}} {
		// The URL does not parse: up was reached and failed when it opened the database.
		wantFailure(t, runCLI(t, vars, args...), args, "sslmode")
	}
}

func TestATypoIsAnUnknownCommandAndNeverRunsUp(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": badURL}
	for _, args := range [][]string{{"upp"}, {"frobnicate"}, {"data"}, {"--dry-run", "data"}} {
		wantUsage(t, runCLI(t, vars, args...), args, "unknown command")
	}
}

func TestAnUnknownFlagIsAUsageError(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_ROLE_PASSWORD_A": "p"}
	for _, args := range [][]string{
		{"--bogus"},
		{"up", "--bogus"},
		{"status", "--version"},
		{"status", "--o", "json"},
		{"-dry-run"},
		{"roles", "--role", "a=b", "--password", "hunter2"},
		{"roles", "--role", "a=b", "--wait", "soon"},
	} {
		wantUsage(t, runCLI(t, vars, args...), args, "flag")
	}
}

func TestExtraArgumentsAreUsageErrors(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_ROLE_PASSWORD_A": "p"}
	for _, args := range [][]string{
		{"up", "data", "control"},
		{"up", "20261118090000"},
		{"status", "data", "extra"},
		{"repair", "data", "--status", "applied", "--yes"},
		{"repair", "data", "--status", "applied", "--yes", "20261118090000", "extra"},
		{"new", "data", "a", "b"},
		{"new"},
		{"roles", "--role", "a=b", "extra"},
		{"fleets", "--fleet", "name=a,class=nonprod,hash=h", "extra"},
		{"dev-grants", "extra"},
		{"rotate-participation-epoch", "--yes", "extra"},
	} {
		wantUsage(t, runCLI(t, vars, args...), args, "usage")
	}
}

func TestEachArgumentCheckIsAUsageError(t *testing.T) {
	url := map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_ROLE_PASSWORD_A": "p"}
	withDir := map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_MIGRATIONS_DIR": t.TempDir()}
	noURL := map[string]string{"ROBOTELOS_ROLE_PASSWORD_A": "p"}
	const v = "20261118090000"
	for _, c := range []struct {
		vars    map[string]string
		args    []string
		message string
	}{
		{url, []string{"up", "billing"}, "unknown chain billing"},
		{url, []string{"status", "billing"}, "unknown chain billing"},
		{url, []string{"repair", "billing", "--status", "applied", "--yes", v}, "unknown chain billing"},
		{withDir, []string{"up", "data"}, "not both"},
		{withDir, []string{"status", "data"}, "not both"},
		{withDir, []string{"repair", "data", "--status", "applied", "--yes", v}, "not both"},
		{url, []string{"status", "-o", "yaml"}, "unknown output format"},
		{url, []string{"status", "--output", "yaml"}, "unknown output format"},
		{url, []string{"repair", "data", "--status", "bogus", "--yes", v}, "use applied or reverted"},
		{url, []string{"repair", "data", "--yes", v}, "use applied or reverted"},
		{url, []string{"repair", "data", "--status", "applied", v}, "not confirmed"},
		{url, []string{"roles"}, "--role"},
		{url, []string{"roles", "--role", "no-equals-sign"}, "use LOGIN=GROUP"},
		{url, []string{"roles", "--role", "Upper=g"}, "role names must match"},
		{url, []string{"roles", "--role", "b=g"}, "ROBOTELOS_ROLE_PASSWORD_B"},
		{noURL, nil, "ROBOTELOS_DATABASE_URL is required"},
		{noURL, []string{"--dry-run"}, "ROBOTELOS_DATABASE_URL is required"},
		{noURL, []string{"status"}, "ROBOTELOS_DATABASE_URL is required"},
		{noURL, []string{"repair", "--status", "applied", "--yes", v}, "ROBOTELOS_DATABASE_URL is required"},
		{noURL, []string{"roles", "--role", "a=g"}, "ROBOTELOS_DATABASE_URL is required"},
		{url, []string{"fleets"}, "--fleet"},
		{url, []string{"fleets", "--fleet", "nonprod"}, "use name=NAME,class=CLASS,hash=HASH[,id=UUID]"},
		{url, []string{"fleets", "--fleet", "name=a,class=nonprod"}, "use name=NAME,class=CLASS,hash=HASH[,id=UUID]"},
		{url, []string{"fleets", "--fleet", "name=a,class=nonprod,hash=h,color=red"}, "use name=NAME,class=CLASS,hash=HASH[,id=UUID]"},
		{url, []string{"fleets", "--fleet", "name=a,class=nonprod,hash=h,id=NOPE"}, "lower-case UUID"},
		{url, []string{"dev-grants"}, "ROBOTELOS_ENVIRONMENT=development"},
		{noURL, []string{"fleets", "--fleet", "name=a,class=nonprod,hash=h"}, "ROBOTELOS_DATABASE_URL is required"},
		{map[string]string{"ROBOTELOS_ENVIRONMENT": "development"}, []string{"dev-grants"}, "ROBOTELOS_DATABASE_URL is required"},
		{map[string]string{"ROBOTELOS_ENVIRONMENT": "development", "ROBOTELOS_DATABASE_URL": "::not a url"}, []string{"dev-grants"}, "not a valid PostgreSQL connection string"},
		{nil, []string{"rotate-participation-epoch"}, "re-run with --yes to confirm"},
		{url, []string{"rotate-participation-epoch"}, "re-run with --yes to confirm"},
		{url, []string{"rotate-participation-epoch", "--yes=false"}, "re-run with --yes to confirm"},
		{noURL, []string{"rotate-participation-epoch", "--yes"}, "ROBOTELOS_DATABASE_URL is required"},
		{url, []string{"rotate-participation-epoch", "--yes"}, "not a valid PostgreSQL connection string"},
		{nil, []string{"new", "create_things"}, "name the chain"},
		{nil, []string{"new", "billing", "create_things"}, "unknown chain billing"},
		{withDir, []string{"new", "data", "create_things"}, "not both"},
		{nil, []string{"new", "data", "--dir", "x", "create_things"}, "not both"},
	} {
		wantUsage(t, runCLI(t, c.vars, c.args...), c.args, c.message)
	}
}

func TestAFailureIsReportedOnceAsAJSONLine(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": badURL}
	for _, args := range [][]string{{"status"}, {"status", "data", "-o", "json"}, {"status", "--output", "text"}, {"repair", "data", "--status", "reverted", "--yes", "20261118090000"}} {
		wantFailure(t, runCLI(t, vars, args...), args, "sslmode")
	}
	missing := map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_MIGRATIONS_DIR": filepath.Join(t.TempDir(), "missing")}
	wantFailure(t, runCLI(t, missing), nil, "no SQL migrations found")
}

func TestRolesTakesItsFlagsAndFailsOnceWhenTheDatabaseIsNotReady(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b"), []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_ROLE_PASSWORD_A": "p"}
	args := []string{"roles", "--wait", "0s", "--password-dir", dir, "--role", "a=g", "--role", "b=g"}
	wantFailure(t, runCLI(t, vars, args...), args, "did not become ready")
	// The second --role is read too: without its password file it is refused by name.
	args = []string{"roles", "--wait", "0s", "--role", "a=g", "--role", "b=g"}
	wantUsage(t, runCLI(t, vars, args...), args, "ROBOTELOS_ROLE_PASSWORD_B")
}

func TestNewFailsOnceWhenTheFileCannotBeCreated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	args := []string{"new", "--dir", dir, "create_things"}
	wantFailure(t, runCLI(t, nil, args...), args, "create migration")
}

// An invalid migration name is a usage mistake: exit 2, one line on stderr, and no file in the directory.
func TestNewWithAnInvalidNameIsAUsageErrorAndCreatesNoFile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Bad Name", "create-things", "double__underscore"} {
		args := []string{"new", "--dir", dir, name}
		wantUsage(t, runCLI(t, nil, args...), args, "migration name")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("an invalid name left %d files in the directory", len(entries))
	}
}
