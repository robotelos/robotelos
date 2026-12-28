// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The control migration that makes prompt and skill names unique per account, team and personal alike (#227).
const accountNamesMigration = "20261211090508"

const (
	namesAccount = "00000000-0000-0000-0000-0000000002b1"
	namesOwner   = "00000000-0000-0000-0000-0000000002a1"
	namesMemberX = "00000000-0000-0000-0000-0000000002a2"
	namesMemberY = "00000000-0000-0000-0000-0000000002a3"
)

// controlChainUpTo loads the control chain and splits it into the migrations before the account-wide names, the
// migration itself, and the two migrations that created the per-scope indexes.
func controlChainUpTo(t *testing.T) (before []migrate.Migration, names, prompts, skills migrate.Migration) {
	t.Helper()
	all, err := migrate.LoadInstanceFS(db.Migrations, "control/migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		switch {
		case m.Version < accountNamesMigration:
			before = append(before, m)
		case m.Version == accountNamesMigration:
			names = m
		}
		switch m.Version {
		case "20261118340000":
			prompts = m
		case "20261118350000":
			skills = m
		}
	}
	if names.Version == "" || prompts.Version == "" || skills.Version == "" {
		t.Fatalf("want the migrations %s, 20261118340000 and 20261118350000 in the control chain", accountNamesMigration)
	}
	return before, names, prompts, skills
}

func seedNamesAccount(t *testing.T, conn *sql.DB) {
	t.Helper()
	mustExec(t, conn, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, 'o@names.test'), ($2, 'x@names.test'), ($3, 'y@names.test')`,
		namesOwner, namesMemberX, namesMemberY)
	mustExec(t, conn, `INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES ($1, $2, 'Names', 'names')`, namesAccount, namesOwner)
	mustExec(t, conn, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
		($1, $4, 'owner'), ($2, $4, 'developer'), ($3, $4, 'developer')`, namesOwner, namesMemberX, namesMemberY, namesAccount)
}

