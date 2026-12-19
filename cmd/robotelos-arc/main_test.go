// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/arcspec"
)

func testBlobOID(data []byte) string {
	h := sha1.New()
	_, _ = fmt.Fprintf(h, "blob %d\x00", len(data))
	_, _ = h.Write(data)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestVerifyImportCommandReportsVerifiedEntryCount(t *testing.T) {
	root := t.TempDir()
	arc := filepath.Join(root, "architecture", "arc")
	if err := os.MkdirAll(arc, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("source\n")
	if err := os.WriteFile(filepath.Join(arc, "page.md"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	oid := testBlobOID(content)
	manifest := "source_path\tdestination_path\tsource_git_mode\tsource_blob_oid\tsource_symlink_target\timport_git_mode\timport_blob_oid\timport_symlink_target\tsource_size_bytes\timport_size_bytes\tfile_kind\tcontent_owner\tlicense_scope\tadaptation_note\n" +
		"page.md\tarchitecture/arc/page.md\t100644\t" + oid + "\t\t100644\t" + oid + "\t\t7\t7\tmd\tRobotelos contributors\tApache-2.0\t\n"
	manifestPath := filepath.Join(root, "manifest.tsv")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "--manifest", "manifest.tsv", "verify-import"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "verified 1 imported source entries\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestVerifyHistoryCommandChecksPinnedIDs(t *testing.T) {
	root := t.TempDir()
	writeCommandFixture(t, root, "architecture/arc/wiki/goals/GOAL-1-purpose.md", []byte("---\nid: GOAL-1\ntype: goal\ntitle: Purpose\n---\n"))
	history := "id\tstate\torigin_path\tcreated_commit\tcurrent_path\tretired_commit\n" +
		"GOAL-1\tactive\twiki/goals/GOAL-1-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-1-purpose.md\t<none>\n"
	writeCommandFixture(t, root, "architecture/arc-history-index.tsv", []byte(history))
	cmd := newRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "verify-history"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "verified historical architecture IDs against the pinned origin index\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestVerifyImportCommandReturnsCorruptSnapshotError(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "architecture", "arc"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(root, "manifest.tsv")
	manifest := "source_path\tdestination_path\tsource_git_mode\tsource_blob_oid\tsource_symlink_target\timport_git_mode\timport_blob_oid\timport_symlink_target\tsource_size_bytes\timport_size_bytes\tfile_kind\tcontent_owner\tlicense_scope\tadaptation_note\n" +
		"missing.md\tarchitecture/arc/missing.md\t100644\t" + strings.Repeat("a", 40) + "\t\t100644\t" + strings.Repeat("a", 40) + "\t\t0\t0\tmd\towner\tlicense\t\n"
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCommand()
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--root", root, "--manifest", "manifest.tsv", "verify-import"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "missing imported file") {
		t.Fatalf("Execute() error = %v, want missing imported file", err)
	}
	if got := stderr.String(); got != "" {
		t.Fatalf("command printed an error before main handles it: %q", got)
	}
}

func TestLintCommandValidatesAndCountsModelPages(t *testing.T) {
	root := t.TempDir()
	writeCommandFixture(t, root, "architecture/arc/raw/sources/.gitkeep", nil)
	writeCommandFixture(t, root, "architecture/arc/wiki/goals/GOAL-1.md", []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/FR-1.md", []byte("---\nid: FR-1\ntype: functional-requirement\ntitle: Requirement\ngoal: ['[[GOAL-1]]']\n---\n"))
	cmd := newRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "lint"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "validated 2 architecture wiki and source entities\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestGenerateCommandWritesHugoViewsToNewDirectory(t *testing.T) {
	root := t.TempDir()
	writeCommandFixture(t, root, "architecture/arc/raw/sources/.gitkeep", nil)
	writeCommandFixture(t, root, "architecture/arc/wiki/goals/GOAL-1.md", []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\nstatus: draft\nparent: []\n---\n# Goal\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/FR-1.md", []byte("---\nid: FR-1\ntype: functional-requirement\ntitle: Requirement\nstatus: draft\ngoal: ['[[GOAL-1]]']\nparent: []\n---\n# Requirement\n"))
	outputDir := filepath.Join(root, "generated")
	cmd := newRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "generate", "--output", outputDir})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "generated 4 Hugo architecture views\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(outputDir, "req42", "functional-requirements", "_index.md")); err != nil {
		t.Fatalf("traceability view not written: %v", err)
	}

	cmd = newRootCommand()
	cmd.SetArgs([]string{"--root", root, "generate", "--output", outputDir})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second generation error = %v, want output collision", err)
	}
}

func writeCommandFixture(t *testing.T, root, name string, content []byte) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInventoryCommandWritesReproducibleManifest(t *testing.T) {
	source := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Fixture"}, {"config", "user.email", "fixture@example.test"}} {
		runGit(t, source, args...)
	}
	content := []byte("source readme\n")
	if err := os.WriteFile(filepath.Join(source, "README.md"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, source, "add", "--all")
	runGit(t, source, "commit", "-q", "-m", "fixture")

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "architecture", "arc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "architecture", "arc", "README.md"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "--manifest", "manifest.tsv", "inventory", "--source", source, "--ref", "HEAD"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "inventoried 1 source entries at HEAD\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	manifest, err := os.Open(filepath.Join(root, "manifest.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := arcspec.ReadManifest(manifest)
	_ = manifest.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := arcspec.VerifyImport(root, entries); err != nil {
		t.Fatalf("VerifyImport() error = %v", err)
	}
}

func TestHistoryIndexCommandWritesPinnedSourceHistory(t *testing.T) {
	source := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Fixture"}, {"config", "user.email", "fixture@example.test"}} {
		runGit(t, source, args...)
	}
	writeCommandFixture(t, source, "wiki/goals/GOAL-1-purpose.md", []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n"))
	runGit(t, source, "add", "--all")
	runGit(t, source, "commit", "-q", "-m", "fixture")

	root := t.TempDir()
	cmd := newRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "history-index", "--source", source, "--ref", "HEAD"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "indexed 1 historical architecture IDs through HEAD\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	index, err := os.Open(filepath.Join(root, "architecture", "arc-history-index.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	records, err := arcspec.ReadHistoricalIDIndex(index)
	_ = index.Close()
	if err != nil || len(records) != 1 || records[0].ID != "GOAL-1" {
		t.Fatalf("history index = %+v, error = %v", records, err)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}
