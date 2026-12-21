// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

const (
	stuckCmd    = "stuck-participations"
	writeOffCmd = "write-off-participation"
	// goodWriteOff is a complete command line; a test changes one part of it.
	goodAccount = "account-one"
	testCall    = "call-0000000000-one"
)

func writeOffArgs(extra ...string) []string {
	return append([]string{
		writeOffCmd, "--account", goodAccount, "--call", testCall, "--generation", "1", "--activation", "one",
		"--operator", "Jane Operator", "--reason", "the media server is gone for good",
	}, extra...)
}

func TestTheHelpOfTheWriteOffCommandsSaysWhenToUseThemAndWhatTheyDoNot(t *testing.T) {
	both := []string{operatorURLVariable, "no fallback to ROBOTELOS_DATABASE_URL", "server and the", "ever printed"}
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"--help"}, []string{
			stuckCmd + " [--limit N]", writeOffCmd + " --account A", "gone for good and not only down", "no undo",
			"stays blocked", "search for leftovers", "which none does yet", "robotelos-migrate roles --role jane_op=robotelos_participation_operator",
			"no phone numbers or customer data", operatorURLVariable,
		}},
		{[]string{stuckCmd, "--help"}, append([]string{"--limit", "closing", "once a process runs the sweep; none does yet", "MAY go on trying", "held"}, both...)},
		{[]string{writeOffCmd, "--help"}, append([]string{
			"once a process runs the sweep; none does yet",
			"--account", "--call", "--generation", "--activation", "--operator", "--reason", "--yes",
			"gone for good", "not when it is only down", "no undo", "stays blocked", "search for leftovers", "no\n    process runs it yet",
			"MAY go on trying", "robotelos-migrate roles --role jane_op=robotelos_participation_operator", "no phone numbers or customer data",
			"a claim; the database login is the proof", "unknown",
		}, both...)},
	} {
		r := runCLI(t, nil, c.args...)
		if r.code != 0 || r.stderr != "" {
			t.Fatalf("%q: %+v", c.args, r)
		}
		for _, w := range c.want {
			if !strings.Contains(r.stdout, w) {
				t.Errorf("%q: help lacks %q:\n%s", c.args, w, r.stdout)
			}
		}
	}
}

func TestTheWriteOffCommandsAreUsageErrorsWhenTheyAreUsedWrongly(t *testing.T) {
	url := map[string]string{operatorURLVariable: badURL}
	// The owner's variable is no fallback: an owner is no operator.
	ownerOnly := map[string]string{"ROBOTELOS_DATABASE_URL": badURL}
	for _, c := range []struct {
		vars    map[string]string
		args    []string
		message string
	}{
		{url, []string{stuckCmd, "extra"}, "usage: robotelos-migrate " + stuckCmd},
		{url, []string{writeOffCmd, "extra"}, "usage: robotelos-migrate " + writeOffCmd},
		{url, []string{stuckCmd, "--limit", "0"}, "--limit is 1 to 999"},
		{url, []string{stuckCmd, "--limit", "1000"}, "--limit is 1 to 999"},
		{url, []string{stuckCmd, "--limit", "many"}, "invalid argument"},
		{nil, []string{stuckCmd}, operatorURLVariable + " is required"},
		{ownerOnly, []string{stuckCmd}, operatorURLVariable + " is required"},
		{ownerOnly, writeOffArgs("--yes"), operatorURLVariable + " is required"},
		{map[string]string{operatorURLVariable: "::not a url"}, []string{stuckCmd}, "not a valid PostgreSQL connection string"},
		{map[string]string{operatorURLVariable: "::not a url"}, writeOffArgs(), "not a valid PostgreSQL connection string"},
		{map[string]string{operatorURLVariable: "postgres://jane@one:5432,two:5432/robotelos_data"}, writeOffArgs(), "names more than one server"},
		{url, []string{writeOffCmd, "--call", testCall, "--generation", "1", "--activation", "a", "--operator", "n", "--reason", "r"}, "the account"},
		{url, []string{writeOffCmd, "--account", "a", "--generation", "1", "--activation", "a", "--operator", "n", "--reason", "r"}, "the call"},
		{url, []string{writeOffCmd, "--account", "a", "--call", testCall, "--activation", "a", "--operator", "n", "--reason", "r"}, "generation"},
		{url, []string{writeOffCmd, "--account", "a", "--call", testCall, "--generation", "1", "--operator", "n", "--reason", "r"}, "the activation ID"},
		{url, []string{writeOffCmd, "--account", "a", "--call", testCall, "--generation", "1", "--activation", "a", "--reason", "r"}, "the name of the operator"},
		{url, []string{writeOffCmd, "--account", "a", "--call", testCall, "--generation", "1", "--activation", "a", "--operator", "n"}, "the reason"},
		{url, append(writeOffArgs(), "--reason", "two\nlines"), "the reason has no space at either end and no control character"},
		{url, append(writeOffArgs(), "--operator", " Jane"), "the name of the operator has no space"},
		{url, append(writeOffArgs(), "--operator", strings.Repeat("x", participationstore.MostOperatorName+1)), "the name of the operator has 1 to 200"},
	} {
		wantUsage(t, runCLI(t, c.vars, c.args...), c.args, c.message)
	}
}

