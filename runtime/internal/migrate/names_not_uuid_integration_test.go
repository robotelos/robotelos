// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The control migration that refuses names shaped like a UUID (#230).
const namesNotUUIDMigration = "20261213130000"

var notUUIDConstraints = []string{"agents_name_not_uuid", "prompts_name_not_uuid", "skills_name_not_uuid", "ai_models_name_not_uuid",
	"mcp_servers_name_not_uuid", "fleets_name_not_uuid", "accounts_slug_not_uuid"}

func controlChainAround(t *testing.T, version string) (before []migrate.Migration, it migrate.Migration) {
	t.Helper()
	all, err := migrate.LoadInstanceFS(db.Migrations, "control/migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		switch {
		case m.Version < version:
			before = append(before, m)
		case m.Version == version:
			it = m
		}
	}
	if it.Version == "" {
		t.Fatalf("want the migration %s in the control chain", version)
	}
	return before, it
}

func constraintExists(t *testing.T, conn *sql.DB, name string) bool {
	t.Helper()
	var exists bool
	if err := conn.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = $1 AND convalidated)`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}

func namesOf(t *testing.T, conn *sql.DB) string {
	t.Helper()
	var s string
	if err := conn.QueryRow(`SELECT concat_ws('|',
		(SELECT string_agg(id || '/' || name, ',' ORDER BY id) FROM agents),
		(SELECT string_agg(id || '/' || name, ',' ORDER BY id) FROM prompts),
		(SELECT string_agg(id || '/' || name, ',' ORDER BY id) FROM skills),
		(SELECT string_agg(id || '/' || name, ',' ORDER BY id) FROM ai_models),
		(SELECT string_agg(id || '/' || name, ',' ORDER BY id) FROM mcp_servers),
		(SELECT string_agg(id || '/' || name, ',' ORDER BY id) FROM fleets),
		(SELECT string_agg(id || '/' || coalesce(slug, '-'), ',' ORDER BY id) FROM accounts))`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// Names shaped like an id in each table stop the migration: the error lists each of them (kind, account, name, id),
// no row changes, and no constraint is added.
func TestTheNotUUIDMigrationStopsOnUUIDShapedNamesAndListsThem(t *testing.T) {
	ctx := context.Background()
	before, it := controlChainAround(t, namesNotUUIDMigration)
	conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
	if err := migrate.Apply(ctx, conn, before); err != nil {
		t.Fatalf("migrate to the names before #230: %v", err)
	}
	seedNamesAccount(t, conn)
	const (
		agent  = "00000000-0000-0000-0000-000000023001"
		prompt = "00000000-0000-0000-0000-000000023002"
		skill  = "00000000-0000-0000-0000-000000023003"
		model  = "00000000-0000-0000-0000-000000023004"
		server = "00000000-0000-0000-0000-000000023005"
		fleet  = "00000000-0000-0000-0000-000000023006"
		team   = "00000000-0000-0000-0000-000000023007"
		clean  = "00000000-0000-0000-0000-000000023008"
	)
	shaped := map[string]string{
		agent: "aaaaaaaa-0000-0000-0000-000000000001", prompt: "aaaaaaaa-0000-0000-0000-000000000002",
		skill: "aaaaaaaa-0000-0000-0000-000000000003", model: "AAAAAAAA-0000-0000-0000-000000000004",
		server: "Aaaaaaaa-0000-0000-0000-000000000005", fleet: "aaaaaaaa-0000-0000-0000-000000000006",
		team: "aaaaaaaa-0000-0000-0000-000000000007",
	}
	mustExec(t, conn, `INSERT INTO agents (id, account_id, name) VALUES ($1, $2, $3), ($4, $2, 'clean')`, agent, namesAccount, shaped[agent], clean)
	mustExec(t, conn, `INSERT INTO prompts (id, account_id, name) VALUES ($1, $2, $3)`, prompt, namesAccount, shaped[prompt])
	mustExec(t, conn, `INSERT INTO skills (id, account_id, name) VALUES ($1, $2, $3)`, skill, namesAccount, shaped[skill])
	mustExec(t, conn, `INSERT INTO ai_models (id, account_id, name) VALUES ($1, $2, $3)`, model, namesAccount, shaped[model])
	mustExec(t, conn, `INSERT INTO mcp_servers (id, account_id, name) VALUES ($1, $2, $3)`, server, namesAccount, shaped[server])
	mustExec(t, conn, `INSERT INTO fleets (id, name, fleet_class) VALUES ($1, $2, 'nonprod')`, fleet, shaped[fleet])
	mustExec(t, conn, `INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES ($1, $2, 'Id', $3)`, team, namesOwner, shaped[team])
	rowsBefore := namesOf(t, conn)

	err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), it))
	if err == nil {
		t.Fatal("the migration must stop on names shaped like an id")
	}
	msg := err.Error()
	for _, want := range []string{"agents", "prompts", "skills", "ai_models", "mcp_servers", "fleets", "accounts (slug)", namesAccount} {
		if !strings.Contains(msg, want) {
			t.Errorf("the error must name %q: %s", want, msg)
		}
	}
	for id, name := range shaped {
		if !strings.Contains(msg, id) || !strings.Contains(msg, name) {
			t.Errorf("the error must list %s named %s: %s", id, name, msg)
		}
	}
	if strings.Contains(msg, clean) {
		t.Errorf("the error must not list a row with an ordinary name: %s", msg)
	}
	if got := namesOf(t, conn); got != rowsBefore {
		t.Errorf("no row may change:\nbefore %s\nafter  %s", rowsBefore, got)
	}
	for _, c := range notUUIDConstraints {
		if constraintExists(t, conn, c) {
			t.Errorf("the constraint %s must not exist after the migration stopped", c)
		}
	}
}

// On clean data the migration adds every constraint validated, can run again, and the CHECK decides the one case table
// of #230 (runtime/controlplane/core/testdata) as the Go rule does: model names allow capitals, so every case reaches it.
func TestTheNotUUIDMigrationAddsValidatedConstraintsThatMatchTheCaseTable(t *testing.T) {
	ctx := context.Background()
	before, it := controlChainAround(t, namesNotUUIDMigration)
	conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
	if err := migrate.Apply(ctx, conn, before); err != nil {
		t.Fatalf("migrate to the names before #230: %v", err)
	}
	seedNamesAccount(t, conn)
	mustExec(t, conn, `INSERT INTO agents (account_id, name) VALUES ($1, 'greeter')`, namesAccount)
	if err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), it)); err != nil {
		t.Fatalf("the migration must pass on clean data: %v", err)
	}
	if _, err := conn.ExecContext(ctx, it.SQL); err != nil {
		t.Fatalf("run %s again: %v", it.Name, err)
	}
	for _, c := range notUUIDConstraints {
		if !constraintExists(t, conn, c) {
			t.Errorf("the constraint %s must exist and be validated", c)
		}
	}
	raw, err := os.ReadFile("../../controlplane/core/testdata/uuid-shaped-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct{ Refused, Accepted []string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, name := range cases.Refused {
		if _, err := conn.Exec(`INSERT INTO ai_models (id, account_id, name) VALUES (gen_random_uuid(), $1, $2)`, namesAccount, name); err == nil || !strings.Contains(err.Error(), "ai_models_name_not_uuid") {
			t.Errorf("%q: %v, want ai_models_name_not_uuid", name, err)
		}
	}
	for _, name := range cases.Accepted {
		if _, err := conn.Exec(`INSERT INTO ai_models (id, account_id, name) VALUES (gen_random_uuid(), $1, $2)`, namesAccount, name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}
