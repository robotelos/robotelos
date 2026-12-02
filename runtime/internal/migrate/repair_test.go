// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"strings"
	"testing"
)

func repairFixture() []Migration {
	return []Migration{
		{Version: "20261113120000", Name: "20261113120000_a.sql", Checksum: "aaa"},
		{Version: "20261113120100", Name: "20261113120100_b.sql", Checksum: "bbb"},
		{Version: "20261113120200", Name: "20261113120200_c.sql", Checksum: "ccc"},
	}
}

func TestParseRepairStatus(t *testing.T) {
	if s, err := ParseRepairStatus("applied"); err != nil || s != RepairApplied {
		t.Fatalf("applied: %v %v", s, err)
	}
	if s, err := ParseRepairStatus("reverted"); err != nil || s != RepairReverted {
		t.Fatalf("reverted: %v %v", s, err)
	}
	if _, err := ParseRepairStatus("pending"); err == nil {
		t.Fatal("only applied and reverted are repair statuses")
	}
}

func TestRepairMarksAPendingFileAsAppliedWithItsOwnChecksum(t *testing.T) {
	ms := repairFixture()
	r := Compare(ms, map[string]string{"20261113120000": "aaa"})
	act, err := PlanRepair(r, "20261113120100", RepairApplied)
	if err != nil {
		t.Fatal(err)
	}
	if act.Insert == nil || act.Insert.Version != "20261113120100" || act.Insert.Checksum != "bbb" || act.Delete != "" {
		t.Fatalf("action: %+v", act)
	}
}

func TestRepairNeverRewritesTheChecksumOfAChangedFile(t *testing.T) {
	ms := repairFixture()
	r := Compare(ms, map[string]string{"20261113120000": "edited-after-applying"})
	act, err := PlanRepair(r, "20261113120000", RepairApplied)
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("a changed applied file must be refused with an explanation: %v", err)
	}
	if act.Insert != nil || act.Delete != "" {
		t.Fatalf("a refused repair must change nothing: %+v", act)
	}
	// Forgetting the record of a changed file would run the edited SQL again, unreviewed.
	if _, err := PlanRepair(r, "20261113120000", RepairReverted); err == nil {
		t.Fatal("a changed file cannot be forgotten either: that would run the edited SQL again")
	}
}

func TestRepairAppliedRefusesWhatIsAlreadyApplied(t *testing.T) {
	ms := repairFixture()
	r := Compare(ms, map[string]string{"20261113120000": "aaa"})
	if _, err := PlanRepair(r, "20261113120000", RepairApplied); err == nil {
		t.Fatal("an applied migration needs no repair")
	}
}

func TestRepairRevertedForgetsARecord(t *testing.T) {
	ms := repairFixture()
	r := Compare(ms, map[string]string{"20261113120000": "aaa", "20990101000000": "zzz"})
	act, err := PlanRepair(r, "20261113120000", RepairReverted)
	if err != nil || act.Delete != "20261113120000" {
		t.Fatalf("applied record: %+v %v", act, err)
	}
	act, err = PlanRepair(r, "20990101000000", RepairReverted)
	if err != nil || act.Delete != "20990101000000" {
		t.Fatalf("recorded version without a file must be forgettable: %+v %v", act, err)
	}
}

func TestRepairRevertedRefusesAVersionThatWasNeverRecorded(t *testing.T) {
	ms := repairFixture()
	r := Compare(ms, map[string]string{})
	if _, err := PlanRepair(r, "20261113120100", RepairReverted); err == nil {
		t.Fatal("a pending migration has no record to forget")
	}
}

func TestRepairRefusesAnUnknownVersion(t *testing.T) {
	r := Compare(repairFixture(), map[string]string{})
	if _, err := PlanRepair(r, "20000101000000", RepairApplied); err == nil {
		t.Fatal("a version without a file cannot be marked applied")
	}
}

// A record whose file is gone (an orphan) can be forgotten, and only such a record: a version that was never
// recorded has nothing to forget, and a repair with a status nobody defined does nothing.
func TestRepairRevertedForgetsAnOrphanedRecordAndRefusesAnUnknownStatus(t *testing.T) {
	r := Compare(repairFixture(), map[string]string{"20260101000000": "zzz"})
	act, err := PlanRepair(r, "20260101000000", RepairReverted)
	if err != nil || act.Delete != "20260101000000" || act.Insert != nil {
		t.Fatalf("an orphaned record: %+v, %v, want it forgotten", act, err)
	}
	if _, err := PlanRepair(r, "20270101000000", RepairReverted); err == nil || !strings.Contains(err.Error(), "no record") {
		t.Fatalf("a version never recorded and with no file: err = %v", err)
	}
	if _, err := PlanRepair(r, "20261113120000", RepairStatus("sideways")); err == nil || !strings.Contains(err.Error(), "unknown repair status") {
		t.Fatalf("an unknown status: err = %v", err)
	}
}