// A database that is not reachable fails once, says that this run changed nothing, and never shows the URL or the password.
func TestTheWriteOffCommandsFailWithoutTheURLWhenTheDatabaseIsUnreachable(t *testing.T) {
	const marker = "MARKER-PW-operator-3c1d"
	vars := map[string]string{operatorURLVariable: "postgres://jane_op:" + marker + "@127.0.0.1:1/x"}
	for _, args := range [][]string{{stuckCmd}, writeOffArgs("--yes"), writeOffArgs()} {
		r := runCLI(t, vars, args...)
		wantFailure(t, r, args, "this run changed nothing")
		if strings.Contains(r.stdout, marker) || strings.Contains(r.stdout, "postgres://") || strings.Contains(r.stdout, "unknown whether") {
			t.Errorf("%q: stdout = %q", args, r.stdout)
		}
	}
}

// What a person or the database wrote cannot fake a line, hide text or reorder it.
func TestSafeEscapesWhatCouldFakeOrReorderTheOutput(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                    `"plain"`,
		"jane\nstuck: none":        `"jane\nstuck: none"`,
		"a\r\x1b[2Jb":              `"a\r\x1b[2Jb"`,
		"cod\u202eexe.txt":         `"cod\u202eexe.txt"`,
		"a\u2066b\u2069":           `"a\u2066b\u2069"`,
		"\u200ex\u200f":            `"\u200ex\u200f"`,
		"bad\xffbyte":              `"bad\xffbyte"`,
		"\u0085next line":          `"\u0085next line"`,
		"\u2028line separator":     `"\u2028line separator"`,
		"Zoë":                      `"Zoë"`,
		"quote \" and backslash\\": `"quote \" and backslash\\"`,
	} {
		if got := safe(in); got != want {
			t.Errorf("safe(%q) = %s, want %s", in, got, want)
		}
	}
}

func entryAt(now time.Time, mutate func(*participationstore.Entry)) participationstore.Entry {
	e := participationstore.Entry{
		Key: participationstore.Key{Account: "account-one", Call: "call-1", Generation: 1}, ActivationID: "one",
		State: participationstore.StateClosing, Provider: "asterisk", Resource: "rbt-1", Observed: participationstore.Unknown, Checks: 3,
		Created: now.Add(-90 * time.Minute), Closing: now.Add(-20 * time.Minute), Changed: now.Add(-time.Minute), Now: now,
	}
	if mutate != nil {
		mutate(&e)
	}
	return e
}

func TestTheListSaysWhatIsHeldAndWhenThereAreMore(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	held := entryAt(now, func(e *participationstore.Entry) { e.Held, e.Resource = true, "evil\nstuck: none \u202e" })
	var out bytes.Buffer
	if err := printStuck(&out, "database d on server s:5432", []participationstore.Entry{held, entryAt(now, nil)}, 1); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"stuck activations in database d on server s:5432, as of 2026-12-21T10:00:00Z", "CLOSING FOR", "20m0s", `"evil\nstuck: none \u202e"`,
		"a process holds this call and MAY go on trying to take the assistant out until the call ends", "there are more stuck activations than the 1 shown",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the list lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "1h30m0s") || strings.Contains(got, "AGE") {
		t.Errorf("the list counts from the request, not from the change to closing:\n%s", got)
	}
	if strings.Count(got, "\n") != 5 || strings.Contains(got, "\u202e") {
		t.Errorf("a value changed the shape of the list:\n%q", got)
	}
	out.Reset()
	if err := printStuck(&out, "database d on server s:5432", nil, 5); err != nil || out.String() != "nothing is stuck in database d on server s:5432\n" {
		t.Errorf("an empty list: %q, %v", out.String(), err)
	}
}

