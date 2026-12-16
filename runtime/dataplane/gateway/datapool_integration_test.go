//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// The schema check runs as the roles that use the data database. The marks table grants admission and the engine
// nothing, so the check must find it without reading information_schema, which hides a table a role has no right on.
func TestCheckDataSchemaAcceptsAMigratedDataDatabaseForEveryRole(t *testing.T) {
	data := platformtest.NewDataDB(t)
	for name, q := range map[string]rowQuerier{"admission": poolQuerier{data.App}, "engine": poolQuerier{data.Engine}, "writer": poolQuerier{data.Writer}} {
		if err := checkDataSchema(t.Context(), q); err != nil {
			t.Errorf("%s: a migrated data database is refused: %v", name, err)
		}
	}
}

// A data database migrated before the effective revision (ADR 0049) is refused, by name.
func TestCheckDataSchemaRefusesADataDatabaseWithoutTheEffectiveRevision(t *testing.T) {
	src := platformtest.DataMigrationsDir(t)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") || e.Name() >= "20261215" {
			continue
		}
		text, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	data := platformtest.NewDataDBIn(t, dir)
	err = checkDataSchema(t.Context(), poolQuerier{data.App})
	if err == nil {
		t.Fatal("a data database without the effective revision must be refused")
	}
	for _, name := range []string{"effective_revisions", "effective_revision_marks", "serving_releases.effective_revision", "conversation_releases.effective_revision"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the refusal does not name %s: %v", name, err)
		}
	}
}
