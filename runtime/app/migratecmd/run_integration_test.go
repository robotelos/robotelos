//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

func dbVars(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{"ROBOTELOS_DATABASE_URL": pgtest.EmptySchema(t, pgtest.BaseURL(t))}
}

func TestUpDataFromAnEmptyDirectoryAppliesOnlyTheDataChainToItsLedger(t *testing.T) {
	t.Chdir(t.TempDir())
	vars := dbVars(t)
	out, err := runErr(t, vars, "up", "data")
	if err != nil || !strings.Contains(out, "applied 20261118090000_release_store.sql") {
		t.Fatalf("up data = %q, %v", out, err)
	}
	if out, err := runErr(t, vars, "up", "data"); err != nil || !strings.Contains(out, "up to date") {
		t.Fatalf("second up data = %q, %v", out, err)
	}
	conn := pgtest.OpenDB(t, vars["ROBOTELOS_DATABASE_URL"], 1)
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM robotelos_schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	data, _ := resolveChain(db.Migrations, "data", "")
	if n != len(data) {
		t.Fatalf("ledger holds %d versions, the data chain has %d: another chain leaked in", n, len(data))
	}
}

func TestNoArgumentAppliesEngineAndControlFromTheEmbeddedCopy(t *testing.T) {
	t.Chdir(t.TempDir())
	vars := dbVars(t)
	// With no subcommand the command is up and takes its flags.
	for _, args := range [][]string{{"up", "--dry-run"}, {"--dry-run"}} {
		if out, err := runErr(t, vars, args...); err == nil || !strings.Contains(err.Error(), "online migration") || !strings.Contains(err.Error(), "exit status 1") {
			t.Fatalf("%v = %q, %v; want the online-migration limitation", args, out, err)
		}
	}
	conn := pgtest.OpenDB(t, vars["ROBOTELOS_DATABASE_URL"], 1)
	var exists bool
	if err := conn.QueryRow(`SELECT to_regclass('robotelos_schema_migrations') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatalf("a dry run left a version table behind: %v, %v", exists, err)
	}
	if _, err := runErr(t, vars); err != nil {
		t.Fatalf("no argument: %v", err)
	}
	both, _ := resolveChain(db.Migrations, "", "")
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM robotelos_schema_migrations`).Scan(&n); err != nil || n != len(both) {
		t.Fatalf("ledger = %d, want %d (%v)", n, len(both), err)
	}
	// status shows nothing pending, as text and as JSON.
	out, err := runErr(t, vars, "status")
	if err != nil || strings.Contains(out, "pending") || !strings.Contains(out, "applied") {
		t.Fatalf("status = %q, %v", out, err)
	}
	for _, args := range [][]string{{"status", "-o", "json"}, {"status", "--output", "json"}} {
		out, err = runErr(t, vars, args...)
		if err != nil || !strings.Contains(out, `"orphans": []`) {
			t.Fatalf("%v = %q, %v", args, out, err)
		}
	}
}

func TestDiskDirectoryVariableStillWorksAsTheChartsUseIt(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/20261113120000_one.sql", []byte("CREATE TABLE IF NOT EXISTS from_disk (id int);"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := dbVars(t)
	vars["ROBOTELOS_MIGRATIONS_DIR"] = dir
	if out, err := runErr(t, vars); err != nil || !strings.Contains(out, "applied 20261113120000_one.sql") {
		t.Fatalf("disk up = %q, %v", out, err)
	}
}

func TestRepairForgetsAndRecordsAVersionWithoutRunningItsSQL(t *testing.T) {
	t.Chdir(t.TempDir())
	vars := dbVars(t)
	if _, err := runErr(t, vars, "up", "data"); err != nil {
		t.Fatal(err)
	}
	const v = "20261118090000"
	if out, err := runErr(t, vars, "repair", "data", "--status", "reverted", "--yes", v); err != nil || !strings.Contains(out, "forgot") {
		t.Fatalf("repair reverted = %q, %v", out, err)
	}
	if out, err := runErr(t, vars, "status", "data"); err != nil || !strings.Contains(out, "pending") {
		t.Fatalf("status after revert = %q, %v", out, err)
	}
	if out, err := runErr(t, vars, "repair", "data", "--status", "applied", "--yes", v); err != nil || !strings.Contains(out, "recorded") {
		t.Fatalf("repair applied = %q, %v", out, err)
	}
	if out, err := runErr(t, vars, "up", "data"); err != nil || !strings.Contains(out, "up to date") {
		t.Fatalf("up after repair = %q, %v", out, err)
	}
}

