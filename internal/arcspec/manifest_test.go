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

func TestImportLicensesTrackProvenSystems42Code(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "architecture", "arc-import-manifest.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	entries, err := ReadManifest(file)
	if err != nil {
		t.Fatal(err)
	}
	var mitFiles int
	for _, entry := range entries {
		owner, scope := classifyImportOwnership(entry.SourcePath, entry.SourceBlobOID)
		if strings.HasPrefix(scope, "MIT ") {
			mitFiles++
		}
		if entry.Omitted() {
			scope = omittedLicenseScope
		}
		if owner != entry.ContentOwner || scope != entry.LicenseScope {
			t.Errorf("%s: generated ownership %q, license %q; manifest has %q, %q",
				entry.SourcePath, owner, scope, entry.ContentOwner, entry.LicenseScope)
		}
	}
	if mitFiles != 27 {
		t.Fatalf("documented MIT file count = %d, want 27", mitFiles)
	}
	for _, path := range []string{"Makefile", "_system/scripts/new-project.sh", "_system/scripts/unknown.py"} {
		if _, scope := classifyImportOwnership(path, strings.Repeat("a", 40)); !strings.HasPrefix(scope, "review required;") {
			t.Errorf("%s: unreviewed content classified as %s", path, scope)
		}
	}
}

func TestSystems42CopiedScriptsCarryTheCompleteMITNotice(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	notice, err := os.ReadFile(filepath.Join(root, "LICENSE-Systems42-MIT.txt"))
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(root, "arc", "_system", "scripts", "new-project.sh"))
	if err != nil {
		t.Fatal(err)
	}
	var embedded strings.Builder
	for line := range strings.SplitSeq(strings.TrimSuffix(string(notice), "\n"), "\n") {
		if line != "" {
			embedded.WriteString("# " + line + "\n")
		} else {
			embedded.WriteString("#\n")
		}
	}
	if !strings.Contains(string(script), embedded.String()) {
		t.Fatal("the legacy script copied by new and sync must retain the complete MIT notice")
	}
}

