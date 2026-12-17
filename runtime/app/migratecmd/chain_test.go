// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
)

func names(ms []migrate.Migration) map[string]bool {
	out := map[string]bool{}
	for _, m := range ms {
		out[m.Name] = true
	}
	return out
}

func TestUpDataFromAnEmptyWorkingDirectoryFindsTheEmbeddedDataChain(t *testing.T) {
	t.Chdir(t.TempDir())
	got, err := resolveChain(db.Migrations, "data", "")
	if err != nil {
		t.Fatalf("resolveChain(data) from an empty directory: %v", err)
	}
	if !names(got)["20261118090000_release_store.sql"] {
		t.Fatalf("the data chain lacks release_store: %v", names(got))
	}
	// The data chain is its own ledger: nothing of the engine or control chain is in it.
	disk, err := migrate.LoadDir(repo.Path(t, "db", "data", "migrations"))
	if err != nil || len(disk) != len(got) {
		t.Fatalf("embedded data chain has %d files, disk has %d (%v)", len(got), len(disk), err)
	}
}

func TestEachChainByNameIsOneChainAndNoNameIsEngineWithControl(t *testing.T) {
	t.Chdir(t.TempDir())
	engine, _ := resolveChain(db.Migrations, "engine", "")
	control, _ := resolveChain(db.Migrations, "control", "")
	data, _ := resolveChain(db.Migrations, "data", "")
	both, err := resolveChain(db.Migrations, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(engine) == 0 || len(control) == 0 || len(data) == 0 {
		t.Fatalf("an embedded chain is empty: %d %d %d", len(engine), len(control), len(data))
	}
	if len(both) != len(engine)+len(control) {
		t.Fatalf("no chain name = %d files, want engine %d + control %d", len(both), len(engine), len(control))
	}
	for _, m := range data {
		if names(both)[m.Name] {
			t.Fatalf("the default chain holds the data migration %s: it shares versions with the control chain", m.Name)
		}
	}
}

func TestAChainNameWithTheDirectoryVariableIsAnError(t *testing.T) {
	_, err := resolveChain(db.Migrations, "data", "/migrations/data")
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MIGRATIONS_DIR") {
		t.Fatalf("chain name plus variable: err = %v", err)
	}
}

func TestTheDirectoryVariableReadsFromDiskAsATodayPathList(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "app"), filepath.Join(root, "control")
	for dir, file := range map[string]string{a: "20261113120000_a.sql", b: "20261113130000_b.sql"} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte("SELECT 1;"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := resolveChain(db.Migrations, "", a+string(os.PathListSeparator)+b)
	if err != nil || len(got) != 2 {
		t.Fatalf("path list from disk = %d files, %v", len(got), err)
	}
	if _, err := resolveChain(db.Migrations, "", filepath.Join(root, "missing")); err == nil {
		t.Fatal("a missing directory was accepted")
	}
}

func TestAnUnknownChainNameIsRefused(t *testing.T) {
	if _, err := resolveChain(db.Migrations, "billing", ""); err == nil || !strings.Contains(err.Error(), "engine, control or data") {
		t.Fatalf("unknown chain: err = %v", err)
	}
}

// recordedLedger is what a ledger holds after the named embedded chains were applied: each file's version and checksum.
func recordedLedger(t *testing.T, chains ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, c := range chains {
		ms, err := resolveChain(db.Migrations, c, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			out[m.Version] = m.Checksum
		}
	}
	return out
}

// sharedVersions are the versions that both the control chain and the data chain use.
var sharedVersions = []string{"20261118190000", "20261118200000", "20261118210000", "20261118220000", "20261118230000"}

func TestTheEngineChainSharesALedgerWithTheDataChainButControlNeverDoes(t *testing.T) {
	t.Chdir(t.TempDir())
	cases := []struct {
		ledger []string // the chains applied before
		chain  string   // the chain of the command; "" is engine with control
		ok     bool
	}{
		// The shared data database: engine and data.
		{[]string{"engine", "data"}, "engine", true},
		{[]string{"engine", "data"}, "data", true},
		{[]string{"engine", "data"}, "", false},
		{[]string{"engine", "data"}, "control", false},
		// Data first, then the engine chain, and the reverse.
		{[]string{"data"}, "engine", true},
		{[]string{"engine"}, "data", true},
		// One installation with one database: engine and control.
		{[]string{"engine", "control"}, "", true},
		{[]string{"engine", "control"}, "engine", true},
		{[]string{"engine", "control"}, "data", false},
		{[]string{"data"}, "", false},
		{[]string{"data"}, "control", false},
		{[]string{"control"}, "data", false},
	}
	for _, c := range cases {
		own, err := resolveChain(db.Migrations, c.chain, "")
		if err != nil {
			t.Fatal(err)
		}
		report := migrate.Compare(own, recordedLedger(t, c.ledger...))
		err = refuseMixedLedger(db.Migrations, true, c.chain, report)
		if c.ok {
			if err != nil {
				t.Errorf("ledger %v, chain %q: refused: %v", c.ledger, c.chain, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("ledger %v, chain %q: accepted; control and data must never share a ledger", c.ledger, c.chain)
			continue
		}
		for _, v := range sharedVersions {
			if !strings.Contains(err.Error(), v) {
				t.Errorf("ledger %v, chain %q: the refusal does not name the colliding version %s: %v", c.ledger, c.chain, v, err)
			}
		}
	}
}

func TestAChangedFileNamesTheCommandsOfEachKindOfDatabase(t *testing.T) {
	own, _ := resolveChain(db.Migrations, "engine", "")
	ledger := recordedLedger(t, "engine")
	ledger[own[0].Version] = "edited"
	err := refuseMixedLedger(db.Migrations, false, "", migrate.Compare(own, ledger))
	if err == nil || !strings.Contains(err.Error(), `"up engine" and "up data"`) {
		t.Fatalf("changed file: err = %v; want the hint for the shared data database", err)
	}
}
