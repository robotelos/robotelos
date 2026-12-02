//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

func TestRotatingTheEpochChangesItAndWakesEveryFleetAndNeedsConfirmation(t *testing.T) {
	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), "../../../db/migrations")
	db := pgtest.OpenDB(t, schema.Admin, 2)
	var before string
	if err := db.QueryRow(`SELECT epoch::text FROM control_epoch`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	getenv := func(k string) string {
		if k == "ROBOTELOS_DATABASE_URL" {
			return schema.Admin
		}
		return ""
	}
	var out, errOut bytes.Buffer
	if err := run(context.Background(), []string{"db", "rotate-epoch"}, &out, &errOut, getenv); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("without --yes: err = %v, want a refusal that names --yes", err)
	}
	if err := run(context.Background(), []string{"db", "rotate-epoch", "--yes"}, &out, &errOut, func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DATABASE_URL") {
		t.Fatalf("without a database: err = %v", err)
	}
	var unchanged string
	_ = db.QueryRow(`SELECT epoch::text FROM control_epoch`).Scan(&unchanged)
	if unchanged != before {
		t.Fatal("a refused command rotated the epoch")
	}

	// A fleet with a revision: rotation advances it.
	if _, err := db.Exec(`INSERT INTO fleets (id, name, fleet_class) VALUES ('70000000-0000-0000-0000-0000000000f1', 'f', 'nonprod')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO fleet_revisions (fleet_id, revision) VALUES ('70000000-0000-0000-0000-0000000000f1', 4)`); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"db", "rotate-epoch", "--yes"}, &out, &errOut, getenv); err != nil {
		t.Fatal(err)
	}
	var after string
	var revision int64
	_ = db.QueryRow(`SELECT epoch::text FROM control_epoch`).Scan(&after)
	_ = db.QueryRow(`SELECT revision FROM fleet_revisions`).Scan(&revision)
	if after == before || revision != 5 || !strings.Contains(out.String(), after) {
		t.Fatalf("epoch %s -> %s, revision %d, output %q: want a new epoch, revision 5, and the epoch printed", before, after, revision, out.String())
	}
}
