// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// The schema was rewritten once, on 2026-12-02, with the owner's approval (db/AGENTS.md), so that
// a fresh install runs no cluster-wide role rename. These tests keep the chains on the current
// names and the rename migrations out of them.
func migrationDirs(tb testing.TB) []string {
	tb.Helper()
	return []string{repo.Path(tb, "db", "migrations"), repo.Path(tb, "db", "control", "migrations"), repo.Path(tb, "db", "data", "migrations")}
}

var (
	createRole = regexp.MustCompile(`(?i)\bCREATE\s+ROLE\s+"?([A-Za-z0-9_]+)`)
	renameRole = regexp.MustCompile(`(?i)\bALTER\s+ROLE\b[^;]*\bRENAME\s+TO\b`)
	// A version table: any identifier that ends in schema_migrations.
	versionTable = regexp.MustCompile(`[A-Za-z0-9_]*schema_migrations`)
)

// Roles are cluster-wide. A role a migration creates under another prefix would be shared with, and
// confusable with, the roles of other products on the same server.
func TestEveryMigrationRoleCarriesTheProductPrefix(t *testing.T) {
	checked, roles := 0, 0
	for _, dir := range migrationDirs(t) {
		files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			body, err := os.ReadFile(f) //nolint:gosec // a fixed path in the repository
			if err != nil {
				t.Fatal(err)
			}
			checked++
			for i, line := range strings.Split(string(body), "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "--") {
					continue // a comment may show a login role a deployment creates
				}
				for _, m := range createRole.FindAllStringSubmatch(line, -1) {
					roles++
					if !strings.HasPrefix(m[1], "robotelos_") {
						t.Errorf("%s:%d creates the role %s, which lacks the prefix robotelos_", f, i+1, m[1])
					}
				}
			}
		}
	}
	if checked < 80 {
		t.Fatalf("checked only %d migration files; is the path wrong?", checked)
	}
	if roles < 5 {
		t.Fatalf("found only %d CREATE ROLE statements; does the pattern still match?", roles)
	}
}

func TestNoMigrationRenamesRolesAtRunTime(t *testing.T) {
	for _, dir := range migrationDirs(t) {
		files, err := filepath.Glob(filepath.Join(dir, "*_robotelos_identity.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			t.Errorf("%s renames cluster-wide roles at run time and races with the other chain; the baseline names them right", f)
		}
		all, err := filepath.Glob(filepath.Join(dir, "*.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range all {
			body, err := os.ReadFile(f) //nolint:gosec // a fixed path in the repository
			if err != nil {
				t.Fatal(err)
			}
			if renameRole.Match(body) {
				t.Errorf("%s renames a role; a rename of cluster-wide roles races with the other chain", f)
			}
		}
	}
}

// With a clean baseline no database holds a version table under another name, so the runner keeps no fallback for it.
func TestTheRunnerKnowsOnlyTheCurrentVersionTable(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		body, err := os.ReadFile(f) //nolint:gosec // a source file of this package
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range versionTable.FindAllString(string(body), -1) {
			seen++
			if name != "robotelos_schema_migrations" {
				t.Errorf("%s names the version table %q; remove the legacy version table fallback", f, name)
			}
		}
	}
	if seen == 0 {
		t.Fatal("the runner names no version table; does the pattern still match?")
	}
}
