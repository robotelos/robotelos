// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func blobOID(data []byte) string {
	return fmt.Sprintf("%x", sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(data))), data...)))
}

func manifestText(entries ...Entry) string {
	var b strings.Builder
	b.WriteString("source_path\tdestination_path\tsource_git_mode\tsource_blob_oid\tsource_symlink_target\timport_git_mode\timport_blob_oid\timport_symlink_target\tsource_size_bytes\timport_size_bytes\tfile_kind\tcontent_owner\tlicense_scope\tadaptation_note\n")
	for _, entry := range entries {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\t%s\n",
			entry.SourcePath, entry.DestinationPath, entry.SourceGitMode, entry.SourceBlobOID, entry.SourceSymlinkTarget,
			entry.ImportGitMode, entry.ImportBlobOID, entry.ImportSymlinkTarget, entry.SourceSizeBytes, entry.ImportSizeBytes,
			entry.FileKind, entry.ContentOwner, entry.LicenseScope, entry.AdaptationNote)
	}
	return b.String()
}

func entryFor(path, mode string, data []byte) Entry {
	kind := "text"
	if mode == "120000" {
		kind = "symlink"
	}
	return Entry{
		SourcePath:      path,
		DestinationPath: "architecture/arc/" + path,
		SourceGitMode:   mode,
		SourceBlobOID:   blobOID(data),
		SourceSymlinkTarget: func() string {
			if mode == "120000" {
				return string(data)
			}
			return ""
		}(),
		ImportGitMode: mode,
		ImportBlobOID: blobOID(data),
		ImportSymlinkTarget: func() string {
			if mode == "120000" {
				return string(data)
			}
			return ""
		}(),
		SourceSizeBytes: int64(len(data)),
		ImportSizeBytes: int64(len(data)),
		FileKind:        kind,
		ContentOwner:    "Robotelos contributors",
		LicenseScope:    "Apache-2.0",
	}
}

