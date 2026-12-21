// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The control migration that refuses runtime pool names shaped like a UUID (#478).
const poolNamesNotUUIDMigration = "20261214095355"

func poolNamesOf(t *testing.T, conn *sql.DB) string {
	t.Helper()
	var s string
	if err := conn.QueryRow(`SELECT coalesce(string_agg(id || '/' || name || '/' || state, ',' ORDER BY id), '') FROM runtime_pool_intents`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func insertPool(t *testing.T, conn *sql.DB, id, fleet, name, state string) {
	t.Helper()
	mustExec(t, conn, `INSERT INTO runtime_pool_intents (id, fleet_id, name, profile, digest, state) VALUES ($1, $2, $3, '{"image":"x"}', 'd', $4)`, id, fleet, name, state)
}

// Pools named like an id, also one already marked for deletion, stop the migration: the error lists each of them
// (fleet, name, id, state) and says how to rename them, no row changes, and no constraint is added.
func TestThePoolNotUUIDMigrationStopsOnUUIDShapedPoolNamesAndListsThem(t *testing.T) {
	ctx := context.Background()
	before, it := controlChainAround(t, poolNamesNotUUIDMigration)
	conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
	if err := migrate.Apply(ctx, conn, before); err != nil {
		t.Fatalf("migrate to the pool names before #478: %v", err)
	}
	const (
		fleet    = "00000000-0000-0000-0000-000000047801"
		active   = "00000000-0000-0000-0000-000000047802"
		deleting = "00000000-0000-0000-0000-000000047803"
		clean    = "00000000-0000-0000-0000-000000047804"
		near     = "00000000-0000-0000-0000-000000047805"
	)
	mustExec(t, conn, `INSERT INTO fleets (id, name, fleet_class) VALUES ($1, 'pool-names', 'nonprod')`, fleet)
	shaped := map[string]string{active: "aaaaaaaa-0000-0000-0000-000000000001", deleting: "AAAAAAAA-0000-0000-0000-000000000002"}
	insertPool(t, conn, active, fleet, shaped[active], "ACTIVE")
	insertPool(t, conn, deleting, fleet, shaped[deleting], "DELETING")
	insertPool(t, conn, clean, fleet, "shared", "ACTIVE")
	insertPool(t, conn, near, fleet, "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9", "ACTIVE")
	rowsBefore := poolNamesOf(t, conn)

	err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), it))
	if err == nil {
		t.Fatal("the migration must stop on pool names shaped like an id")
	}
	msg := err.Error()
	for _, want := range []string{"must not look like an id", fleet, "pool-names", "ACTIVE", "DELETING", "pool delete"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the error must name %q: %s", want, msg)
		}
	}
	for id, name := range shaped {
		if !strings.Contains(msg, id) || !strings.Contains(msg, name) {
			t.Errorf("the error must list the pool %s named %s: %s", id, name, msg)
		}
	}
	for _, id := range []string{clean, near} {
		if strings.Contains(msg, id) {
			t.Errorf("the error must not list the pool %s, whose name is no id: %s", id, msg)
		}
	}
	if got := poolNamesOf(t, conn); got != rowsBefore {
		t.Errorf("no row may change:\nbefore %s\nafter  %s", rowsBefore, got)
	}
	if constraintExists(t, conn, "runtime_pool_intents_name_not_uuid") {
		t.Error("the constraint runtime_pool_intents_name_not_uuid must not exist after the migration stopped")
	}
}

// On clean data the migration adds the constraint validated and can run again; the constraint then refuses a pool
// named like an id and keeps a name one hex digit short of one.
func TestThePoolNotUUIDMigrationAddsAValidatedConstraint(t *testing.T) {
	ctx := context.Background()
	before, it := controlChainAround(t, poolNamesNotUUIDMigration)
	conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
	if err := migrate.Apply(ctx, conn, before); err != nil {
		t.Fatalf("migrate to the pool names before #478: %v", err)
	}
	const fleet = "00000000-0000-0000-0000-000000047811"
	mustExec(t, conn, `INSERT INTO fleets (id, name, fleet_class) VALUES ($1, 'pool-names', 'nonprod')`, fleet)
	insertPool(t, conn, "00000000-0000-0000-0000-000000047812", fleet, "shared", "ACTIVE")
	if err := migrate.Apply(ctx, conn, append(append([]migrate.Migration{}, before...), it)); err != nil {
		t.Fatalf("the migration must pass on clean data: %v", err)
	}
	if _, err := conn.ExecContext(ctx, it.SQL); err != nil {
		t.Fatalf("run %s again: %v", it.Name, err)
	}
	if !constraintExists(t, conn, "runtime_pool_intents_name_not_uuid") {
		t.Fatal("the constraint runtime_pool_intents_name_not_uuid must exist and be validated")
	}
	_, err := conn.ExecContext(ctx, `INSERT INTO runtime_pool_intents (fleet_id, name, profile, digest) VALUES ($1, '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b', '{}', 'd')`, fleet)
	if err == nil || !strings.Contains(err.Error(), "runtime_pool_intents_name_not_uuid") {
		t.Errorf("a pool named like an id: %v, want runtime_pool_intents_name_not_uuid", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO runtime_pool_intents (fleet_id, name, profile, digest) VALUES ($1, '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9', '{}', 'd')`, fleet); err != nil {
		t.Errorf("a pool name one hex digit short of an id: %v", err)
	}
}
