// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// a2aLibrary is the A2A protocol library of ADR 0043. One package imports it, so that a change
// of the library, or of A2A itself, touches one place.
const a2aLibrary = "github.com/a2aproject/a2a-go"

// a2aBindingDir is the only directory that may import it.
const a2aBindingDir = "runtime/dataplane/internal/a2abinding"

// a2aImportViolations returns the Go files under root, as slash paths relative to root, that
// import the A2A library and are not inside allowed (tests of the binding included).
func a2aImportViolations(root, allowed string) ([]string, int, error) {
	fset := token.NewFileSet()
	var out []string
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		checked++
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path of %s: %w", path, err)
		}
		rel = filepath.ToSlash(rel)
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if (p == a2aLibrary || strings.HasPrefix(p, a2aLibrary+"/")) && !strings.HasPrefix(rel, allowed+"/") {
				out = append(out, rel+" imports "+p)
			}
		}
		return nil
	})
	if err != nil {
		return nil, checked, fmt.Errorf("scan %s for A2A imports: %w", root, err)
	}
	return out, checked, nil
}

func TestOnlyTheA2ABindingImportsTheA2ALibrary(t *testing.T) {
	violations, checked, err := a2aImportViolations(repo.Path(t), a2aBindingDir)
	if err != nil {
		t.Fatal(err)
	}
	if checked < 500 {
		t.Fatalf("only %d Go files were checked; the test is not looking at the repository", checked)
	}
	for _, v := range violations {
		t.Errorf("%s: only %s may import the A2A library (ADR 0043)", v, a2aBindingDir)
	}
}

func TestA2AImportCheckReportsAnImportOutsideTheBinding(t *testing.T) {
	root := t.TempDir()
	write := func(rel, src string) {
		t.Helper()
		writeTestFile(t, filepath.Join(root, filepath.FromSlash(rel)), src)
	}
	write(a2aBindingDir+"/ok.go", "package x\nimport _ \"github.com/a2aproject/a2a-go/v2/a2a\"\n")
	write(a2aBindingDir+"/ok_test.go", "package x\nimport _ \"github.com/a2aproject/a2a-go/v2/a2asrv\"\n")
	write("runtime/internal/gateway/bad.go", "package g\nimport _ \"github.com/a2aproject/a2a-go/v2/a2aclient\"\n")
	write("protocol/bad_test.go", "package p\nimport _ \"github.com/a2aproject/a2a-go/v2/a2a\"\n")
	write("runtime/dataplane/internal/a2abindingx/near.go", "package n\nimport _ \"github.com/a2aproject/a2a-go/v2/a2a\"\n")
	write("other/fine.go", "package o\nimport _ \"github.com/a2aproject/other\"\n")

	got, checked, err := a2aImportViolations(root, a2aBindingDir)
	if err != nil {
		t.Fatal(err)
	}
	if checked != 6 {
		t.Errorf("checked %d files, want 6", checked)
	}
	want := map[string]bool{
		"runtime/internal/gateway/bad.go imports github.com/a2aproject/a2a-go/v2/a2aclient":          true,
		"protocol/bad_test.go imports github.com/a2aproject/a2a-go/v2/a2a":                           true,
		"runtime/dataplane/internal/a2abindingx/near.go imports github.com/a2aproject/a2a-go/v2/a2a": true,
	}
	if len(got) != len(want) {
		t.Fatalf("violations %v", got)
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("unexpected violation %q", g)
		}
	}
}

func writeTestFile(t *testing.T, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}
