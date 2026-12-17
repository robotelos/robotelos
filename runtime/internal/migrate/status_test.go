// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCompareClassifiesPendingAppliedChangedAndOrphans(t *testing.T) {
	ms := []Migration{
		{Version: "20261113120000", Name: "a.sql", Checksum: "aaa"},
		{Version: "20261113120100", Name: "b.sql", Checksum: "bbb"},
		{Version: "20261113120200", Name: "c.sql", Checksum: "ccc"},
	}
	applied := map[string]string{
		"20261113120000": "aaa",   // applied, unchanged
		"20261113120100": "old",   // applied, file edited since
		"20990101000000": "ghost", // recorded but no file
	}
	r := Compare(ms, applied)
	want := []State{StateApplied, StateChanged, StatePending}
	for i, e := range r.Entries {
		if e.State != want[i] {
			t.Fatalf("entry %d (%s): state %s, want %s", i, e.Name, e.State, want[i])
		}
	}
	if len(r.Orphans) != 1 || r.Orphans[0] != "20990101000000" {
		t.Fatalf("orphans: %v", r.Orphans)
	}
	// Recorded keeps every recorded version with its checksum, also the orphans: two chains can share a version.
	if len(r.Recorded) != 3 || r.Recorded["20990101000000"] != "ghost" || r.Recorded["20261113120100"] != "old" {
		t.Fatalf("recorded: %v", r.Recorded)
	}
}

func TestCompareWithNothingApplied(t *testing.T) {
	r := Compare([]Migration{{Version: "20261113120000", Checksum: "x"}}, map[string]string{})
	if r.Entries[0].State != StatePending || len(r.Orphans) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestCreateWritesTimestampedEmptyFileAndNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 13, 12, 34, 56, 0, time.UTC)
	path, err := Create(dir, "add_department_column", now)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "20261113123456_add_department_column.sql" {
		t.Fatalf("file name: %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(raw), "-- ") {
		t.Fatalf("contents: %q (%v)", raw, err)
	}
	if _, err := Create(dir, "add_department_column", now); err == nil {
		t.Fatal("a second file with the same name and second must not overwrite the first")
	}
	if _, err := LoadDir(dir); err != nil {
		t.Fatalf("created file must load: %v", err)
	}
}

func TestCreateUsesUTC(t *testing.T) {
	dir := t.TempDir()
	local := time.Date(2026, 11, 13, 13, 0, 0, 0, time.FixedZone("CET", 3600))
	path, err := Create(dir, "x", local)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "20261113120000_x.sql" {
		t.Fatalf("want the UTC time in the name: %s", path)
	}
}