func TestADryRunIsRefusedForTheStatesAndTimesThatTheDatabaseRefuses(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		mutate func(*participationstore.Entry)
		want   string
	}{
		"closing":              {nil, ""},
		"settle time passed":   {func(e *participationstore.Entry) { e.SettleAfter = now.Add(-time.Second) }, ""},
		"reserved":             {func(e *participationstore.Entry) { e.State = participationstore.StateReserved }, "the state is \"reserved\""},
		"active":               {func(e *participationstore.Entry) { e.State = "active" }, "only a closing activation"},
		"a create can arrive":  {func(e *participationstore.Entry) { e.SettleAfter = now.Add(time.Minute) }, "can still arrive until 2026-12-21T10:01:00Z on the clock of the database"},
		"a hostile state name": {func(e *participationstore.Entry) { e.State = "x\ny" }, `"x\ny"`},
	} {
		if got := refusal(entryAt(now, c.mutate)); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// The phase decides what an error means, and the chain is read before redact loses it.
func TestAnErrorOfTheStoreSaysWhetherTheRunChangedAnything(t *testing.T) {
	s := &operatorSession{where: "database d on server s:5432"}
	pg := func(code string) error { return fmt.Errorf("query: %w", &pgconn.PgError{Code: code, Message: "m"}) }
	for _, c := range []struct {
		name    string
		err     error
		unknown bool
		want    string
	}{
		{"the commit failed", fmt.Errorf("write: %w: commit: %w", participationstore.ErrUnknown, errors.New("EOF")), true, "run the same command again: it shows the first record, or writes the activation off if that has not happened"},
		{"the commit failed with a class 40 error", fmt.Errorf("%w: %w", participationstore.ErrUnknown, pg("40001")), true, "unknown whether"},
		{"a lock timeout", pg("55P03"), false, "this run changed nothing"},
		{"a lost connection before the commit", pg("08006"), false, "this run changed nothing"},
		{"an ended session before the commit", pg("57P01"), false, "this run changed nothing"},
		{"no table", pg("42P01"), false, "not the database of the participation controllers, or its migrations are missing (database d on server s:5432)"},
		{"no role", pg("42704"), false, "migrations are missing"},
		{"refused", fmt.Errorf("prove: %w", participationstore.ErrRefused), false, "this run changed nothing"},
		{"not found", fmt.Errorf("find: %w", participationstore.ErrNotFound), false, "has ended or does not exist; this run changed nothing"},
	} {
		got := s.explain(c.err)
		if !strings.Contains(got.Error(), c.want) || strings.Contains(got.Error(), "unknown whether") != c.unknown || !errors.Is(got, c.err) {
			t.Errorf("%s: %q, want %q, unknown %v, the cause kept", c.name, got, c.want, c.unknown)
		}
		if c.unknown && strings.Contains(got.Error(), "changed nothing") {
			t.Errorf("%s: %q says that nothing changed", c.name, got)
		}
	}
}

func TestTheDryRunSaysSinceWhenTheActivationIsClosing(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := printEntry(&out, "database d on server s:5432", entryAt(now, nil)); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "closing since 2026-12-21T09:40:00Z (20m0s)") {
		t.Errorf("the activation shows no closing time:\n%s", got)
	}
}

func TestTheDryRunShowsNoClosingTimeOfAnActivationThatIsNotClosing(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	active := entryAt(now, func(e *participationstore.Entry) { e.State, e.Closing = participationstore.StateActive, time.Time{} })
	writtenOff := entryAt(now, func(e *participationstore.Entry) { e.State = participationstore.StateWrittenOff }) // it closes no more
	for _, e := range []participationstore.Entry{active, writtenOff} {
		out.Reset()
		if err := printEntry(&out, "database d on server s:5432", e); err != nil || strings.Contains(out.String(), "closing since") {
			t.Errorf("%s: %q, %v", e.State, out.String(), err)
		}
	}
}