func TestRolesWaitsAndCreatesALoginRoleThatCannotBypassRLS(t *testing.T) {
	t.Chdir(t.TempDir())
	vars := dbVars(t)
	if _, err := runErr(t, vars); err != nil { // the migrations create the group roles
		t.Fatal(err)
	}
	login := randomLogin(t)
	vars["ROBOTELOS_ROLE_PASSWORD_"+strings.ToUpper(login)] = "pw-with-'quote"
	t.Cleanup(func() {
		conn := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
		_, _ = conn.Exec(`DROP ROLE IF EXISTS ` + login)
	})
	for i := 0; i < 2; i++ { // twice: a second run finds the same role
		out, err := runErr(t, vars, "roles", "--wait", "5s", "--role", login+"=robotelos_app")
		if err != nil || !strings.Contains(out, "role "+login+" ready") || strings.Contains(out, "pw-with") {
			t.Fatalf("roles run %d = %q, %v", i, out, err)
		}
	}
	conn := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
	var canLogin, bypass, super, member bool
	err := conn.QueryRowContext(context.Background(), `SELECT r.rolcanlogin, r.rolbypassrls, r.rolsuper,
		pg_has_role($1, 'robotelos_app', 'member') FROM pg_roles r WHERE r.rolname = $1`, login).Scan(&canLogin, &bypass, &super, &member)
	if err != nil || !canLogin || bypass || super || !member {
		t.Fatalf("login=%v bypassrls=%v super=%v member=%v err=%v", canLogin, bypass, super, member, err)
	}
	// The SCRAM verifier is the password: the login role connects with it.
	u, perr := neturl.Parse(pgtest.BaseURL(t))
	if perr != nil {
		t.Fatal(perr)
	}
	u.User = neturl.UserPassword(login, "pw-with-'quote")
	if err := pgtest.OpenDB(t, u.String(), 1).Ping(); err != nil {
		t.Fatalf("login with the password failed: %v", err)
	}
}

