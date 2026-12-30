// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/arcspec"
)

func testBlobOID(data []byte) string {
	h := sha1.New()
	_, _ = fmt.Fprintf(h, "blob %d\x00", len(data))
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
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
	if got, want := output.String(), "verified 1 source entries: 1 imported, 0 deliberately omitted\n"; got != want {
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

func TestVerifyImportCommandRejectsChangedRawSource(t *testing.T) {
	root := t.TempDir()
	path := "architecture/arc/raw/sources/SRC-1.md"
	wanted := []byte("original\n")
	corrupt := []byte("modified\n")
	if len(wanted) != len(corrupt) {
		t.Fatal("fixture bytes must have equal lengths to exercise blob verification")
	}
	writeCommandFixture(t, root, path, corrupt)
	manifest := "source_path\tdestination_path\tsource_git_mode\tsource_blob_oid\tsource_symlink_target\timport_git_mode\timport_blob_oid\timport_symlink_target\tsource_size_bytes\timport_size_bytes\tfile_kind\tcontent_owner\tlicense_scope\tadaptation_note\n" +
		"raw/sources/SRC-1.md\t" + path + "\t100644\t" + testBlobOID(wanted) + "\t<empty>\t100644\t" + testBlobOID(wanted) + "\t<empty>\t" + strconv.Itoa(len(wanted)) + "\t" + strconv.Itoa(len(wanted)) + "\tmd\tSystems42 contributors\tCC-BY-SA-4.0\t<empty>\n"
	if err := os.WriteFile(filepath.Join(root, "manifest.tsv"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	command := newRootCommand()
	command.SetArgs([]string{"--root", root, "--manifest", "manifest.tsv", "verify-import"})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "blob mismatch") {
		t.Fatalf("verify-import error = %v, want changed raw-source blob rejection", err)
	}
}

func TestLintCommandValidatesAndCountsModelPages(t *testing.T) {
	root := writeSpecCommandFixture(t)
	useShippedMetamodel(t, root)
	requirement := "---\nid: FR-002\ntype: functional-requirement\ntitle: Requirement\nstatus: draft\nstereotype: agile\nlevel: story\ngoal: ['[[GOAL-001]]']\n---\n"
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/FR-002.md", []byte(requirement))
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

	broken := strings.NewReplacer("status: draft", "status: done", "title: Requirement", "title: Requirement\nowner: me").Replace(requirement)
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/FR-002.md", []byte(broken))
	cmd = newRootCommand()
	output.Reset()
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "lint"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "2 findings") {
		t.Fatalf("lint error = %v, want both findings", err)
	}
	for _, want := range []string{`FR-002.md: status "done" is not one of`, "FR-002.md: field owner is not declared"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("lint output omitted %q: %s", want, output.String())
		}
	}
}

func TestGenerateCommandWritesHugoViewsToNewDirectory(t *testing.T) {
	root := t.TempDir()
	writeCommandFixture(t, root, "architecture/legacy-public-inventory.tsv", []byte("public_route_custom_domain\tartifact_path\n/goals/\tgoals/index.html\n/req42/functional-requirements/\treq42/functional-requirements/index.html\n/page/goals/GOAL-1/\tpage/goals/GOAL-1/index.html"))
	writeCommandFixture(t, root, "architecture/legacy-public-additions.tsv", []byte("public_route_custom_domain\tartifact_path\n/functional-requirements/FR-1/\tfunctional-requirements/FR-1/index.html\n"))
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

func TestGenerateCommandRequiresRouteInventoryBeforeWriting(t *testing.T) {
	root := t.TempDir()
	writeCommandFixture(t, root, "architecture/arc/raw/sources/.gitkeep", nil)
	writeCommandFixture(t, root, "architecture/arc/wiki/goals/GOAL-1.md", []byte("---\nid: GOAL-1\ntype: goal\ntitle: Goal\nstatus: draft\nparent: []\n---\n"))
	outputDir := filepath.Join(root, "generated")
	cmd := newRootCommand()
	cmd.SetArgs([]string{"--root", root, "generate", "--output", outputDir})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "legacy public route inventory is required") {
		t.Fatalf("generate without inventory error = %v", err)
	}
	if _, err := os.Stat(outputDir); !os.IsNotExist(err) {
		t.Fatalf("generate without inventory left output behind: %v", err)
	}
}

func TestSpecDraftCommandPreviewsThenWritesExplicitly(t *testing.T) {
	root := writeSpecCommandFixture(t)
	useShippedMetamodel(t, root)
	cmd := newRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "spec", "draft", "--type", "functional-requirement", "--title", "Preserve useful context", "--date", "2026-12-19", "--link", "goal=GOAL-001", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		ID      string `json:"id"`
		Path    string `json:"path"`
		Written bool   `json:"written"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(output.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.ID != "FR-002" || preview.Written || !strings.Contains(preview.Content, `goal: ["[[GOAL-001]]"]`) {
		t.Fatalf("preview = %+v", preview)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(preview.Path))); !os.IsNotExist(err) {
		t.Fatalf("preview wrote file: %v", err)
	}

	cmd = newRootCommand()
	output.Reset()
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--root", root, "spec", "draft", "--type", "functional-requirement", "--title", "Preserve useful context", "--date", "2026-12-19", "--link", "goal=GOAL-001", "--write", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(output.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Written {
		t.Fatalf("write response = %+v", preview)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(preview.Path))); err != nil {
		t.Fatalf("explicit write did not create %s: %v", preview.Path, err)
	}
	for _, args := range [][]string{{"--root", root, "lint"}, {"--root", root, "verify-history"}} {
		cmd = newRootCommand()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("command %v rejected generated draft: %v", args, err)
		}
	}
}

func TestLintNamesTheCommandThatCreatesAMissingDecisionEntry(t *testing.T) {
	root := writeSpecCommandFixture(t)
	useShippedMetamodel(t, root)
	const adr = "docs/adr/0001-tokens-end.md"
	writeCommandFixture(t, root, adr, []byte("# ADR 0001: Tokens end\n\n- **Status:** Accepted\n- **Date:** 2026-12-01\n\n## In short\n\n**Problem.** They never ended.\n"))
	run := func(args ...string) (string, error) {
		cmd := newRootCommand()
		var output bytes.Buffer
		cmd.SetOut(&output)
		cmd.SetArgs(append([]string{"--root", root}, args...))
		err := cmd.Execute()
		return output.String(), err
	}
	output, err := run("lint")
	if err == nil || !strings.Contains(output, "run: go run ./cmd/robotelos-arc spec decision "+adr+" --write") {
		t.Fatalf("lint without an entry: %v: %s", err, output)
	}
	if output, err = run("spec", "decision", adr); err != nil || !strings.HasPrefix(output, "preview ") {
		t.Fatalf("preview: %v: %s", err, output)
	}
	if _, err = run("lint"); err == nil {
		t.Fatal("the preview wrote the entry")
	}
	if output, err = run("spec", "decision", adr, "--write"); err != nil || !strings.HasPrefix(output, "wrote ") {
		t.Fatalf("write: %v: %s", err, output)
	}
	for _, check := range []string{"lint", "verify-history"} {
		if output, err = run(check); err != nil {
			t.Fatalf("%s after the entry was written: %v: %s", check, err, output)
		}
	}
	if _, err = run("spec", "decision", adr, "--link", "drivers"); err == nil {
		t.Fatal("a link without a target was accepted")
	}
}

func TestSpecDraftCommandRejectsUnresolvedLinkWithoutWriting(t *testing.T) {
	root := writeSpecCommandFixture(t)
	useShippedMetamodel(t, root)
	cmd := newRootCommand()
	cmd.SetArgs([]string{"--root", root, "spec", "draft", "--type", "functional-requirement", "--title", "Invalid reference", "--date", "2026-12-19", "--link", "goal=GOAL-999", "--write"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "unresolved goal target") {
		t.Fatalf("unresolved link error = %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "architecture", "arc", "wiki", "functional-requirements"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed command left partial output: %v", entries)
	}
}

func TestIssueDraftCommandRendersCatalogPreviewWithoutMutation(t *testing.T) {
	root := writeSpecCommandFixture(t)
	catalog, err := os.ReadFile(filepath.Join("..", "..", "architecture", "backlog", "v1", "template-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	traceSchema, err := os.ReadFile(filepath.Join("..", "..", "architecture", "backlog", "v1", "trace-payload.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeCommandFixture(t, root, "architecture/backlog/v1/template-catalog.yaml", catalog)
	writeCommandFixture(t, root, "architecture/backlog/v1/trace-payload.schema.json", traceSchema)
	cmd := newRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{
		"--root", root, "issue", "draft", "--type", "epic", "--title", "Improve operations",
		"--section", "outcome=Operators finish work safely.",
		"--section", "scope=In: tooling. Out: runtime.",
		"--section", "acceptanceCriteria=AC-01: no hidden write\nAC-02: links are checked",
		"--trace", `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}`, "--json",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Kind != "epic" || result.Title != "Improve operations" || !strings.Contains(result.Body, "<!-- robotelos-backlog:v1:begin -->") || !strings.Contains(result.Body, "- **AC-02** links are checked") {
		t.Fatalf("issue draft response = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(root, "architecture", "backlog", "issues")); !os.IsNotExist(err) {
		t.Fatalf("issue preview created a file: %v", err)
	}
}

// useShippedMetamodel adds the metamodel, templates, anchors and wiki folders
// that the lint and the page templates need.
func useShippedMetamodel(t *testing.T, root string) {
	t.Helper()
	shipped := filepath.Join("..", "..", "architecture", "arc")
	architecture := filepath.Join(root, "architecture", "arc")
	for _, name := range []string{"metamodel", "templates", "anchors"} {
		if err := os.CopyFS(filepath.Join(architecture, "_system", name), os.DirFS(filepath.Join(shipped, "_system", name))); err != nil {
			t.Fatal(err)
		}
	}
	folders, err := os.ReadDir(filepath.Join(shipped, "wiki"))
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if err := os.MkdirAll(filepath.Join(architecture, "wiki", folder.Name()), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func writeSpecCommandFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"architecture/arc/wiki/goals/GOAL-001-purpose.md": "---\nid: GOAL-001\ntype: goal\ntitle: Purpose\nstatus: draft\nstereotype: vision\n---\n",
		"architecture/arc/raw/sources/.gitkeep":           "",
		"architecture/arc/_system/wiki.yaml":              "language: en\n",
		"architecture/arc-history-index.tsv": "id\tstate\torigin_path\tcreated_commit\tcurrent_path\tretired_commit\n" +
			"GOAL-001\tactive\twiki/goals/GOAL-001-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-001-purpose.md\t<none>\n" +
			"FR-001\tretired\twiki/functional-requirements/FR-001-old.md\t0123456789012345678901234567890123456789\t<none>\tabcdefabcdefabcdefabcdefabcdefabcdefabcd\n",
	}
	for name, content := range files {
		writeCommandFixture(t, root, name, []byte(content))
	}
	for _, directory := range []string{"architecture/arc/wiki/functional-requirements", "architecture/arc/_system/metamodel/relations"} {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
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
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}
