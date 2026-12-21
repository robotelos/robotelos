//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// writeOffRig is a database with the engine chain, and the login of an operator that the roles command made.
type writeOffRig struct {
	admin    *sql.DB
	adminURL string
	login    string
	password string
	vars     map[string]string // as the operator
}

func newWriteOffRig(t *testing.T) *writeOffRig {
	t.Helper()
	adminVars, admin := storeDB(t)
	r := &writeOffRig{admin: admin, adminURL: adminVars["ROBOTELOS_DATABASE_URL"], login: randomLogin(t), password: "operator-pw-" + randomLogin(t)}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP OWNED BY `+r.login)
		_, _ = admin.ExecContext(context.Background(), `DROP ROLE IF EXISTS `+r.login)
	})
	// The login is made the way a person would make it, by the command of the help.
	rolesVars := map[string]string{"ROBOTELOS_DATABASE_URL": r.adminURL, "ROBOTELOS_ROLE_PASSWORD_" + strings.ToUpper(r.login): r.password}
	if out, err := runErr(t, rolesVars, "roles", "--wait", "5s", "--role", r.login+"=robotelos_participation_operator"); err != nil {
		t.Fatalf("roles: %q, %v", out, err)
	}
	r.vars = map[string]string{operatorURLVariable: urlAs(t, r.adminURL, r.login, r.password)}
	return r
}

// plant writes an activation of the call "call-0000000000-<name>" as a restore would, without the guards.
func (r *writeOffRig) plant(t *testing.T, name, state, resource, settle string) {
	t.Helper()
	tx, err := r.admin.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	call := "call-0000000000-" + name
	wanted := map[string]string{"closing": "absent", "reserved": "present", "ended": "absent"}[state]
	observed := map[string]string{"closing": "unknown", "reserved": "none", "ended": "absent"}[state]
	ended := "NULL"
	if state == "ended" {
		ended = "clock_timestamp()"
	}
	if state == "reserved" {
		settle = "NULL"
	}
	for _, q := range []string{
		`SET LOCAL session_replication_role = replica`,
		fmt.Sprintf(`INSERT INTO robotelos_participation_calls (account_id, call_id, generation, store_epoch)
			SELECT 'account-one', '%s', 1, epoch FROM robotelos_participation_store`, call),
		fmt.Sprintf(`INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, owner_epoch, request_digest,
			principal, agent_id, audience, grant_id, consent_revision, permission_until, provider, resource_id, state, wanted, observed, settle_after, ended_at)
			VALUES ('account-one', '%s', 1, 'one', 1, 'digest', 'principal-secret', 'agent', 'audience', 'grant-secret', 1,
			clock_timestamp() + interval '1 minute', 'asterisk', $1, '%s', '%s', '%s', %s, %s)`, call, state, wanted, observed, settle, ended),
	} {
		args := []any{}
		if strings.Contains(q, "$1") {
			args = append(args, resource)
		}
		if _, err := tx.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

const settled = `clock_timestamp() - interval '1 minute'`

// hold makes a process the owner of the call, with a running lease.
func (r *writeOffRig) hold(t *testing.T, name string) {
	t.Helper()
	tx, err := r.admin.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(t.Context(), `UPDATE robotelos_participation_calls SET owner = 'process-one', lease_until = clock_timestamp() + interval '1 hour'
		WHERE call_id = $1`, "call-0000000000-"+name); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func (r *writeOffRig) state(t *testing.T) (state string) {
	t.Helper()
	if err := r.admin.QueryRowContext(t.Context(), `SELECT state FROM robotelos_participations WHERE call_id = $1`, "call-0000000000-one").Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func (r *writeOffRig) records(t *testing.T) (n int) {
	t.Helper()
	if err := r.admin.QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_participation_write_offs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *writeOffRig) snapshot(t *testing.T) string {
	t.Helper()
	var s string
	if err := r.admin.QueryRowContext(t.Context(), `SELECT COALESCE((SELECT string_agg(p::text, E'\n' ORDER BY p::text) FROM robotelos_participations p), '') ||
		COALESCE((SELECT string_agg(c::text, E'\n' ORDER BY c::text) FROM robotelos_participation_calls c), '') ||
		COALESCE((SELECT string_agg(w::text, E'\n' ORDER BY w::text) FROM robotelos_participation_write_offs w), '')`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// lastLine is the one JSON line of a failure: a command can show an activation before it fails.
func lastLine(res result) result {
	lines := strings.Split(strings.TrimSuffix(res.stdout, "\n"), "\n")
	res.stdout = lines[len(lines)-1] + "\n"
	return res
}

func args(name string, extra ...string) []string {
	return append([]string{
		writeOffCmd, "--account", "account-one", "--call", "call-0000000000-" + name, "--generation", "1",
		"--activation", "one", "--operator", "Jane Operator", "--reason", "the media server is gone for good",
	}, extra...)
}

// noSecrets checks that neither stream shows the URL, the password or the login's URL.
func (r *writeOffRig) noSecrets(t *testing.T, res result) {
	t.Helper()
	for _, s := range []string{res.stdout, res.stderr} {
		if strings.Contains(s, r.password) || strings.Contains(s, "postgres://") {
			t.Fatalf("the output shows the password or the URL: %q", s)
		}
	}
}

func TestStuckParticipationsListsWhatTheOperatorSeesAndIsReadOnly(t *testing.T) {
	r := newWriteOffRig(t)
	empty := runCLI(t, r.vars, stuckCmd)
	if empty.code != 0 || !strings.Contains(empty.stdout, "nothing is stuck in database ") || !strings.Contains(empty.stdout, " on server ") {
		t.Fatalf("an empty database: %+v", empty)
	}
	r.plant(t, "old", "closing", "rbt-evil\nstuck: none \u202e", settled)
	r.plant(t, "new", "closing", "rbt-2", settled)
	r.plant(t, "act", "reserved", "rbt-3", settled)
	r.plant(t, "end", "ended", "rbt-4", settled)
	r.hold(t, "old")
	before := r.snapshot(t)
	res := runCLI(t, r.vars, stuckCmd)
	t.Logf("stuck-participations:\n%s", res.stdout)
	if res.code != 0 || res.stderr != "" {
		t.Fatalf("%+v", res)
	}
	for _, want := range []string{"stuck activations in database ", "CLOSING FOR", "call-0000000000-old", "call-0000000000-new", `"rbt-evil\nstuck: none \u202e"`, "held: a process holds this call and MAY go on trying"} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("the list lacks %q:\n%s", want, res.stdout)
		}
	}
	if strings.Contains(res.stdout, "call-0000000000-act") || strings.Contains(res.stdout, "call-0000000000-end") || strings.Contains(res.stdout, "\u202e") {
		t.Errorf("the list shows a state that is not stuck, or a raw direction character:\n%s", res.stdout)
	}
	if strings.Index(res.stdout, "call-0000000000-old") > strings.Index(res.stdout, "call-0000000000-new") {
		t.Errorf("the oldest comes first:\n%s", res.stdout)
	}
	one := runCLI(t, r.vars, stuckCmd, "--limit", "1")
	if one.code != 0 || strings.Contains(one.stdout, "call-0000000000-new") || !strings.Contains(one.stdout, "there are more stuck activations than the 1 shown") {
		t.Errorf("--limit 1: %+v", one)
	}
	r.noSecrets(t, res)
	if r.snapshot(t) != before {
		t.Error("the listing changed the database")
	}
}

func TestWriteOffParticipationShowsFirstAndWritesOnlyWithYes(t *testing.T) {
	r := newWriteOffRig(t)
	r.plant(t, "one", "closing", "rbt-1", settled)
	r.hold(t, "one")
	before := r.snapshot(t)

	dry := runCLI(t, r.vars, args("one")...)
	t.Logf("dry run:\n%s", dry.stdout)
	if dry.code != 0 || dry.stderr != "" {
		t.Fatalf("dry run: %+v", dry)
	}
	for _, want := range []string{
		"activation \"one\" of call \"call-0000000000-one\"", " as of ", "state \"closing\"", "MAY go on trying", "There is no undo",
		"the call stays blocked", "The state can change until --yes", "nothing was changed; run it again with --yes", `"Jane Operator"`,
	} {
		if !strings.Contains(dry.stdout, want) {
			t.Errorf("the dry run lacks %q:\n%s", want, dry.stdout)
		}
	}
	if r.snapshot(t) != before || r.records(t) != 0 {
		t.Fatal("the dry run changed the database")
	}

	yes := runCLI(t, r.vars, args("one", "--yes")...)
	t.Logf("--yes:\n%s", yes.stdout)
	if yes.code != 0 || yes.stderr != "" || !strings.Contains(yes.stdout, "written off: operator \"Jane Operator\", reason \"the media server is gone for good\", database login \""+r.login+"\", at ") {
		t.Fatalf("--yes: %+v", yes)
	}
	if r.state(t) != "written_off" || r.records(t) != 1 {
		t.Fatalf("state %s, %d records", r.state(t), r.records(t))
	}

	// A repeat, also under another name, shows the first record and changes nothing.
	again := runCLI(t, r.vars, append(args("one", "--yes"), "--operator", "John Operator")...)
	t.Logf("repeat:\n%s", again.stdout)
	if again.code != 0 || !strings.Contains(again.stdout, "already written off") || !strings.Contains(again.stdout, `operator "Jane Operator"`) || strings.Contains(again.stdout, "John") || r.records(t) != 1 {
		t.Fatalf("repeat: %+v", again)
	}
	// The dry run of a written-off activation shows the record, too.
	if shown := runCLI(t, r.vars, args("one")...); shown.code != 0 || !strings.Contains(shown.stdout, "already written off, nothing to do") {
		t.Errorf("a dry run after the write-off: %+v", shown)
	}
	for _, res := range []result{dry, yes, again} {
		r.noSecrets(t, res)
	}
}

func TestWriteOffParticipationIsRefusedWhereTheDatabaseWouldRefuseIt(t *testing.T) {
	r := newWriteOffRig(t)
	r.plant(t, "res", "reserved", "rbt-1", settled)
	r.plant(t, "late", "closing", "rbt-2", `clock_timestamp() + interval '10 minutes'`)
	r.plant(t, "end", "ended", "rbt-3", settled)
	before := r.snapshot(t)
	for _, c := range []struct {
		name string
		want string
	}{
		{"res", `the state is "reserved", and only a closing activation is written off`},
		{"late", "a create that began can still arrive until "},
		{"end", "has ended or does not exist"},
		{"nothing", "has ended or does not exist"},
	} {
		for _, extra := range [][]string{nil, {"--yes"}} {
			a := args(c.name, extra...)
			res := runCLI(t, r.vars, a...)
			wantFailure(t, lastLine(res), a, c.want)
			if !strings.Contains(res.stdout, "changed nothing") && c.name != "res" && c.name != "late" {
				t.Errorf("%q: %q", a, res.stdout)
			}
			r.noSecrets(t, res)
		}
	}
	if r.snapshot(t) != before || r.records(t) != 0 {
		t.Fatal("a refused write-off changed the database")
	}
}

// A login that is no operator gets an error that says so. The owner's variable is never used for it.
func TestWriteOffParticipationRefusesALoginThatIsNoOperatorAndAWrongDatabase(t *testing.T) {
	r := newWriteOffRig(t)
	r.plant(t, "one", "closing", "rbt-1", settled)
	before := r.snapshot(t)
	owner := map[string]string{operatorURLVariable: r.adminURL}
	for _, a := range [][]string{{stuckCmd}, args("one"), args("one", "--yes")} {
		res := runCLI(t, owner, a...)
		wantFailure(t, res, a, "this run changed nothing")
		if !strings.Contains(res.stdout, "refused") || strings.Contains(res.stdout, "postgres://") {
			t.Errorf("%q: %q", a, res.stdout)
		}
	}
	// The operator login on a schema that has no participation tables.
	wrong := map[string]string{operatorURLVariable: urlAs(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), r.login, r.password)}
	for _, a := range [][]string{{stuckCmd}, args("one", "--yes")} {
		res := runCLI(t, wrong, a...)
		wantFailure(t, res, a, "not the database of the participation controllers, or its migrations are missing")
		r.noSecrets(t, res)
	}
	if r.snapshot(t) != before || r.records(t) != 0 {
		t.Fatal("a refused login changed the database")
	}
}

// The commit is done when the output fails: the error says that the activation IS written off.
func TestWriteOffParticipationSaysThatTheActivationIsWrittenOffWhenOnlyTheOutputFailed(t *testing.T) {
	r := newWriteOffRig(t)
	r.plant(t, "one", "closing", "rbt-1", settled)
	var out bytes.Buffer
	env := Env{
		Getenv: func(k string) string { return r.vars[k] },
		Stdout: &failAfter{w: &out, failOn: "written off:"}, Stderr: &bytes.Buffer{}, Now: time.Now,
	}
	code := Run(context.Background(), args("one", "--yes"), env)
	if code != 1 || r.state(t) != "written_off" || r.records(t) != 1 {
		t.Fatalf("exit %d, state %s, %d records", code, r.state(t), r.records(t))
	}
	if !strings.Contains(out.String(), "the activation IS written off; only the output failed") {
		t.Fatalf("the failure does not say that the write-off happened: %q", out.String())
	}
}

// Two operators write the same activation off. The second one read it before the first one had written.
func TestTheSlowerOfTwoOperatorsSeesTheRecordOfTheFirst(t *testing.T) {
	r := newWriteOffRig(t)
	r.plant(t, "one", "closing", "rbt-1", settled)
	var out, errOut bytes.Buffer
	first := sync.OnceFunc(func() {
		if res := runCLI(t, r.vars, args("one", "--yes")...); res.code != 0 {
			t.Errorf("the first operator: %+v", res)
		}
	})
	code := Run(context.Background(), append(args("one", "--yes"), "--operator", "John Operator"), Env{
		Getenv: func(k string) string { return r.vars[k] },
		Stdout: writerFunc(func(p []byte) (int, error) { // the first output comes after the second operator has read the activation
			first()
			return out.Write(p) //nolint:wrapcheck // a writer passes the error on as it is
		}),
		Stderr: &errOut, Now: time.Now,
	})
	if got := out.String(); code != 0 || errOut.Len() != 0 || strings.Contains(got, "John") ||
		!strings.Contains(got, `already written off, the first record is shown; this run changed nothing: operator "Jane Operator"`) {
		t.Fatalf("exit %d, %q, %q", code, got, errOut.String())
	}
	if n := r.records(t); n != 1 {
		t.Errorf("%d records", n)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// Without a screen to show it on, nothing is written off.
func TestWriteOffParticipationChangesNothingWhenItCannotShowTheActivation(t *testing.T) {
	r := newWriteOffRig(t)
	r.plant(t, "one", "closing", "rbt-1", settled)
	before := r.snapshot(t)
	var out bytes.Buffer
	for name, line := range map[string][]string{"activation": args("one", "--yes"), "stuck activations": {stuckCmd}} {
		code := Run(context.Background(), line, Env{
			Getenv: func(k string) string { return r.vars[k] },
			Stdout: &failAfter{w: &out, failOn: name}, Stderr: &bytes.Buffer{}, Now: time.Now,
		})
		if code != 1 || r.snapshot(t) != before || r.records(t) != 0 {
			t.Errorf("%s: exit %d, %d records", name, code, r.records(t))
		}
	}
}

// failAfter writes to w, and fails on the first write that holds the text.
type failAfter struct {
	w      *bytes.Buffer
	failOn string
}

func (f *failAfter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), f.failOn) {
		return 0, errors.New("the terminal is gone")
	}
	return f.w.Write(p) //nolint:wrapcheck // a writer passes the error on as it is
}

// A lock held by another session ends the run after the limit of the store, and nothing was written.
func TestWriteOffParticipationBehindALockChangesNothing(t *testing.T) {
	r := newWriteOffRig(t)
	r.plant(t, "one", "closing", "rbt-1", settled)
	tx, err := r.admin.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	if _, err := tx.ExecContext(t.Context(), `SELECT 1 FROM robotelos_participations FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	a := args("one", "--yes")
	res := runCLI(t, r.vars, a...)
	// The read of the activation is not blocked by FOR UPDATE; the write is, and the lock timeout ends it before any COMMIT.
	wantFailure(t, lastLine(res), a, "this run changed nothing")
	if !strings.Contains(res.stdout, "lock timeout") {
		t.Errorf("the failure does not name the lock timeout: %q", res.stdout)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if r.state(t) != "closing" || r.records(t) != 0 {
		t.Fatalf("state %s, %d records", r.state(t), r.records(t))
	}
}