// The worker login joins robotelos_worker, which the migrations leave without BYPASSRLS (issue #446): the worker
// reads queued turns of every account through the worker policies, not by bypassing row level security.
func TestRolesCreatesAWorkerLoginThatReadsTurnsOfSeveralAccountsThroughThePolicies(t *testing.T) {
	t.Chdir(t.TempDir())
	vars := dbVars(t)
	if out, err := runErr(t, vars); err != nil {
		t.Fatalf("up = %q, %v", out, err)
	}
	login := randomLogin(t)
	const password = "worker-pw"
	vars["ROBOTELOS_ROLE_PASSWORD_"+strings.ToUpper(login)] = password
	admin := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
	t.Cleanup(func() { _, _ = admin.Exec(`DROP ROLE IF EXISTS ` + login) })

	out, err := runErr(t, vars, "roles", "--wait", "5s", "--role", login+"=robotelos_worker")
	if err != nil || !strings.Contains(out, "role "+login+" ready") {
		t.Fatalf("roles with the worker group = %q, %v", out, err)
	}

	var groupBypass, loginBypass, super, member bool
	if err := admin.QueryRow(`SELECT g.rolbypassrls, l.rolbypassrls, l.rolsuper, pg_has_role(l.rolname, 'robotelos_worker', 'member')
		FROM pg_roles g, pg_roles l WHERE g.rolname = 'robotelos_worker' AND l.rolname = $1`, login).Scan(&groupBypass, &loginBypass, &super, &member); err != nil {
		t.Fatal(err)
	}
	if groupBypass || loginBypass || super || !member {
		t.Fatalf("group bypassrls=%v, login bypassrls=%v super=%v member=%v", groupBypass, loginBypass, super, member)
	}

	// Queued turns of two accounts, written as the table owner.
	owner := pgtest.OpenDB(t, vars["ROBOTELOS_DATABASE_URL"], 1)
	for _, s := range []string{
		`INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ('ca1', 'acct_1'), ('cb1', 'acct_2')`,
		`INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to)
		 VALUES ('ta1', 'acct_1', 'ca1', 'reply', 'par_agent', 'mock', 'ea1', 1), ('tb1', 'acct_2', 'cb1', 'reply', 'par_agent', 'mock', 'eb1', 1)`,
	} {
		if _, err := owner.Exec(s); err != nil {
			t.Fatal(err)
		}
	}

	// The login connects with its password and reads both accounts' turns, as itself and after SET ROLE.
	u, err := neturl.Parse(vars["ROBOTELOS_DATABASE_URL"])
	if err != nil {
		t.Fatal(err)
	}
	u.User = neturl.UserPassword(login, password)
	worker := pgtest.OpenDB(t, u.String(), 1)
	ctx := context.Background()
	conn, err := worker.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	for _, stmt := range []string{"", "SET ROLE robotelos_worker"} {
		if stmt != "" {
			if _, err := conn.ExecContext(ctx, stmt); err != nil {
				t.Fatal(err)
			}
		}
		var n int
		var bypass bool
		if err := conn.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM robotelos_agent_turns WHERE account_id IN ('acct_1', 'acct_2')),
			(SELECT rolbypassrls FROM pg_roles WHERE rolname = current_user)`).Scan(&n, &bypass); err != nil {
			t.Fatalf("%q: %v", stmt, err)
		}
		if n != 2 || bypass {
			t.Fatalf("%q: the worker counts %d turns (bypassrls %v), want 2 turns of two accounts through the policies", stmt, n, bypass)
		}
	}
}

func randomLogin(t *testing.T) string {
	t.Helper()
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return "mt_" + hex.EncodeToString(b[:])
}

func ledgerCount(t *testing.T, url string) int {
	t.Helper()
	conn := pgtest.OpenDB(t, url, 1)
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM robotelos_schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUpOfTheOtherChainIsRefusedBeforeAnythingIsAppliedOrRecorded(t *testing.T) {
	t.Chdir(t.TempDir())
	// up data on an engine+control database.
	vars := dbVars(t)
	if _, err := runErr(t, vars); err != nil {
		t.Fatal(err)
	}
	before := ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"])
	if _, err := runErr(t, vars, "up", "data"); err == nil || !strings.Contains(err.Error(), "chain") {
		t.Fatalf("up data on an engine+control database: err = %v", err)
	}
	if _, err := runErr(t, vars, "up", "data", "--dry-run"); err == nil {
		t.Fatal("dry-run of up data on an engine+control database was accepted")
	}
	if after := ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"]); after != before {
		t.Fatalf("ledger grew from %d to %d", before, after)
	}
	// plain up on a data database.
	vars = dbVars(t)
	if _, err := runErr(t, vars, "up", "data"); err != nil {
		t.Fatal(err)
	}
	before = ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"])
	if _, err := runErr(t, vars); err == nil || !strings.Contains(err.Error(), "chain") {
		t.Fatalf("plain up on a data database: err = %v", err)
	}
	if after := ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"]); after != before {
		t.Fatalf("ledger grew from %d to %d", before, after)
	}
	conn := pgtest.OpenDB(t, vars["ROBOTELOS_DATABASE_URL"], 1)
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM robotelos_schema_migrations WHERE version = '20261113120100'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("an engine migration was recorded in the data ledger: %d, %v", n, err)
	}
}

func TestRolesRefuseAGroupThatCanLogInIsSuperOrBypassesRLS(t *testing.T) {
	t.Chdir(t.TempDir())
	vars := dbVars(t)
	login := randomLogin(t)
	vars["ROBOTELOS_ROLE_PASSWORD_"+strings.ToUpper(login)] = "pw"
	admin := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
	loginGroup := randomLogin(t)
	bypassGroup := randomLogin(t)
	for _, s := range []string{
		"CREATE ROLE " + loginGroup + " LOGIN",
		"CREATE ROLE " + bypassGroup + " NOLOGIN BYPASSRLS",
	} {
		if _, err := admin.Exec(s); err != nil {
			t.Skipf("cannot create test roles: %v", err)
		}
	}
	t.Cleanup(func() {
		for _, r := range []string{login, loginGroup, bypassGroup} {
			_, _ = admin.Exec(`DROP ROLE IF EXISTS ` + r)
		}
	})
	for _, g := range []string{"postgres", loginGroup, bypassGroup, "no_such_group_xyz"} {
		_, err := runErr(t, vars, "roles", "--wait", "5s", "--role", login+"="+g)
		if err == nil {
			t.Fatalf("group %s was accepted", g)
		}
	}
	var n int
	if err := admin.QueryRow(`SELECT count(*) FROM pg_roles WHERE rolname = $1`, login).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the login role was created despite the refusal: %d, %v", n, err)
	}
}

func TestUpFailsWithALockTimeoutWhenAStatementWaitsLongerThanTheBound(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "20261113120000_alter_blocked.sql"), []byte("ALTER TABLE blocked ADD COLUMN note text;"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := dbVars(t)
	vars["ROBOTELOS_MIGRATIONS_DIR"] = dir
	holderDB := pgtest.OpenDB(t, vars["ROBOTELOS_DATABASE_URL"], 1)
	if _, err := holderDB.Exec(`CREATE TABLE blocked (id int)`); err != nil {
		t.Fatal(err)
	}
	tx, err := holderDB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`LOCK TABLE blocked IN ACCESS SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = runErr(t, vars, "up", "--lock-timeout", "500ms")
	if err == nil || !strings.Contains(err.Error(), "lock wait timed out") || !strings.Contains(err.Error(), "55P03") {
		t.Fatalf("err = %v, want a lock timeout (the command reports it as a JSON line, exit 1)", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("returned after %v", d)
	}
}
