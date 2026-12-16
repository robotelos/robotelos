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
