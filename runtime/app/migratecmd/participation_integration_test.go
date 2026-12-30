//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

var rotatedRe = regexp.MustCompile(`(?m)^new participation epoch ([0-9a-f-]{36}) in database (\S+) on server (\S+)$`)

// storeDB is a database of its own with the engine chain, because there is one epoch for the whole database.
func storeDB(t *testing.T) (map[string]string, *sql.DB) {
	t.Helper()
	admin := pgtest.NewDatabase(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t)).Admin
	return map[string]string{"ROBOTELOS_DATABASE_URL": admin}, pgtest.OpenDB(t, admin, 2)
}

type storeEpoch struct {
	epoch     string
	rotatedAt time.Time
}

func readEpoch(t *testing.T, db *sql.DB) storeEpoch {
	t.Helper()
	var e storeEpoch
	if err := db.QueryRowContext(t.Context(), `SELECT epoch::text, rotated_at FROM robotelos_participation_store`).Scan(&e.epoch, &e.rotatedAt); err != nil {
		t.Fatal(err)
	}
	return e
}

func wantSameEpoch(t *testing.T, before, after storeEpoch) {
	t.Helper()
	if before.epoch != after.epoch || !before.rotatedAt.Equal(after.rotatedAt) {
		t.Fatalf("the store epoch changed from %+v to %+v", before, after)
	}
}