func TestReadManifestAndVerifyFilesAndSymlink(t *testing.T) {
	root := t.TempDir()
	files := filepath.Join(root, "architecture", "arc")
	if err := os.MkdirAll(filepath.Join(files, "wiki"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(files, ".agents", "skills", "capture"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("source page\n")
	if err := os.WriteFile(filepath.Join(files, "wiki", "page.md"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(files, ".claude", "skills", "capture")
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../.agents/skills/capture", linkPath); err != nil {
		t.Fatal(err)
	}
	linkTarget := []byte("../../.agents/skills/capture")
	entries, err := ReadManifest(strings.NewReader(manifestText(
		entryFor("wiki/page.md", "100644", content),
		entryFor(".claude/skills/capture", "120000", linkTarget),
	)))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyImport(root, entries); err != nil {
		t.Fatalf("VerifyImport() error = %v", err)
	}
	bad := append([]Entry(nil), entries...)
	bad[1].ImportSymlinkTarget = "unexpected-target"
	bad[1].ImportBlobOID = blobOID([]byte("unexpected-target"))
	bad[1].ImportSizeBytes = int64(len("unexpected-target"))
	bad[1].AdaptationNote = "test adaptation"
	if err := VerifyImport(root, bad); err == nil || !strings.Contains(err.Error(), "symlink target mismatch") {
		t.Fatalf("VerifyImport() error = %v, want symlink target mismatch", err)
	}
}

func TestVerifyImportRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	arc := filepath.Join(root, "architecture", "arc")
	if err := os.MkdirAll(arc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := []byte("../../outside")
	if err := os.Symlink(string(target), filepath.Join(arc, "escape")); err != nil {
		t.Fatal(err)
	}
	entry := entryFor("escape", "120000", target)
	if err := VerifyImport(root, []Entry{entry}); err == nil || !strings.Contains(err.Error(), "escapes imported tree") {
		t.Fatalf("VerifyImport() error = %v, want symlink escape rejection", err)
	}
}

func TestVerifyImportRejectsSymlinkEscapeThroughAnotherLink(t *testing.T) {
	root := t.TempDir()
	arc := filepath.Join(root, "architecture", "arc")
	if err := os.MkdirAll(filepath.Join(arc, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(arc, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "architecture", "outside"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../subdir", filepath.Join(arc, "dir", "pivot")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("pivot/../../outside", filepath.Join(arc, "dir", "escape")); err != nil {
		t.Fatal(err)
	}
	entries := []Entry{
		entryFor("dir/pivot", "120000", []byte("../subdir")),
		entryFor("dir/escape", "120000", []byte("pivot/../../outside")),
	}
	if err := VerifyImport(root, entries); err == nil || !strings.Contains(err.Error(), "escapes imported tree") {
		t.Fatalf("VerifyImport() error = %v, want nested symlink escape rejection", err)
	}
}

func TestReadManifestRejectsUnsafeOrDuplicatePaths(t *testing.T) {
	base := entryFor("wiki/page.md", "100644", []byte("page"))
	for _, tc := range []struct {
		name    string
		entries []Entry
	}{
		{name: "path escape", entries: []Entry{func() Entry {
			entry := base
			entry.SourcePath = "../secret"
			entry.DestinationPath = "architecture/arc/../secret"
			return entry
		}()}},
		{name: "destination mismatch", entries: []Entry{func() Entry {
			entry := base
			entry.DestinationPath = "other/page.md"
			return entry
		}()}},
		{name: "duplicate destination", entries: []Entry{base, base}},
		{name: "undocumented adaptation", entries: []Entry{func() Entry {
			entry := base
			entry.ImportBlobOID = strings.Repeat("a", 40)
			return entry
		}()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadManifest(strings.NewReader(manifestText(tc.entries...))); err == nil {
				t.Fatal("ReadManifest() accepted invalid paths")
			}
		})
	}
}

func TestVerifyImportReportsChangedMissingAndUnlistedFiles(t *testing.T) {
	root := t.TempDir()
	arc := filepath.Join(root, "architecture", "arc")
	if err := os.MkdirAll(arc, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(arc, "page.md")
	if err := os.WriteFile(path, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := entryFor("page.md", "100644", []byte("expected"))
	if err := VerifyImport(root, []Entry{entry}); err == nil || !strings.Contains(err.Error(), "blob") {
		t.Fatalf("VerifyImport() error = %v, want blob mismatch", err)
	}

	if err := os.WriteFile(path, []byte("expected"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(arc, "unlisted.txt"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyImport(root, []Entry{entry}); err == nil || !strings.Contains(err.Error(), "unlisted") {
		t.Fatalf("VerifyImport() error = %v, want unlisted file", err)
	}

	if err := os.Remove(filepath.Join(arc, "unlisted.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := VerifyImport(root, []Entry{entry}); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("VerifyImport() error = %v, want missing file", err)
	}
}

func TestVerifyImportAcceptsOnlyPagesAuthoredHereOutsideTheManifest(t *testing.T) {
	marked := "---\nid: FR-900\ntype: functional-requirement\ntitle: Local\nstatus: draft\nlocal-authoring: true\n---\n"
	for _, tc := range []struct {
		name, path, content string
		accepted            bool
	}{
		{name: "wiki page", path: "wiki/functional-requirements/FR-900-local.md", content: marked, accepted: true},
		{name: "source record", path: "raw/sources/SRC-900-local.md", content: marked, accepted: true},
		{name: "no mark", path: "wiki/functional-requirements/FR-900-local.md", content: strings.Replace(marked, "local-authoring: true\n", "", 1)},
		{name: "mark is false", path: "wiki/functional-requirements/FR-900-local.md", content: strings.Replace(marked, "local-authoring: true", "local-authoring: false", 1)},
		{name: "no frontmatter", path: "wiki/functional-requirements/FR-900-local.md", content: "text"},
		{name: "outside the pages", path: "_system/local.md", content: marked},
		{name: "not a page", path: "wiki/functional-requirements/local.txt", content: marked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			arc := filepath.Join(root, "architecture", "arc")
			local := filepath.Join(arc, filepath.FromSlash(tc.path))
			if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
				t.Fatal(err)
			}
			for file, content := range map[string]string{filepath.Join(arc, "page.md"): "expected", local: tc.content} {
				if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			err := VerifyImport(root, []Entry{entryFor("page.md", "100644", []byte("expected"))})
			if tc.accepted && err != nil {
				t.Fatalf("VerifyImport() error = %v, want none", err)
			}
			if !tc.accepted && (err == nil || !strings.Contains(err.Error(), "unlisted")) {
				t.Fatalf("VerifyImport() error = %v, want unlisted file", err)
			}
		})
	}
}

func TestVerifyImportRejectsSymlinkedParentDirectory(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "arc"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("source")
	if err := os.WriteFile(filepath.Join(outside, "arc", "page.md"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "architecture")); err != nil {
		t.Fatal(err)
	}
	entry := entryFor("page.md", "100644", content)
	if err := VerifyImport(root, []Entry{entry}); err == nil || !strings.Contains(err.Error(), "real directory") {
		t.Fatalf("VerifyImport() error = %v, want symlinked parent rejection", err)
	}
}

func TestReadManifestRejectsEmptyInput(t *testing.T) {
	input := "source_path\tdestination_path\tsource_git_mode\tsource_blob_oid\tsource_symlink_target\timport_git_mode\timport_blob_oid\timport_symlink_target\tsource_size_bytes\timport_size_bytes\tfile_kind\tcontent_owner\tlicense_scope\tadaptation_note\n"
	if _, err := ReadManifest(strings.NewReader(input)); err == nil || !strings.Contains(err.Error(), "no entries") {
		t.Fatalf("ReadManifest() error = %v, want empty manifest rejection", err)
	}
}

func TestVerifyImportedArcMatchesCommittedManifest(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "architecture", "arc-import-manifest.tsv")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ReadManifest(bytes.NewReader(manifest))
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	if err := VerifyImport(root, entries); err != nil {
		t.Fatal(err)
	}
}