func TestGenerateManifestIsDeterministicAndVerifiesDestination(t *testing.T) {
	source := gitFixture(t, map[string][]byte{
		"README.md":                []byte("source readme\n"),
		"wiki/GOAL-001-example.md": []byte("---\nid: GOAL-001\n---\n"),
	})
	root := t.TempDir()
	arc := filepath.Join(root, "architecture", "arc")
	writeFixture(t, filepath.Join(arc, "README.md"), []byte("source readme\n"))
	writeFixture(t, filepath.Join(arc, "wiki", "GOAL-001-example.md"), []byte("---\nid: GOAL-001\n---\n"))

	entries, err := GenerateManifest(context.Background(), source, "HEAD", root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var first, second bytes.Buffer
	if err := WriteManifest(&first, entries); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(&second, entries); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatal("manifest output is not deterministic")
	}
	parsed, err := ReadManifest(bytes.NewReader(first.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyImport(root, parsed); err != nil {
		t.Fatalf("VerifyImport() error = %v", err)
	}
	if got := parsed[0].AdaptationNote; got != "" {
		t.Fatalf("empty adaptation note = %q, want empty", got)
	}
	if got, want := entries[0].ContentOwner, "Robotelos contributors"; got != want {
		t.Fatalf("README content owner = %q, want %q", got, want)
	}
}

func TestGenerateManifestRequiresAndPreservesAdaptationNote(t *testing.T) {
	source := gitFixture(t, map[string][]byte{"AGENTS.md": []byte("source\n")})
	root := t.TempDir()
	destination := filepath.Join(root, "architecture", "arc", "AGENTS.md")
	writeFixture(t, destination, []byte("adapted\n"))
	if _, err := GenerateManifest(context.Background(), source, "HEAD", root, nil, nil); err == nil || !strings.Contains(err.Error(), "adaptation note") {
		t.Fatalf("GenerateManifest() error = %v, want adaptation note requirement", err)
	}
	previous, err := GenerateManifest(context.Background(), source, "HEAD", root, nil,
		map[string]string{"AGENTS.md": "reviewed CC BY-SA adaptation"})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := GenerateManifest(context.Background(), source, "HEAD", root, previous, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := entries[0].AdaptationNote; got != previous[0].AdaptationNote {
		t.Fatalf("adaptation note = %q, want %q", got, previous[0].AdaptationNote)
	}
	entries[0].AdaptationNote = emptyCellToken
	var encoded bytes.Buffer
	if err := WriteManifest(&encoded, entries); err != nil {
		t.Fatal(err)
	}
	parsed, err := ReadManifest(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed[0].AdaptationNote; got != emptyCellToken {
		t.Fatalf("escaped adaptation note = %q, want literal empty token", got)
	}
}

func TestGenerateManifestRecordsReviewedOmission(t *testing.T) {
	source := gitFixture(t, map[string][]byte{"page.md": []byte("page\n"), ".editor/plugin.js": []byte("plugin\n")})
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, "architecture", "arc", "page.md"), []byte("page\n"))
	if _, err := GenerateManifest(context.Background(), source, "HEAD", root, nil, nil); err == nil {
		t.Fatal("a missing file without a note was accepted")
	}
	entries, err := GenerateManifest(context.Background(), source, "HEAD", root, nil,
		map[string]string{".editor/plugin.js": "editor file, not needed"})
	if err != nil {
		t.Fatal(err)
	}
	if !entries[0].Omitted() || entries[1].Omitted() || CountOmitted(entries) != 1 {
		t.Fatalf("entries = %+v, want only the plugin omitted", entries)
	}
	var encoded bytes.Buffer
	if err := WriteManifest(&encoded, entries); err != nil {
		t.Fatal(err)
	}
	previous, err := ReadManifest(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if again, err := GenerateManifest(context.Background(), source, "HEAD", root, previous, nil); err != nil || again[0] != entries[0] {
		t.Fatalf("regenerated omission = %+v, %v; want %+v", again, err, entries[0])
	}
	writeFixture(t, filepath.Join(root, "architecture", "arc", ".editor", "plugin.js"), []byte("plugin\n"))
	if err := VerifyImport(root, entries); err == nil || !strings.Contains(err.Error(), "recorded as omitted") {
		t.Fatalf("VerifyImport() error = %v, want rejection of a returned file", err)
	}
	for name, change := range map[string]func(*Entry){
		"no note":   func(entry *Entry) { entry.AdaptationNote = "" },
		"with blob": func(entry *Entry) { entry.ImportBlobOID = entry.SourceBlobOID },
		"with size": func(entry *Entry) { entry.ImportSizeBytes = 1 },
	} {
		invalid := entries[0]
		change(&invalid)
		if _, err := parseEntry(invalid.fields()); err == nil {
			t.Errorf("%s: invalid omission was accepted", name)
		}
	}
}

func TestGenerateManifestIncludesSymlinkTarget(t *testing.T) {
	source := t.TempDir()
	gitInit(t, source)
	writeFixture(t, filepath.Join(source, ".agents", "skills", "capture", "SKILL.md"), []byte("skill\n"))
	link := filepath.Join(source, ".claude", "skills", "capture")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../.agents/skills/capture", link); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, source)

	root := t.TempDir()
	arc := filepath.Join(root, "architecture", "arc")
	writeFixture(t, filepath.Join(arc, ".agents", "skills", "capture", "SKILL.md"), []byte("skill\n"))
	link = filepath.Join(arc, ".claude", "skills", "capture")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../.agents/skills/capture", link); err != nil {
		t.Fatal(err)
	}

	entries, err := GenerateManifest(context.Background(), source, "HEAD", root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.SourcePath == ".claude/skills/capture" {
			if entry.SourceSymlinkTarget != "../../.agents/skills/capture" || entry.ImportSymlinkTarget != entry.SourceSymlinkTarget {
				t.Fatalf("symlink targets = (%q, %q)", entry.SourceSymlinkTarget, entry.ImportSymlinkTarget)
			}
			return
		}
	}
	t.Fatal("manifest omitted the symlink")
}

func TestGenerateManifestRequiresUpdatedNoteAfterImportedContentChanges(t *testing.T) {
	source := gitFixture(t, map[string][]byte{"AGENTS.md": []byte("source\n")})
	root := t.TempDir()
	destination := filepath.Join(root, "architecture", "arc", "AGENTS.md")
	writeFixture(t, destination, []byte("adaptation one\n"))
	first, err := GenerateManifest(context.Background(), source, "HEAD", root, nil,
		map[string]string{"AGENTS.md": "First reviewed adaptation"})
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, destination, []byte("adaptation two\n"))
	if _, err := GenerateManifest(context.Background(), source, "HEAD", root, first, nil); err == nil || !strings.Contains(err.Error(), "updated adaptation note") {
		t.Fatalf("GenerateManifest() error = %v, want updated adaptation note requirement", err)
	}
	updated, err := GenerateManifest(context.Background(), source, "HEAD", root, first,
		map[string]string{"AGENTS.md": "Second reviewed adaptation"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := updated[0].AdaptationNote, "Second reviewed adaptation"; got != want {
		t.Fatalf("adaptation note = %q, want %q", got, want)
	}
}

func gitFixture(t *testing.T, files map[string][]byte) string {
	t.Helper()
	root := t.TempDir()
	gitInit(t, root)
	for name, data := range files {
		writeFixture(t, filepath.Join(root, filepath.FromSlash(name)), data)
	}
	gitCommitAll(t, root)
	return root
}

func gitInit(t *testing.T, root string) {
	t.Helper()
	runGitFixture(t, root, "init", "-q")
	runGitFixture(t, root, "config", "user.name", "Fixture")
	runGitFixture(t, root, "config", "user.email", "fixture@example.test")
}

func gitCommitAll(t *testing.T, root string) {
	t.Helper()
	runGitFixture(t, root, "add", "--all")
	runGitFixture(t, root, "commit", "-q", "-m", "fixture")
}

func runGitFixture(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

func writeFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
