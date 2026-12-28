// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

const postgresContainerModule = "github.com/testcontainers/testcontainers-go/modules/postgres"

// TestOnlyPgtestStartsPostgresContainers keeps one PostgreSQL container per test binary. A test that
// imports the Testcontainers postgres module starts its own container and bypasses runtime/internal/testsupport/pgtest,
// which shares one container and honours ROBOTELOS_TEST_DATABASE_URL.
func TestOnlyPgtestStartsPostgresContainers(t *testing.T) {
	root := repo.Path(t)
	pgtestDir := filepath.Join(root, "runtime", "internal", "testsupport", "pgtest")
	skip := map[string]bool{".git": true, ".worktrees": true, "vendor": true, "node_modules": true, "testdata": true}
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skip[d.Name()] || path == pgtestDir {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		checked++
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		for _, spec := range file.Imports {
			if p, err := strconv.Unquote(spec.Path.Value); err == nil && p == postgresContainerModule {
				t.Errorf("%s imports %s: use pgtest.BaseURL so the test binary shares one container", path, postgresContainerModule)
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
