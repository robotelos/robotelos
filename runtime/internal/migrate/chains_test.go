// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/robotelos/robotelos/internal/repo"
)

func put(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("SELECT 1;"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func versions(ms []Migration) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Version)
	}
	return strings.Join(out, ",")
}

func TestSeveralChainsAreOneOrderedListAndAVersionBelongsToOneChain(t *testing.T) {
	root := t.TempDir()
	engine, control := filepath.Join(root, "migrations"), filepath.Join(root, "control", "migrations")
	put(t, engine, "20261113120000_engine_a.sql")
	put(t, engine, "20261114120000_engine_b.sql")
	put(t, control, "20261113130000_control_a.sql")

	got, err := LoadDirs(engine, control)
	if err != nil || versions(got) != "20261113120000,20261113130000,20261114120000" {
		t.Fatalf("LoadDirs = %s, %v: want the three files by version, whatever their chain", versions(got), err)
	}
	// One chain alone is the chain alone.
	if only, err := LoadDirs(engine); err != nil || len(only) != 2 {
		t.Fatalf("LoadDirs(engine) = %d, %v", len(only), err)
	}
	// A version in both chains would make two migrations one.
	put(t, control, "20261113120000_control_dup.sql")
	if _, err := LoadDirs(engine, control); err == nil || !strings.Contains(err.Error(), "share the version") {
		t.Fatalf("a version in two chains: err = %v", err)
	}
	if _, err := LoadDirs(engine, filepath.Join(root, "missing")); err == nil {
		t.Fatal("a missing chain was accepted")
	}
}

func TestAnInstanceIsTheEngineChainAndTheControlChainBesideIt(t *testing.T) {
	root := t.TempDir()
	engine := filepath.Join(root, "migrations")
	put(t, engine, "20261113120000_engine_a.sql")
	if got, err := LoadInstance(engine); err != nil || len(got) != 1 {
		t.Fatalf("with no control chain beside it the engine chain is the instance: %d, %v", len(got), err)
	}
	put(t, filepath.Join(root, "control", "migrations"), "20261113130000_control_a.sql")
	if got, err := LoadInstance(engine); err != nil || versions(got) != "20261113120000,20261113130000" {
		t.Fatalf("LoadInstance = %s, %v", versions(got), err)
	}
	// Naming the control chain itself loads only it: there is no control chain beside that one.
	if got, err := LoadInstance(filepath.Join(root, "control", "migrations")); err != nil || len(got) != 1 {
		t.Fatalf("the control chain alone = %d, %v", len(got), err)
	}
}

func TestAnEmbeddedInstanceIsReadTheSameWay(t *testing.T) {
	fsys := fstest.MapFS{
		"migrations/20261113120000_engine_a.sql":          {Data: []byte("SELECT 1;")},
		"control/migrations/20261113130000_control_a.sql": {Data: []byte("SELECT 2;")},
	}
	got, err := LoadInstanceFS(fsys, "migrations")
	if err != nil || versions(got) != "20261113120000,20261113130000" {
		t.Fatalf("LoadInstanceFS = %s, %v", versions(got), err)
	}
	engineOnly := fstest.MapFS{"migrations/20261113120000_engine_a.sql": {Data: []byte("SELECT 1;")}}
	if got, err := LoadInstanceFS(engineOnly, "migrations"); err != nil || len(got) != 1 {
		t.Fatalf("an embedded engine chain alone = %d, %v", len(got), err)
	}
	if _, err := LoadInstanceFS(fstest.MapFS{}, "migrations"); err == nil {
		t.Fatal("an empty file system has no engine chain")
	}
	dup := fstest.MapFS{
		"migrations/20261113120000_a.sql":         {Data: []byte("SELECT 1;")},
		"control/migrations/20261113120000_b.sql": {Data: []byte("SELECT 2;")},
	}
	if _, err := LoadInstanceFS(dup, "migrations"); err == nil || !strings.Contains(err.Error(), "share the version") {
		t.Fatalf("a version in both embedded chains: err = %v", err)
	}
}

// An online migration (CREATE INDEX CONCURRENTLY) cannot run inside a transaction, so a dry run refuses it
// before it touches the database.
func TestADryRunRefusesAnOnlineMigrationBeforeItConnects(t *testing.T) {
	err := DryRun(t.Context(), nil, []Migration{{Name: "20261113120000_index.sql", Online: true}})
	if err == nil || !strings.Contains(err.Error(), "online migration") {
		t.Fatalf("err = %v, want a refusal that names the online migration", err)
	}
}

func TestCreateFailsWhenTheChainDirectoryDoesNotExist(t *testing.T) {
	if _, err := Create(filepath.Join(t.TempDir(), "missing"), "add_table", time.Now()); err == nil {
		t.Fatal("a migration was created in a directory that does not exist")
	}
}

// The engine and the control chains are applied together on an installation with one database, in version order, so
// a version can exist in only one of them. A branch that adds a migration to one chain while another adds the same
// timestamp to the other fails here, not when the first database is built.
func TestTheChainsOfTheRepositoryShareNoVersion(t *testing.T) {
	all, err := LoadInstance(repo.Path(t, "db", "migrations"))
	if err != nil {
		t.Fatalf("the engine and control chains of the repository cannot be merged: %v", err)
	}
	engine, err := LoadDir(repo.Path(t, "db", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	control, err := LoadDir(repo.Path(t, "db", "control", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(engine)+len(control) {
		t.Fatalf("%d merged migrations for %d engine and %d control", len(all), len(engine), len(control))
	}
}

func TestCheckNameAcceptsOnlyLowercaseWordsJoinedBySingleUnderscores(t *testing.T) {
	for _, name := range []string{"create_employees", "a", "add_2_columns"} {
		if err := CheckName(name); err != nil {
			t.Errorf("CheckName(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{"", "Bad", "a b", "a-b", "a__b", "_a", "a_"} {
		if err := CheckName(name); err == nil || !strings.Contains(err.Error(), "migration name") {
			t.Errorf("CheckName(%q) = %v, want a refusal that names the rule", name, err)
		}
	}
	if _, err := Create(t.TempDir(), "Bad", time.Now()); err == nil {
		t.Error("Create accepted a name that CheckName refuses")
	}
}
