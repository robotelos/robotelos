//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage_test

import (
	"os"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// The migration of robotelos/robotelos#764 counts the rows that exist when it adds the apply columns as applied (each was written
// only after the meter accepted it), and a second run marks no waiting row applied (db/AGENTS.md: every migration runs twice).
func TestTheApplyMigrationCountsExistingRowsAppliedAndARerunKeepsAWaitingRowWaiting(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	raw, err := os.ReadFile(repo.Path(t, "db", "control", "migrations", "20261218110000_usage_allowance_apply.sql"))
	if err != nil {
		t.Fatal(err)
	}
	migration := string(raw)
	ctx := f.s.Env.Ctx()
	// The schema as it was before the migration, with a row an older control plane wrote after the meter accepted it.
	f.s.Env.Exec(`ALTER TABLE usage_allowances DROP COLUMN apply_seq, DROP COLUMN applied_seq, DROP COLUMN refused_seq,
		DROP COLUMN claim_token, DROP COLUMN claim_until, DROP COLUMN next_attempt_at, DROP COLUMN attempts, DROP COLUMN last_error`)
	f.s.Env.Exec(`INSERT INTO usage_allowances (account_id, credits, version) VALUES ($1, 500, 3)`, f.tn.Account.ID)
	if _, err := f.s.Env.Admin.Exec(ctx, migration); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE account_id = $1 AND apply_seq = 1 AND applied_seq = 1`, f.tn.Account.ID); n != 1 {
		t.Fatal("a row that existed before the migration is not counted as applied")
	}
	// A save of this version leaves the row waiting; the rerun must not mark it applied.
	f.s.Env.Exec(`UPDATE usage_allowances SET apply_seq = apply_seq + 1 WHERE account_id = $1`, f.tn.Account.ID)
	if _, err := f.s.Env.Admin.Exec(ctx, migration); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE account_id = $1 AND apply_seq = 2 AND applied_seq = 1`, f.tn.Account.ID); n != 1 {
		t.Fatal("the second run of the migration changed a waiting row")
	}
	// A row created after the migration waits for the meter.
	other := f.s.NewTenant()
	f.s.Env.Exec(`INSERT INTO usage_allowances (account_id, credits) VALUES ($1, 10)`, other.Account.ID)
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE account_id = $1 AND applied_seq = 0`, other.Account.ID); n != 1 {
		t.Fatal("a new row is counted as applied")
	}
}
