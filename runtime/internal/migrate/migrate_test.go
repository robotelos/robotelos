// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDirOrdersChecksAndMarksOnline(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "20261113120100_second.sql", "SELECT 2;")
	write(t, dir, "20261113120000_first.sql", "SELECT 1;")
	write(t, dir, "20261113120200_index.sql", "-- robotelos:online\nCREATE INDEX CONCURRENTLY IF NOT EXISTS i ON t (c);")
	ms, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 || ms[0].Version != "20261113120000" || ms[1].Version != "20261113120100" || ms[2].Version != "20261113120200" {
		t.Fatalf("order: %+v", ms)
	}
	if ms[0].Online || !ms[2].Online {
		t.Fatalf("online marker: %+v", ms)
	}
	if ms[0].Checksum == ms[1].Checksum || len(ms[0].Checksum) != 64 {
		t.Fatalf("checksums: %q %q", ms[0].Checksum, ms[1].Checksum)
	}
}

func TestLoadDirRejectsBadNamesAndDuplicates(t *testing.T) {
	bad := t.TempDir()
	write(t, bad, "create_table.sql", "SELECT 1;")
	if _, err := LoadDir(bad); err == nil || !strings.Contains(err.Error(), "20261113120000_what_it_does.sql") {
		t.Fatalf("a file without a version prefix must be refused: %v", err)
	}
	short := t.TempDir()
	write(t, short, "0001_old_style.sql", "SELECT 1;")
	if _, err := LoadDir(short); err == nil {
		t.Fatal("a NNNN_ prefix is not a timestamp and must be refused")
	}
	dup := t.TempDir()
	write(t, dup, "20261113120000_a.sql", "SELECT 1;")
	write(t, dup, "20261113120000_b.sql", "SELECT 2;")
	if _, err := LoadDir(dup); err == nil || !strings.Contains(err.Error(), "share the version") {
		t.Fatalf("two files with one version must be refused: %v", err)
	}
	if _, err := LoadDir(t.TempDir()); err == nil {
		t.Fatal("an empty directory must be an error")
	}
}
