// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The control migration that makes persona names unique per account, team and personal alike, and refuses persona
// names shaped like a UUID (#675).
const personaNamesMigration = "20261217063816"

var personaPerScopeIndexes = []string{"personas_team_name_idx", "personas_personal_name_idx"}

// personaChain splits the control chain into the migrations before the persona names, the migration itself, and the
// migration that created the per-scope persona indexes.
func personaChain(t *testing.T) (before []migrate.Migration, it, fixtures migrate.Migration) {
	t.Helper()
	before, it = controlChainAround(t, personaNamesMigration)
	all, err := migrate.LoadInstanceFS(db.Migrations, "control/migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		if m.Version == "20261122100000" {
			fixtures = m
		}
	}
	if fixtures.Version == "" {
		t.Fatal("want the migration 20261122100000 in the control chain")
	}
	return before, it, fixtures
}

// A persona name held twice in one account, or a persona name shaped like an id, stops the migration: the error lists
// every row (kind, account, name, id, scope and owner for a clash), no row changes, and the indexes stay as they were.
func TestThePersonaNameMigrationStopsOnDuplicatesAndUUIDNamesAndListsThem(t *testing.T) {
	ctx := context.Background()
	before, it, _ := personaChain(t)
	conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
	if err := migrate.Apply(ctx, conn, before); err != nil {
		t.Fatalf("migrate to the per-scope persona names: %v", err)
	}
	seedNamesAccount(t, conn)
	const (
		team      = "00000000-0000-0000-0000-0000000675c1"
		personal  = "00000000-0000-0000-0000-0000000675c2"
		ofMemberX = "00000000-0000-0000-0000-0000000675c3"
		ofMemberY = "00000000-0000-0000-0000-0000000675c4"
		unique    = "00000000-0000-0000-0000-0000000675c5"
		shaped    = "00000000-0000-0000-0000-0000000675c6"
		shapedAs  = "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b"
	)
	// A team row and a personal row named hesitant; two members' personal rows named notes; one free name; one id name.
	mustExec(t, conn, `INSERT INTO personas (id, account_id, name) VALUES ($1, $2, 'hesitant'), ($3, $2, $4)`, team, namesAccount, shaped, shapedAs)
	mustExec(t, conn, `INSERT INTO personas (id, account_id, name, scope, owner_user_id) VALUES
		($1, $5, 'hesitant', 'personal', $6), ($2, $5, 'notes', 'personal', $6), ($3, $5, 'notes', 'personal', $7),
		($4, $5, 'alone', 'personal', $7)`, personal, ofMemberX, ofMemberY, unique, namesAccount, namesMemberX, namesMemberY)
	rowsBefore := rowsOf(t, conn, "personas")

	err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), it))
	if err == nil {
		t.Fatal("the migration must stop on duplicate and id-shaped persona names")
	}
	msg := err.Error()
	for _, want := range []string{"personas", namesAccount, "hesitant", "notes", team, personal, ofMemberX, ofMemberY, "team", "personal", namesMemberX, namesMemberY, shaped, shapedAs} {
		if !strings.Contains(msg, want) {
			t.Errorf("the error must name %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, unique) {
		t.Errorf("the error must not list a row whose name is free: %s", msg)
	}
	if got := rowsOf(t, conn, "personas"); got != rowsBefore {
		t.Errorf("no row may change:\nbefore %s\nafter  %s", rowsBefore, got)
	}
	for _, idx := range personaPerScopeIndexes {
		if !indexExists(t, conn, idx) {
			t.Errorf("the per-scope index %s must stay while the migration stops", idx)
		}
	}
	if indexExists(t, conn, "personas_account_name_idx") {
		t.Error("the account-wide index must not exist after the migration stopped")
	}
	if constraintExists(t, conn, "personas_name_not_uuid") {
		t.Error("personas_name_not_uuid must not exist after the migration stopped")
	}
}

// Only duplicates (no id-shaped name) stop the migration too, and only id-shaped names (no duplicate) do as well.
func TestThePersonaNameMigrationStopsOnEachKindOfOffenderAlone(t *testing.T) {
	for name, seed := range map[string]string{
		"duplicate": `INSERT INTO personas (account_id, name) VALUES ($1, 'same'), ($1, 'other');
			INSERT INTO personas (account_id, name, scope, owner_user_id) VALUES ($1, 'same', 'personal', $2)`,
		"id-shaped": `INSERT INTO personas (account_id, name) VALUES ($1, 'AAAAAAAA-0000-0000-0000-000000000001');
			INSERT INTO personas (account_id, name, scope, owner_user_id) VALUES ($1, 'mine', 'personal', $2)`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			before, it, _ := personaChain(t)
			conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
			if err := migrate.Apply(ctx, conn, before); err != nil {
				t.Fatal(err)
			}
			seedNamesAccount(t, conn)
			for _, stmt := range strings.Split(seed, ";") {
				args := []any{namesAccount}
				if strings.Contains(stmt, "$2") {
					args = append(args, namesMemberX)
				}
				mustExec(t, conn, stmt, args...)
			}
			if err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), it)); err == nil {
				t.Fatal("the migration must stop")
			}
		})
	}
}

