// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"strings"
	"testing"
	"time"
)

func TestWaitChecksAreFixedParameterisedQueries(t *testing.T) {
	checks, err := parseWaitChecks([]string{"robotelos_engine"}, []string{"robotelos_engine_runs"}, []string{"public.serving_releases.allowed_subject"})
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 3 {
		t.Fatalf("checks = %+v", checks)
	}
	want := []struct {
		query string
		args  []any
	}{
		{`SELECT pg_has_role(current_user, $1, 'member')`, []any{"robotelos_engine"}},
		{`SELECT to_regclass($1::text) IS NOT NULL`, []any{"robotelos_engine_runs"}},
		{`SELECT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = to_regclass($1::text) AND attname = $2 AND NOT attisdropped)`, []any{"public.serving_releases", "allowed_subject"}},
	}
	for i, w := range want {
		c := checks[i]
		if c.query != w.query || len(c.args) != len(w.args) {
			t.Fatalf("check %d = %+v, want %+v", i, c, w)
		}
		for j := range w.args {
			if c.args[j] != w.args[j] {
				t.Fatalf("check %d argument %d = %v, want %v", i, j, c.args[j], w.args[j])
			}
		}
		for _, a := range w.args {
			if strings.Contains(c.query, a.(string)) {
				t.Fatalf("check %d puts %q into its SQL text", i, a)
			}
		}
	}
}

func TestWaitRefusesBadNamesAndNoConditionAsUsageErrors(t *testing.T) {
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": "postgres://127.0.0.1:1/x"}
	for _, c := range []struct {
		args    []string
		message string
	}{
		{[]string{"wait"}, "--member-of, --relation or --column"},
		{[]string{"wait", "--member-of", "Robotelos"}, "--member-of"},
		{[]string{"wait", "--member-of", "x'; DROP ROLE y; --"}, "--member-of"},
		{[]string{"wait", "--relation", "a.b.c"}, "--relation"},
		{[]string{"wait", "--relation", "t;"}, "--relation"},
		{[]string{"wait", "--column", "nodot"}, "--column"},
		{[]string{"wait", "--column", "a.b.c.d"}, "--column"},
		{[]string{"wait", "--column", "t.Col"}, "--column"},
		{[]string{"wait", "--relation", "t", "extra"}, "usage"},
		{[]string{"wait", "--relation", "t", "--wait", "0s"}, "--wait"},
	} {
		wantUsage(t, runCLI(t, vars, c.args...), c.args, c.message)
	}
	args := []string{"wait", "--relation", "t"}
	wantUsage(t, runCLI(t, nil, args...), args, "ROBOTELOS_DATABASE_URL is required")
}

// Neither a malformed URL nor a failed connection prints the URL or its password.
func TestWaitNeverPrintsTheURLOrItsPassword(t *testing.T) {
	const secret = "s3cr3t-Pa55"
	for _, url := range []string{
		"postgres://robotelos:" + secret + "@db.example:notaport/x",
		"postgres://robotelos:" + secret + "@%zz/x",
		"host=db.example port=abc user=robotelos password=" + secret,
		"postgres://robotelos:" + secret + "@db.example:5432/x?sslmode=bogus",
	} {
		args := []string{"wait", "--wait", "1s", "--relation", "t"}
		r := runCLI(t, map[string]string{"ROBOTELOS_DATABASE_URL": url}, args...)
		if r.code == 0 {
			t.Fatalf("%q: exit 0", url)
		}
		all := r.stdout + r.stderr
		if strings.Contains(all, secret) || strings.Contains(all, url) || strings.Contains(all, "db.example") {
			t.Fatalf("%q: the output names the URL or its password: %q", url, all)
		}
	}
	// A URL that parses but reaches no database: the wait gives up at its deadline, exit 1, without the secret.
	url := "postgres://robotelos:" + secret + "@127.0.0.1:1/x?connect_timeout=1"
	args := []string{"wait", "--wait", "1500ms", "--relation", "t"}
	start := time.Now()
	r := runCLI(t, map[string]string{"ROBOTELOS_DATABASE_URL": url}, args...)
	wantFailure(t, r, args, "within 1.5s")
	if strings.Contains(r.stdout+r.stderr, secret) {
		t.Fatalf("the failure names the password: %q", r.stdout)
	}
	if d := time.Since(start); d < 1500*time.Millisecond || d > 20*time.Second {
		t.Fatalf("returned after %v, want shortly after the 1.5s deadline", d)
	}
}

// The roles command never prints the URL's password either, when the database cannot be reached.
func TestRolesFailureNeverPrintsTheURLPassword(t *testing.T) {
	const secret = "s3cr3t-Pa55"
	vars := map[string]string{
		"ROBOTELOS_DATABASE_URL":    "postgres://robotelos:" + secret + "@127.0.0.1:1/x?connect_timeout=1",
		"ROBOTELOS_ROLE_PASSWORD_A": "p",
	}
	args := []string{"roles", "--wait", "0s", "--role", "a=g"}
	r := runCLI(t, vars, args...)
	wantFailure(t, r, args, "did not become ready")
	if strings.Contains(r.stdout+r.stderr, secret) {
		t.Fatalf("the failure names the password: %q", r.stdout)
	}
}
