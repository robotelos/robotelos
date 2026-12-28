// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package migrate_test

import (
	"context"
	"testing"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const renameMigration = "20261118210000"

// A control database migrated before the rollout tables were renamed keeps its rows, grants and
// triggers under the new names, and nothing keeps the old ones.
func TestTheRolloutTablesAreRenamedInPlaceOnAnExistingDatabase(t *testing.T) {
	ctx := context.Background()
	all, err := migrate.LoadInstanceFS(db.Migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	var before, rename []migrate.Migration
	for _, m := range all {
		if m.Version < renameMigration {
			before = append(before, m)
		} else if m.Version == renameMigration {
			rename = append(rename, m)
		}
	}
	if len(rename) != 1 {
		t.Fatalf("want the rename migration %s, found %d", renameMigration, len(rename))
	}
	conn := pgtest.OpenDB(t, pgtest.EmptySchema(t, pgtest.BaseURL(t)), 2)
	if err := migrate.Apply(ctx, conn, before); err != nil {
		t.Fatalf("migrate to the old names: %v", err)
	}
	for _, old := range []string{"active_agent_versions", "deployments", "agent_deployment_status"} {
		if !tableExists(t, conn, old) {
			t.Fatalf("setup: %s must exist before the rename", old)
		}
	}
	if err := migrate.Apply(ctx, conn, append(before, rename...)); err != nil {
		t.Fatalf("rename: %v", err)
	}
	for _, name := range []string{"agent_rollouts", "agent_rollout_revisions", "agent_rollout_observations"} {
		if !tableExists(t, conn, name) {
			t.Errorf("%s must exist after the rename", name)
		}
	}
	var leftovers int
	if err := conn.QueryRow(`
		SELECT (SELECT count(*) FROM pg_class WHERE relnamespace = current_schema()::regnamespace
		          AND (relname LIKE '%active_agent_versions%' OR relname LIKE '%agent_deployment_status%' OR relname ~ '(^|_)deployments(_|$)'))
		     + (SELECT count(*) FROM pg_constraint WHERE connamespace = current_schema()::regnamespace
		          AND (conname LIKE '%active_agent_versions%' OR conname LIKE '%agent_deployment_status%' OR conname ~ '(^|_)deployments(_|$)'))
		     + (SELECT count(*) FROM pg_proc WHERE pronamespace = current_schema()::regnamespace AND proname LIKE '%active_agent_versions%')
		     + (SELECT count(*) FROM pg_trigger WHERE NOT tgisinternal AND tgname LIKE '%active_agent_versions%')`).Scan(&leftovers); err != nil {
		t.Fatal(err)
	}
	if leftovers != 0 {
		t.Errorf("%d objects still carry an old table name", leftovers)
	}
	var guarded bool
	if err := conn.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid = 'agent_rollouts'::regclass AND tgname = 'agent_rollouts_guard')`).Scan(&guarded); err != nil || !guarded {
		t.Errorf("the guard trigger must follow the table: %v %v", guarded, err)
	}
}
