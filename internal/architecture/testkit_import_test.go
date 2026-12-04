// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

const testkitPackage = "github.com/robotelos/robotelos/runtime/internal/testkit"

// TestOnlyTestFilesImportTestkit keeps test helpers out of production code: only _test.go files
// may import runtime/internal/testkit.
func TestOnlyTestFilesImportTestkit(t *testing.T) {
	root := repo.Path(t)
	skip := map[string]bool{".git": true, ".worktrees": true, "vendor": true, "node_modules": true, "testdata": true}
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		checked++
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		for _, spec := range file.Imports {
			if p, err := strconv.Unquote(spec.Path.Value); err == nil && p == testkitPackage {
				t.Errorf("%s imports %s: only _test.go files may use it", path, testkitPackage)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no Go file found: the test does not look where the code is")
	}
}