func mustExec(t *testing.T, conn *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func indexExists(t *testing.T, conn *sql.DB, name string) bool {
	t.Helper()
	var exists bool
	if err := conn.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}

func rowsOf(t *testing.T, conn *sql.DB, table string) string {
	t.Helper()
	rows, err := conn.Query(`SELECT id::text || '/' || name || '/' || scope || '/' || coalesce(owner_user_id::text, '-') FROM ` + table + ` ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, ",")
}

var perScopeIndexes = []string{"prompts_team_name_idx", "prompts_personal_name_idx", "skills_team_name_idx", "skills_personal_name_idx"}
var accountIndexes = []string{"prompts_account_name_idx", "skills_account_name_idx"}

// A database that already holds a name twice in one account stops the migration: the error lists every row of the
// clash (account, name, id, scope and owner), no row changes, and the per-scope indexes stay as they were.
func TestTheAccountNameMigrationStopsOnDuplicatesAndListsThem(t *testing.T) {
	for _, table := range []string{"prompts", "skills"} {
		t.Run(table, func(t *testing.T) {
			ctx := context.Background()
			before, names, _, _ := controlChainUpTo(t)
			conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
			if err := migrate.Apply(ctx, conn, before); err != nil {
				t.Fatalf("migrate to the per-scope names: %v", err)
			}
			seedNamesAccount(t, conn)
			const (
				team      = "00000000-0000-0000-0000-0000000002c1"
				personal  = "00000000-0000-0000-0000-0000000002c2"
				ofMemberX = "00000000-0000-0000-0000-0000000002c3"
				ofMemberY = "00000000-0000-0000-0000-0000000002c4"
				unique    = "00000000-0000-0000-0000-0000000002c5"
			)
			// A team row and a personal row named greeter; two members' personal rows named notes; one free name.
			mustExec(t, conn, `INSERT INTO `+table+` (id, account_id, name) VALUES ($1, $2, 'greeter')`, team, namesAccount)
			mustExec(t, conn, `INSERT INTO `+table+` (id, account_id, name, scope, owner_user_id) VALUES
				($1, $5, 'greeter', 'personal', $6), ($2, $5, 'notes', 'personal', $6), ($3, $5, 'notes', 'personal', $7),
				($4, $5, 'alone', 'personal', $7)`, personal, ofMemberX, ofMemberY, unique, namesAccount, namesMemberX, namesMemberY)
			rowsBefore := rowsOf(t, conn, table)

			err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), names))
			if err == nil {
				t.Fatal("the migration must stop on duplicate names")
			}
			msg := err.Error()
			for _, want := range []string{namesAccount, "greeter", "notes", team, personal, ofMemberX, ofMemberY, "team", "personal", namesMemberX, namesMemberY, table} {
				if !strings.Contains(msg, want) {
					t.Errorf("the error must name %q: %s", want, msg)
				}
			}
			if strings.Contains(msg, unique) {
				t.Errorf("the error must not list a row whose name is free: %s", msg)
			}
			if got := rowsOf(t, conn, table); got != rowsBefore {
				t.Errorf("no row may change:\nbefore %s\nafter  %s", rowsBefore, got)
			}
			for _, idx := range perScopeIndexes {
				if !indexExists(t, conn, idx) {
					t.Errorf("the per-scope index %s must stay while the migration stops", idx)
				}
			}
			for _, idx := range accountIndexes {
				if indexExists(t, conn, idx) {
					t.Errorf("the account-wide index %s must not exist after the migration stopped", idx)
				}
			}
		})
	}
}

// Without duplicates the migration replaces the per-scope indexes by one index per account and name, and it can run
// again, also after the older migrations ran again (the pgTAP runner applies every migration twice).
func TestTheAccountNameMigrationReplacesThePerScopeIndexes(t *testing.T) {
	ctx := context.Background()
	before, names, prompts, skills := controlChainUpTo(t)
	conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
	if err := migrate.Apply(ctx, conn, before); err != nil {
		t.Fatalf("migrate to the per-scope names: %v", err)
	}
	seedNamesAccount(t, conn)
	for _, table := range []string{"prompts", "skills"} {
		mustExec(t, conn, `INSERT INTO `+table+` (account_id, name) VALUES ($1, 'greeter')`, namesAccount)
		mustExec(t, conn, `INSERT INTO `+table+` (account_id, name, scope, owner_user_id) VALUES ($1, 'notes', 'personal', $2)`, namesAccount, namesMemberX)
	}
	// A prompt and a skill may share a name: two kinds, two spaces of names.
	if err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), names)); err != nil {
		t.Fatalf("the migration must pass without duplicates: %v", err)
	}
	check := func(when string) {
		t.Helper()
		for _, idx := range accountIndexes {
			if !indexExists(t, conn, idx) {
				t.Errorf("%s: the index %s must exist", when, idx)
			}
		}
		for _, idx := range perScopeIndexes {
			if indexExists(t, conn, idx) {
				t.Errorf("%s: the per-scope index %s must be gone", when, idx)
			}
		}
	}
	check("after the migration")
	// Run the files again as the pgTAP runner does: the older ones re-create the per-scope indexes, this one drops them.
	for _, m := range []migrate.Migration{prompts, skills, names, names} {
		if _, err := conn.ExecContext(ctx, m.SQL); err != nil {
			t.Fatalf("run %s again: %v", m.Name, err)
		}
	}
	check("after a second run")
	for _, table := range []string{"prompts", "skills"} {
		if _, err := conn.Exec(`INSERT INTO `+table+` (account_id, name, scope, owner_user_id) VALUES ($1, 'greeter', 'personal', $2)`,
			namesAccount, namesMemberY); err == nil || !strings.Contains(err.Error(), table+"_account_name_idx") {
			t.Errorf("%s: a personal name equal to a team name must hit %s_account_name_idx, got %v", table, table, err)
		}
		if _, err := conn.Exec(`INSERT INTO `+table+` (account_id, name, scope, owner_user_id) VALUES ($1, 'notes', 'personal', $2)`,
			namesAccount, namesMemberY); err == nil || !strings.Contains(err.Error(), table+"_account_name_idx") {
			t.Errorf("%s: another member's personal name must hit %s_account_name_idx, got %v", table, table, err)
		}
	}
}
