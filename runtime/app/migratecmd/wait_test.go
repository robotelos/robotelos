// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"errors"
	"fmt"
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
	if d := time.Since(start); d < 1500*time.Millisecond || d > 30*time.Second {
		t.Fatalf("returned after %v, want shortly after the 1.5s deadline", d)
	}
}

const scriptedURL = "postgres://robotelos:s3cr3t-Pa55@db.example:5432/x"

// errScriptedConnect is a failed connection whose text quotes the URL and its password, as a driver may.
var errScriptedConnect = fmt.Errorf("ping PostgreSQL: failed to connect to %s (password s3cr3t-Pa55): dial tcp: i/o timeout: %w",
	scriptedURL, context.DeadlineExceeded)

// scripted returns an attempt that gives the errors of script in turn, then errScriptedConnect on every later call.
func scripted(script ...error) (func(context.Context) error, *int) {
	calls := 0
	return func(context.Context) error {
		calls++
		if calls <= len(script) {
			return script[calls-1]
		}
		return errScriptedConnect
	}, &calls
}

// wantRedactedReason checks that err, as runWait prints it, names the reason and the connection error but neither
// the URL nor its password.
func wantRedactedReason(t *testing.T, err error, want ...string) {
	t.Helper()
	msg := redact(scriptedURL, err).Error()
	for _, w := range append(want, "i/o timeout") {
		if !strings.Contains(msg, w) {
			t.Fatalf("the error does not name %q: %q", w, msg)
		}
	}
	if strings.Contains(msg, "s3cr3t-Pa55") || strings.Contains(msg, scriptedURL) {
		t.Fatalf("the error names the URL or its password: %q", msg)
	}
}

// When the attempts after the last unmet condition fail to connect until the deadline, the failure still names the
// condition, the latest one, and keeps the connection error.
func TestWaitDeadlineAfterConnectFailuresNamesTheLastCondition(t *testing.T) {
	try, calls := scripted(&conditionError{what: "relation a"}, errScriptedConnect, &conditionError{what: "relation t"})
	err := waitUntil(context.Background(), try, 30*time.Millisecond, time.Millisecond)
	if *calls < 4 {
		t.Fatalf("%d attempts, want the connection failures after the condition to be tried too", *calls)
	}
	var cond *conditionError
	if !errors.As(err, &cond) || cond.what != "relation t" {
		t.Fatalf("err = %v, want the condition relation t", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the connection error kept", err)
	}
	if strings.Contains(err.Error(), "relation a") {
		t.Fatalf("err = %v names an earlier condition, not the last", err)
	}
	wantRedactedReason(t, err, "within 30ms", "relation t: not yet")
}

// A query error, such as pg_has_role on a group that does not exist yet, is a condition-level reason too.
func TestWaitDeadlineAfterConnectFailuresKeepsTheQueryError(t *testing.T) {
	missing := errors.New(`ERROR: role "g" does not exist (SQLSTATE 42704)`)
	try, _ := scripted(&conditionError{what: "member of g", err: missing})
	err := waitUntil(context.Background(), try, 30*time.Millisecond, time.Millisecond)
	if !errors.Is(err, missing) {
		t.Fatalf("err = %v, want the query error kept", err)
	}
	wantRedactedReason(t, err, "within 30ms", `member of g: ERROR: role "g" does not exist`)
}

// A cancelled wait keeps the last condition and the last error, and reports the cancellation.
func TestWaitCancelledKeepsTheLastConditionAndTheCause(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	try, _ := scripted(&conditionError{what: "relation t"})
	cancelling := func(ctx context.Context) error {
		err := try(ctx)
		if !errors.As(err, new(*conditionError)) {
			cancel()
		}
		return err
	}
	err := waitUntil(ctx, cancelling, time.Minute, time.Millisecond)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	wantRedactedReason(t, err, "relation t: not yet")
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
