// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"errors"
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

func TestMetamodelReaderRejectsSymlinksDuplicatesAndOversizedInputs(t *testing.T) {
	root, relations := copyMetamodelFixture(t)
	types := filepath.Join(root, "_system", "metamodel", "types")
	goal, err := os.ReadFile(filepath.Join(types, "type.goal.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(types, "type.goal-copy.md"), goal, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadMetamodelReference(root, relations); err == nil || !strings.Contains(err.Error(), "duplicate metamodel name") {
		t.Fatalf("duplicate metamodel names were accepted: %v", err)
	}

	root, relations = copyMetamodelFixture(t)
	types = filepath.Join(root, "_system", "metamodel", "types")
	oversized := filepath.Join(types, "type.large.md")
	if err := os.WriteFile(oversized, []byte(strings.Repeat("x", maxMetamodelFileBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadMetamodelReference(root, relations); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized metamodel input was accepted: %v", err)
	}
}

func TestMetamodelReaderRejectsSymlinks(t *testing.T) {
	root, relations := copyMetamodelFixture(t)
	types := filepath.Join(root, "_system", "metamodel", "types")
	if err := os.Symlink("type.goal.md", filepath.Join(types, "type.link.md")); err != nil {
		t.Skipf("symlink creation is unavailable on this platform: %v", err)
	}
	if _, err := loadMetamodelReference(root, relations); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("metamodel symlink was accepted: %v", err)
	}
}

func TestMetamodelReaderRejectsNonRegularInputs(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "directory"), 0o700); err != nil {
		t.Fatal(err)
	}
	opened, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := opened.Close(); err != nil {
			t.Errorf("close rooted test directory: %v", err)
		}
	})
	if _, err := readRootedRegularFile(opened, "directory", new(int64)); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("non-regular metamodel input was accepted: %v", err)
	}
}

func TestRootedDirectoryEntriesEnforcesEntryBound(t *testing.T) {
	rootPath := t.TempDir()
	for _, name := range []string{"one.md", "two.md", "ignored.tmp"} {
		if err := os.WriteFile(filepath.Join(rootPath, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("close rooted test directory: %v", err)
		}
	})
	if _, err := rootedDirectoryEntries(root, ".", 2); err == nil || !strings.Contains(err.Error(), "exceeds 2 entries") {
		t.Fatalf("directory entry cap was not enforced: %v", err)
	}
}

func TestMetamodelReaderRejectsNonCanonicalConstructName(t *testing.T) {
	root, relations := copyMetamodelFixture(t)
	path := filepath.Join(root, "_system", "metamodel", "types", "type.goal.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), "name: goal", "name: 'goal '", 1)
	if changed == string(data) {
		t.Fatal("fixture did not contain expected construct name")
	}
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadMetamodelReference(root, relations); err == nil || !strings.Contains(err.Error(), "canonical lowercase kebab-case") {
		t.Fatalf("noncanonical construct name was accepted: %v", err)
	}
}

func TestMetamodelRelationProjectionRejectsChangedEdgesWithSameCount(t *testing.T) {
	root, relations := copyMetamodelFixture(t)
	path := filepath.Join(root, "_system", "metamodel", "relations", "relation.parent.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), "to: functional-requirement", "to: goal", 1)
	if changed == string(data) {
		t.Fatal("fixture did not contain expected relation edge")
	}
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadMetamodelReference(root, relations); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("changed relation edge was accepted: %v", err)
	}
}

func TestMetamodelRelationProjectionRejectsMissingValidatedDefinition(t *testing.T) {
	root, relations := copyMetamodelFixture(t)
	path := filepath.Join(root, "_system", "metamodel", "relations", "relation.parent.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := loadMetamodelReference(root, relations); err == nil || !strings.Contains(err.Error(), "validated Go model") {
		t.Fatalf("missing validated relation was accepted: %v", err)
	}
}

func TestMetamodelTextBreaksGoldmarkAutolinks(t *testing.T) {
	values := []string{"https://example.test/a", "person@example.test", "www.example.test"}
	for _, value := range values {
		var rendered bytes.Buffer
		if err := goldmark.New(goldmark.WithExtensions(extension.Linkify)).Convert([]byte(safeMetamodelText(value)), &rendered); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(rendered.String(), "<a ") {
			t.Errorf("metadata %q became a link: %s", value, rendered.String())
		}
		visible := strings.ReplaceAll(html.UnescapeString(rendered.String()), "\u200b", "")
		if !strings.Contains(visible, value) {
			t.Errorf("visible metadata %q changed after HTML rendering: %s", value, visible)
		}
	}
}

func copyMetamodelFixture(t *testing.T) (string, map[string]relationDefinition) {
	t.Helper()
	sourceRoot := filepath.Join("..", "..", "architecture", "arc")
	model, err := LoadModel(sourceRoot)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, source := range []string{"metamodel", "anchors"} {
		from := filepath.Join(sourceRoot, "_system", source)
		to := filepath.Join(root, "_system", source)
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(to, os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	if model.relations == nil {
		return "", nil
	}
	return root, model.relations
}

func TestMetamodelReaderPropagatesUnreadableRoot(t *testing.T) {
	if _, err := loadMetamodelReference(filepath.Join(t.TempDir(), "missing"), nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing metamodel root error = %v", err)
	}
}