// On clean data the migration replaces the per-scope indexes by one index per account and name, adds the validated
// CHECK, and can run again, also after the fixtures migration ran again (the pgTAP runner applies every migration
// twice).
func TestThePersonaNameMigrationReplacesThePerScopeIndexes(t *testing.T) {
	ctx := context.Background()
	before, it, fixtures := personaChain(t)
	conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
	if err := migrate.Apply(ctx, conn, before); err != nil {
		t.Fatal(err)
	}
	seedNamesAccount(t, conn)
	mustExec(t, conn, `INSERT INTO personas (account_id, name) VALUES ($1, 'caller')`, namesAccount)
	mustExec(t, conn, `INSERT INTO personas (account_id, name, scope, owner_user_id) VALUES ($1, 'notes', 'personal', $2)`, namesAccount, namesMemberX)
	if err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), it)); err != nil {
		t.Fatalf("the migration must pass on clean data: %v", err)
	}
	check := func(when string) {
		t.Helper()
		if !indexExists(t, conn, "personas_account_name_idx") {
			t.Errorf("%s: personas_account_name_idx must exist", when)
		}
		for _, idx := range personaPerScopeIndexes {
			if indexExists(t, conn, idx) {
				t.Errorf("%s: the per-scope index %s must be gone", when, idx)
			}
		}
		if !constraintExists(t, conn, "personas_name_not_uuid") {
			t.Errorf("%s: personas_name_not_uuid must exist validated", when)
		}
	}
	check("after the migration")
	for _, m := range []migrate.Migration{fixtures, it, it} {
		if _, err := conn.ExecContext(ctx, m.SQL); err != nil {
			t.Fatalf("run %s again: %v", m.Name, err)
		}
	}
	check("after a second run")
	for name, args := range map[string][]any{
		"a personal name equal to a team name": {namesAccount, "caller", "personal", namesMemberY},
		"another member's personal name":       {namesAccount, "notes", "personal", namesMemberY},
		"a team name equal to a personal name": {namesAccount, "notes", "team", nil},
	} {
		if _, err := conn.Exec(`INSERT INTO personas (account_id, name, scope, owner_user_id) VALUES ($1, $2, $3, $4)`, args...); err == nil ||
			!strings.Contains(err.Error(), "personas_account_name_idx") {
			t.Errorf("%s must hit personas_account_name_idx, got %v", name, err)
		}
	}
	if _, err := conn.Exec(`INSERT INTO personas (account_id, name) VALUES ($1, '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b')`, namesAccount); err == nil ||
		!strings.Contains(err.Error(), "personas_name_not_uuid") {
		t.Errorf("an id-shaped persona name must hit personas_name_not_uuid, got %v", err)
	}
}
