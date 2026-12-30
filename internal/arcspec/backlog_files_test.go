// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIssueDraftUsesTheStandardCatalogUntilTheRepositoryHasItsOwn(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "architecture", "backlog", "v1")
	catalog := filepath.Join(directory, "template-catalog.yaml")
	input := IssueDraftInput{Kind: "task", Title: "Tidy up", Sections: map[string]string{"objective": "o", "work": "w", "verification": "v"}}
	if _, err := RenderIssueDraft(catalog, &Model{}, input); err != nil {
		t.Fatalf("standard catalog: %v", err)
	}

	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	standard, err := readBacklogFile(catalog)
	if err != nil {
		t.Fatal(err)
	}
	own := strings.Replace(string(standard), "requiredSections: [objective, work, verification]", "requiredSections: [objective, work, verification, dependencies]", 1)
	if err := os.WriteFile(catalog, []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderIssueDraft(catalog, &Model{}, input); err == nil || !strings.Contains(err.Error(), "dependencies") {
		t.Fatalf("the repository's catalog did not apply: %v", err)
	}

	for name, content := range map[string]string{"not YAML": "a: [", "wrong contract": "schemaVersion: 2\n"} {
		if err := os.WriteFile(catalog, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := RenderIssueDraft(catalog, &Model{}, input); err == nil || !strings.Contains(err.Error(), catalog) {
			t.Fatalf("%s: want an error that names the file, got %v", name, err)
		}
	}
}

func TestReadBacklogFileNeverReplacesAFileThatIsThere(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "template-catalog.yaml")
	if err := os.Symlink(filepath.Join(root, "missing"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := readBacklogFile(link); err == nil {
		t.Fatal("a symlink was accepted")
	}
	large := filepath.Join(root, "snapshot.schema.json")
	if err := os.WriteFile(large, make([]byte, maxBacklogFileBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBacklogFile(large); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("an oversized file: %v", err)
	}
	if _, err := readBacklogFile(filepath.Join(root, "unknown.yaml")); err == nil {
		t.Fatal("a file without a standard was made up")
	}
}

func TestSnapshotOfARepositoryWithoutSpecification(t *testing.T) {
	catalog := filepath.Join(t.TempDir(), "architecture", "backlog", "v1", "template-catalog.yaml")
	model, err := LoadModelIfPresent(filepath.Join(t.TempDir(), "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	draft, err := RenderIssueDraft(catalog, model, IssueDraftInput{Kind: "epic", Title: "An epic", Sections: map[string]string{"outcome": "o", "scope": "s", "acceptanceCriteria": "AC-01: a"}})
	if err != nil {
		t.Fatal(err)
	}
	remote := RemoteIssue{Number: 1, Title: draft.Title, Body: draft.Body, State: "open", UpdatedAt: "2026-12-30T00:00:00Z", URL: "https://github.com/owner/name/issues/1", NativeParentCapability: "unsupported"}
	snapshot, err := BuildIssueSnapshot(catalog, model, "owner/name", "2026-12-30T00:00:00Z", "state=all", 1, true, nil, []RemoteIssue{remote})
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Completeness.Complete || len(snapshot.Issues) != 1 {
		t.Fatalf("the epic without goals was not accepted: %+v", snapshot.Completeness)
	}

	broken := t.TempDir()
	if err := os.Mkdir(filepath.Join(broken, "wiki"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadModelIfPresent(broken); err == nil {
		t.Fatal("a broken specification was treated as none")
	}
}
