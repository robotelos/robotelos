// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const historyHeader = "id\tstate\torigin_path\tcreated_commit\tcurrent_path\tretired_commit\n"

func TestVerifyHistoricalIDsProtectsActiveAndRetiredIDs(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purpose\n---\n")
	index := filepath.Join(t.TempDir(), "history.tsv")
	active := historyHeader + "GOAL-1\tactive\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-purpose.md\t<none>\n"
	if err := os.WriteFile(index, []byte(active), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHistoricalIDs(root, index); err != nil {
		t.Fatalf("valid active ID history rejected: %v", err)
	}

	retired := historyHeader + "GOAL-1\tretired\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\t<none>\tabcdefabcdefabcdefabcdefabcdefabcdefabcd\n"
	if err := os.WriteFile(index, []byte(retired), 0o600); err != nil {
		t.Fatal(err)
	}
	err := VerifyHistoricalIDs(root, index)
	if err == nil || !strings.Contains(err.Error(), "retired ID GOAL-1 was reused") {
		t.Fatalf("reused retired ID error = %v", err)
	}
}

func TestVerifyHistoricalIDsIncludesRawSourceIDsAndRejectsCrossTreeDuplicates(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purpose\n---\n")
	writeFixture(t, filepath.Join(root, "raw", "sources", "SRC-001-record.md"), []byte("---\nid: SRC-001\ntype: source\ntitle: Source\n---\n"))
	index := filepath.Join(t.TempDir(), "history.tsv")
	contents := historyHeader +
		"GOAL-1\tactive\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-purpose.md\t<none>\n" +
		"SRC-001\tactive\traw/sources/SRC-001-record.md\t0123456789012345678901234567890123456789\traw/sources/SRC-001-record.md\t<none>\n"
	if err := os.WriteFile(index, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHistoricalIDs(root, index); err != nil {
		t.Fatalf("valid wiki and raw source IDs rejected: %v", err)
	}
	writeFixture(t, filepath.Join(root, "raw", "sources", "SRC-002-duplicate.md"), []byte("---\nid: GOAL-1\ntype: source\ntitle: Duplicate\n---\n"))
	if err := VerifyHistoricalIDs(root, index); err == nil || !strings.Contains(err.Error(), "duplicate current ID GOAL-1") {
		t.Fatalf("cross-tree duplicate error = %v", err)
	}
}

func TestVerifyHistoricalIDsRequiresEveryCurrentIDToBeRegistered(t *testing.T) {
	root := t.TempDir()
	useShippedMetamodel(t, root)
	writeModelFixture(t, root, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purpose\n---\n")
	writeFixture(t, filepath.Join(root, "raw", "sources", "SRC-001-record.md"), []byte("---\nid: SRC-001\ntype: source\ntitle: Source\n---\n"))
	index := filepath.Join(t.TempDir(), "history.tsv")
	active := historyHeader + "GOAL-1\tactive\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-purpose.md\t<none>\n"
	if err := os.WriteFile(index, []byte(active), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHistoricalIDs(root, index); err == nil || !strings.Contains(err.Error(), "current ID SRC-001 has no historical record") {
		t.Fatalf("unregistered current source ID error = %v", err)
	}
}

func TestVerifyHistoricalIDsAllowsOnlyLocallyAuthoredDraftsOutsideOriginIndex(t *testing.T) {
	root := t.TempDir()
	useShippedMetamodel(t, root)
	writeModelFixture(t, root, "wiki/goals/GOAL-001-purpose.md", "---\nid: GOAL-001\ntype: goal\ntitle: Purpose\nstatus: draft\nlocal-authoring: true\n---\n")
	index := filepath.Join(t.TempDir(), "history.tsv")
	retired := historyHeader + "GOAL-2\tretired\twiki/goals/GOAL-2-old.md\t0123456789012345678901234567890123456789\t<none>\tabcdefabcdefabcdefabcdefabcdefabcdefabcd\n"
	if err := os.WriteFile(index, []byte(retired), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHistoricalIDs(root, index); err != nil {
		t.Fatalf("locally authored draft rejected: %v", err)
	}
	writeModelFixture(t, root, "wiki/goals/GOAL-001-purpose.md", "---\nid: GOAL-001\ntype: goal\ntitle: Purpose\nstatus: accepted\nlocal-authoring: true\n---\n")
	if err := VerifyHistoricalIDs(root, index); err == nil || !strings.Contains(err.Error(), "only locally authored drafts may be unregistered") {
		t.Fatalf("promoted local page without historical entry error = %v", err)
	}
}

func TestVerifyHistoricalIDsRejectsUnregisteredLocalDraftWithWrongTypePrefix(t *testing.T) {
	root := t.TempDir()
	useShippedMetamodel(t, root)
	index := filepath.Join(t.TempDir(), "history.tsv")
	retired := historyHeader + "GOAL-2\tretired\twiki/goals/GOAL-2-old.md\t0123456789012345678901234567890123456789\t<none>\tabcdefabcdefabcdefabcdefabcdefabcdefabcd\n"
	if err := os.WriteFile(index, []byte(retired), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"FOO-001", "GOAL-000", "GOAL-0001", "GOAL-1000000"} {
		page := "---\nid: " + id + "\ntype: goal\ntitle: Purpose\nstatus: draft\nlocal-authoring: true\n---\n"
		writeModelFixture(t, root, "wiki/goals/"+id+"-purpose.md", page)
		if err := VerifyHistoricalIDs(root, index); err == nil || !strings.Contains(err.Error(), "does not match locally authored type") {
			t.Errorf("noncanonical local ID %s accepted: %v", id, err)
		}
		if err := os.Remove(filepath.Join(root, "wiki", "goals", id+"-purpose.md")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestVerifyHistoricalIDsRejectsSymlinkedRegistry(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purpose\nstatus: draft\n---\n")
	outside := filepath.Join(t.TempDir(), "history.tsv")
	active := historyHeader + "GOAL-1\tactive\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-purpose.md\t<none>\n"
	if err := os.WriteFile(outside, []byte(active), 0o600); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(t.TempDir(), "history-link.tsv")
	if err := os.Symlink(outside, index); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := VerifyHistoricalIDs(root, index); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked registry accepted: %v", err)
	}
}

func TestVerifyHistoricalIDsRequiresCurrentPathsAndRejectsDuplicateIDs(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1-renamed.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purpose\n---\n")
	index := filepath.Join(t.TempDir(), "history.tsv")
	active := historyHeader + "GOAL-1\tactive\twiki/goals/GOAL-1-old.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-old.md\t<none>\n"
	if err := os.WriteFile(index, []byte(active), 0o600); err != nil {
		t.Fatal(err)
	}
	err := VerifyHistoricalIDs(root, index)
	if err == nil || !strings.Contains(err.Error(), "current path changed") {
		t.Fatalf("renamed historical ID error = %v", err)
	}
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1-duplicate.md", "---\nid: GOAL-1\ntype: functional-requirement\ntitle: Duplicate\n---\n")
	err = VerifyHistoricalIDs(root, index)
	if err == nil || !strings.Contains(err.Error(), "duplicate current ID GOAL-1") {
		t.Fatalf("duplicate ID error = %v", err)
	}
}

func TestVerifyHistoricalIDsRejectsSymlinkedAncestors(t *testing.T) {
	repository := t.TempDir()
	outside := t.TempDir()
	writeModelFixture(t, outside, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purpose\n---\n")
	if err := os.MkdirAll(filepath.Join(repository, "architecture"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repository, "architecture", "arc")); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(repository, "architecture", "arc-history-index.tsv")
	active := historyHeader + "GOAL-1\tactive\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-purpose.md\t<none>\n"
	if err := os.WriteFile(index, []byte(active), 0o600); err != nil {
		t.Fatal(err)
	}
	err := VerifyHistoricalIDs(filepath.Join(repository, "architecture", "arc"), index)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked ancestor error = %v", err)
	}
}

func TestVerifyHistoricalIDsRejectsSymlinkedRawSourceAncestor(t *testing.T) {
	repository := t.TempDir()
	outside := t.TempDir()
	writeFixture(t, filepath.Join(outside, "sources", "SRC-001-record.md"), []byte("---\nid: SRC-001\ntype: source\ntitle: Source\n---\n"))
	writeModelFixture(t, repository, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purpose\n---\n")
	if err := os.Symlink(outside, filepath.Join(repository, "raw")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	index := filepath.Join(t.TempDir(), "history.tsv")
	contents := historyHeader +
		"GOAL-1\tactive\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-purpose.md\t<none>\n" +
		"SRC-001\tactive\traw/sources/SRC-001-record.md\t0123456789012345678901234567890123456789\traw/sources/SRC-001-record.md\t<none>\n"
	if err := os.WriteFile(index, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHistoricalIDs(repository, index); err == nil || !strings.Contains(err.Error(), "symlink path") {
		t.Fatalf("symlinked raw source ancestor error = %v", err)
	}
}

func TestVerifyHistoricalIDsRejectsRawSymlinkWhenSourceChildIsMissing(t *testing.T) {
	repository := t.TempDir()
	outside := t.TempDir()
	writeModelFixture(t, repository, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purpose\n---\n")
	if err := os.Symlink(outside, filepath.Join(repository, "raw")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	index := filepath.Join(t.TempDir(), "history.tsv")
	active := historyHeader + "GOAL-1\tactive\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-purpose.md\t<none>\n"
	if err := os.WriteFile(index, []byte(active), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHistoricalIDs(repository, index); err == nil || !strings.Contains(err.Error(), "symlink path") {
		t.Fatalf("empty-target raw symlink error = %v", err)
	}
}

func TestReadHistoricalIDIndexRejectsUnsafeAndMalformedRecords(t *testing.T) {
	for name, record := range map[string]string{
		"unsafe path":   "GOAL-1\tactive\t../secret.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1.md\t<none>\n",
		"invalid state": "GOAL-1\tunknown\twiki/goals/GOAL-1.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1.md\t<none>\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadHistoricalIDIndex(strings.NewReader(historyHeader + record))
			if err == nil {
				t.Fatal("malformed history index was accepted")
			}
		})
	}
}

func TestHistoryIDFromMarkdownIgnoresNestedIDFields(t *testing.T) {
	data := []byte("---\nid: GOAL-1\nexample:\n  id: nested-example\n---\n")
	got, err := historyIDFromMarkdown(data)
	if err != nil || got != "GOAL-1" {
		t.Fatalf("historyIDFromMarkdown() = %q, %v; want GOAL-1", got, err)
	}
}

func TestGenerateHistoricalIDIndexTracksCreationAndRename(t *testing.T) {
	root := gitFixture(t, map[string][]byte{
		"wiki/goals/GOAL-1-old.md": []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n"),
	})
	created := runGitFixture(t, root, "rev-parse", "HEAD")
	runGitFixture(t, root, "mv", "wiki/goals/GOAL-1-old.md", "wiki/goals/GOAL-1-new.md")
	writeFixture(t, filepath.Join(root, "wiki", "constraints", "CON-1-new.md"), []byte("---\nid: CON-1\ntype: constraint\ntitle: Constraint\n---\n"))
	gitCommitAll(t, root)
	records, err := GenerateHistoricalIDIndex(context.Background(), root, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d historical IDs, want 2", len(records))
	}
	if got := records[0]; got.ID != "CON-1" || got.State != "active" || got.CreatedCommit == created {
		t.Fatalf("new ID record = %+v", got)
	}
	if got := records[1]; got.ID != "GOAL-1" || got.CreatedCommit != created || got.OriginPath != "wiki/goals/GOAL-1-old.md" || got.CurrentPath != "wiki/goals/GOAL-1-new.md" {
		t.Fatalf("renamed ID record = %+v", got)
	}
	var output bytes.Buffer
	if err := WriteHistoricalIDIndex(&output, records); err != nil {
		t.Fatal(err)
	}
	parsed, err := ReadHistoricalIDIndex(&output)
	if err != nil || len(parsed) != len(records) {
		t.Fatalf("serialized index failed round-trip: count=%d, error=%v", len(parsed), err)
	}
}

func TestGenerateHistoricalIDIndexIncludesRawSourceRecords(t *testing.T) {
	root := gitFixture(t, map[string][]byte{
		"wiki/goals/GOAL-1-purpose.md":  []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n"),
		"raw/sources/SRC-001-record.md": []byte("---\nid: SRC-001\ntype: source\ntitle: Captured source\n---\n"),
	})
	records, err := GenerateHistoricalIDIndex(context.Background(), root, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].ID != "GOAL-1" || records[1].ID != "SRC-001" || records[1].CurrentPath != "raw/sources/SRC-001-record.md" {
		t.Fatalf("history index did not include both wiki and raw source IDs: %+v", records)
	}
}

func TestGenerateHistoricalIDIndexRejectsRawSourceSymlinks(t *testing.T) {
	root := gitFixture(t, map[string][]byte{
		"wiki/goals/GOAL-1-purpose.md": []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n"),
	})
	if err := os.MkdirAll(filepath.Join(root, "raw"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../wiki", filepath.Join(root, "raw", "sources")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := exec.CommandContext(t.Context(), "git", "-C", root, "add", "-A").Run(); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, root)
	if _, err := GenerateHistoricalIDIndex(context.Background(), root, "HEAD"); err == nil || !strings.Contains(err.Error(), "not a Git tree") {
		t.Fatalf("symlinked raw source history error = %v", err)
	}
}

func TestGenerateHistoricalIDIndexRejectsReuseAfterRetirement(t *testing.T) {
	root := gitFixture(t, map[string][]byte{
		"wiki/goals/GOAL-1.md": []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n"),
	})
	if err := os.Remove(filepath.Join(root, "wiki", "goals", "GOAL-1.md")); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, root)
	writeFixture(t, filepath.Join(root, "wiki", "goals", "GOAL-1-reused.md"), []byte("---\nid: GOAL-1\ntype: goal\ntitle: Reused\n---\n"))
	gitCommitAll(t, root)
	if _, err := GenerateHistoricalIDIndex(context.Background(), root, "HEAD"); err == nil || !strings.Contains(err.Error(), "reused after retirement") {
		t.Fatalf("reused ID error = %v", err)
	}
}

func TestGenerateHistoricalIDIndexRecordsRetirementCommit(t *testing.T) {
	root := gitFixture(t, map[string][]byte{
		"wiki/goals/GOAL-1.md": []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n"),
	})
	created := runGitFixture(t, root, "rev-parse", "HEAD")
	if err := os.Remove(filepath.Join(root, "wiki", "goals", "GOAL-1.md")); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, root)
	retired := runGitFixture(t, root, "rev-parse", "HEAD")
	records, err := GenerateHistoricalIDIndex(context.Background(), root, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].State != "retired" || records[0].CreatedCommit != created || records[0].RetiredCommit != retired || records[0].CurrentPath != noHistoricalPath {
		t.Fatalf("retired ID record = %+v", records)
	}
}