func TestRotateParticipationEpochSetsANewEpochAndStartsTheWaitAgain(t *testing.T) {
	vars, db := storeDB(t)
	var name string
	if err := db.QueryRowContext(t.Context(), `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	cfg, err := url.Parse(vars["ROBOTELOS_DATABASE_URL"])
	if err != nil {
		t.Fatal("the URL of the test is not valid")
	}
	seen := map[string]bool{readEpoch(t, db).epoch: true}
	for i := range 2 {
		var start, end time.Time
		if err := db.QueryRowContext(t.Context(), `SELECT clock_timestamp()`).Scan(&start); err != nil {
			t.Fatal(err)
		}
		r := runCLI(t, vars, rotateParticipation, "--yes")
		if r.code != 0 || r.stderr != "" {
			t.Fatalf("run %d: %+v", i, r)
		}
		if err := db.QueryRowContext(t.Context(), `SELECT clock_timestamp()`).Scan(&end); err != nil {
			t.Fatal(err)
		}
		now := readEpoch(t, db)
		if seen[now.epoch] {
			t.Fatalf("run %d: the epoch %s is not new", i, now.epoch)
		}
		seen[now.epoch] = true
		if now.rotatedAt.Before(start) || now.rotatedAt.After(end) {
			t.Fatalf("run %d: rotated_at = %s, want a time from %s to %s", i, now.rotatedAt, start, end)
		}
		m := rotatedRe.FindStringSubmatch(r.stdout)
		if len(m) != 4 || m[1] != now.epoch || m[2] != name || m[3] != cfg.Host {
			t.Fatalf("run %d: stdout = %q, want the epoch %s, the database %s and the server %s", i, r.stdout, now.epoch, name, cfg.Host)
		}
		if !strings.Contains(r.stdout, "only be cleaned up") {
			t.Fatalf("run %d: stdout = %q, want what the new epoch means", i, r.stdout)
		}
	}
}

func TestRotateParticipationEpochWithoutYesChangesNothing(t *testing.T) {
	vars, db := storeDB(t)
	before := readEpoch(t, db)
	wantUsage(t, runCLI(t, vars, rotateParticipation), []string{rotateParticipation}, "re-run with --yes to confirm")
	wantSameEpoch(t, before, readEpoch(t, db))
}

// behindTheRow starts the command while a transaction of the test holds the row, and returns when it waits.
func behindTheRow(t *testing.T, vars map[string]string, db *sql.DB) (tx *sql.Tx, waiter int, end func() result) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	var holder int
	if err := tx.QueryRowContext(t.Context(), `SELECT pg_backend_pid() FROM robotelos_participation_store FOR UPDATE`).Scan(&holder); err != nil {
		t.Fatal(err)
	}
	done := make(chan result, 1)
	go func() { done <- runCLI(t, vars, rotateParticipation, "--yes") }()
	wait.Eventually(t, "the command waits for the row", time.Minute, func() bool {
		err := db.QueryRowContext(t.Context(), `SELECT pid FROM pg_stat_activity WHERE $1::int = ANY (pg_blocking_pids(pid)) LIMIT 1`, holder).Scan(&waiter)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		return err == nil
	})
	return tx, waiter, func() result {
		t.Helper()
		select {
		case r := <-done:
			return r
		case <-time.After(time.Minute):
			t.Fatal("the command did not end")
			return result{}
		}
	}
}

// The session of the command ends while its statement waits for the row. The command cannot know what happened to the statement.
func TestRotateParticipationEpochSaysThatTheOutcomeIsUnknownWhenItsSessionEnds(t *testing.T) {
	vars, db := storeDB(t)
	before := readEpoch(t, db)
	tx, waiter, end := behindTheRow(t, vars, db)
	mustExec(t, db, fmt.Sprintf(`SELECT pg_terminate_backend(%d)`, waiter))
	args := []string{rotateParticipation, "--yes"}
	r := end()
	wantFailure(t, r, args, unknownEpoch)
	if !strings.Contains(r.stdout, "run the command again") || strings.Contains(r.stdout, "postgres://") {
		t.Fatalf("stdout = %q, want what to do and no URL", r.stdout)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	// What the text tells the operator to do works.
	if out, err := runErr(t, vars, args...); err != nil {
		t.Fatalf("the second run = %q, %v", out, err)
	}
	if now := readEpoch(t, db); now.epoch == before.epoch {
		t.Fatal("the second run set no new epoch")
	}
}

// The wait starts again with the last of two rotations, also when that one waited for the first.
func TestRotateParticipationEpochTakesTheTimeAfterItsWait(t *testing.T) {
	vars, db := storeDB(t)
	tx, _, end := behindTheRow(t, vars, db)
	var other time.Time
	if err := tx.QueryRowContext(t.Context(), `UPDATE robotelos_participation_store SET rotated_at = clock_timestamp() RETURNING rotated_at`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if r := end(); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if now := readEpoch(t, db); now.rotatedAt.Before(other) {
		t.Fatalf("rotated_at = %s, before the other rotation at %s", now.rotatedAt, other)
	}
}

func TestRotateParticipationEpochNamesADatabaseWithoutTheTables(t *testing.T) {
	args := []string{rotateParticipation, "--yes"}
	// The database of the fleet agent has the data chain only.
	data := dbVars(t)
	if out, err := runErr(t, data, "up", "data"); err != nil {
		t.Fatalf("up data = %q, %v", out, err)
	}
	wantFailure(t, runCLI(t, data, args...), args, "no participation tables")
}

// Without the row every new assistant is refused, and no other command makes it again.
func TestRotateParticipationEpochMakesAMissingRow(t *testing.T) {
	vars, db := storeDB(t)
	before := readEpoch(t, db)
	mustExec(t, db, `DELETE FROM robotelos_participation_store`)
	if out, err := runErr(t, vars, rotateParticipation, "--yes"); err != nil {
		t.Fatalf("%q, %v", out, err)
	}
	if now := readEpoch(t, db); now.epoch == before.epoch || now.rotatedAt.Before(before.rotatedAt) {
		t.Fatalf("the store epoch is %+v after %+v", now, before)
	}
}

func TestRotateParticipationEpochIsRefusedForTheLoginOfAController(t *testing.T) {
	vars, db := storeDB(t)
	before := readEpoch(t, db)
	admin := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
	login := randomLogin(t)
	const password = "MARKER-PW-controller-2b9f"
	dropRoles(t, admin, login)
	mustExec(t, admin, "CREATE ROLE "+login+" LOGIN NOSUPERUSER NOBYPASSRLS IN ROLE robotelos_participation PASSWORD '"+password+"'")
	args := []string{rotateParticipation, "--yes"}
	r := runCLI(t, map[string]string{"ROBOTELOS_DATABASE_URL": urlAs(t, vars["ROBOTELOS_DATABASE_URL"], login, password)}, args...)
	wantFailure(t, r, args, "permission denied for table robotelos_participation_store")
	if strings.Contains(r.stdout, "unknown whether") || strings.Contains(r.stdout, password) {
		t.Fatalf("stdout = %q, want a refusal without the password", r.stdout)
	}
	wantSameEpoch(t, before, readEpoch(t, db))
}
