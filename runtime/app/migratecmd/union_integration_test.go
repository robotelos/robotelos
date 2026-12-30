//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/internal/repo"
)

// stateRe finds a migration that is pending or changed in the text of status.
var stateRe = regexp.MustCompile(`(?m) (pending|changed)$`)

// unionCount is the number of files of the engine chain and the data chain together.
func unionCount(t *testing.T) int {
	t.Helper()
	engine, _ := resolveChain(db.Migrations, "engine", "")
	data, _ := resolveChain(db.Migrations, "data", "")
	return len(engine) + len(data)
}

func wantRefusedNamingTheSharedVersions(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s was accepted on a database with the engine chain and the data chain", what)
	}
	for _, v := range sharedVersions {
		if !strings.Contains(err.Error(), v) {
			t.Fatalf("%s: the refusal does not name the colliding version %s: %v", what, v, err)
		}
	}
}

func TestTheEngineChainAndTheDataChainShareOneDatabaseInEitherOrder(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, order := range [][]string{{"engine", "data"}, {"data", "engine"}} {
		vars := dbVars(t)
		for _, c := range order {
			if out, err := runErr(t, vars, "up", c); err != nil || !strings.Contains(out, "applied") {
				t.Fatalf("order %v: up %s = %q, %v", order, c, out, err)
			}
		}
		if n := ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"]); n != unionCount(t) {
			t.Fatalf("order %v: ledger holds %d versions, want %d (engine and data)", order, n, unionCount(t))
		}
		// Run twice: nothing changes.
		for _, c := range order {
			if out, err := runErr(t, vars, "up", c); err != nil || !strings.Contains(out, "up to date") {
				t.Fatalf("order %v: second up %s = %q, %v", order, c, out, err)
			}
		}
		if n := ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"]); n != unionCount(t) {
			t.Fatalf("order %v: the second run changed the ledger to %d versions", order, n)
		}
		// status of each chain works and shows nothing pending.
		for _, c := range order {
			if out, err := runErr(t, vars, "status", c); err != nil || stateRe.MatchString(out) {
				t.Fatalf("order %v: status %s = %q, %v", order, c, out, err)
			}
		}
	}
}

func TestTheControlChainIsRefusedOnTheSharedDataDatabaseByEveryLedgerCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	vars := dbVars(t)
	for _, c := range []string{"engine", "data"} {
		if _, err := runErr(t, vars, "up", c); err != nil {
			t.Fatal(err)
		}
	}
	before := ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"])
	_, err := runErr(t, vars)
	wantRefusedNamingTheSharedVersions(t, "up without a chain", err)
	_, err = runErr(t, vars, "up", "--dry-run")
	wantRefusedNamingTheSharedVersions(t, "up --dry-run", err)
	_, err = runErr(t, vars, "up", "control")
	wantRefusedNamingTheSharedVersions(t, "up control", err)
	_, err = runErr(t, vars, "status")
	wantRefusedNamingTheSharedVersions(t, "status without a chain", err)
	// Without a chain, repair would forget a data version as if it were an orphan of engine and control.
	_, err = runErr(t, vars, "repair", "--status", "reverted", "--yes", "20261118090000")
	wantRefusedNamingTheSharedVersions(t, "repair without a chain", err)
	if after := ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"]); after != before {
		t.Fatalf("a refused command changed the ledger from %d to %d versions", before, after)
	}
	// repair of each own chain still works.
	const v = "20261118090000"
	if out, err := runErr(t, vars, "repair", "data", "--status", "reverted", "--yes", v); err != nil || !strings.Contains(out, "forgot") {
		t.Fatalf("repair data = %q, %v", out, err)
	}
	if out, err := runErr(t, vars, "repair", "data", "--status", "applied", "--yes", v); err != nil || !strings.Contains(out, "recorded") {
		t.Fatalf("repair data applied = %q, %v", out, err)
	}
}

func TestTheChartsDiskListsMigrateTheSharedDataDatabaseInEitherOrder(t *testing.T) {
	t.Chdir(t.TempDir())
	app, data := repo.Path(t, "db", "migrations"), repo.Path(t, "db", "data", "migrations")
	union := app + string(os.PathListSeparator) + data
	// The fleet agent's data list first, then the gateway's union, and the reverse.
	for _, order := range [][]string{{data, union}, {union, data}} {
		vars := dbVars(t)
		for _, dir := range order {
			vars["ROBOTELOS_MIGRATIONS_DIR"] = dir
			if _, err := runErr(t, vars); err != nil {
				t.Fatalf("up with %s: %v", filepath.Base(dir), err)
			}
		}
		if n := ledgerCount(t, vars["ROBOTELOS_DATABASE_URL"]); n != unionCount(t) {
			t.Fatalf("ledger holds %d versions, want %d", n, unionCount(t))
		}
	}
}

func TestRotateParticipationEpochWorksOnTheSharedDataDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	vars := dbVars(t)
	for _, c := range []string{"data", "engine"} {
		if _, err := runErr(t, vars, "up", c); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := runErr(t, vars, "rotate-participation-epoch", "--yes"); err != nil || !rotatedRe.MatchString(out) {
		t.Fatalf("rotate-participation-epoch = %q, %v", out, err)
	}
}
