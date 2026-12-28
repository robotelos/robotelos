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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

const (
	testkitPackage    = "github.com/robotelos/robotelos/runtime/internal/testsupport/testkit"
	mediatestPackage  = "github.com/robotelos/robotelos/voice/mediatest"
	recordtestPackage = "github.com/robotelos/robotelos/voice/participation/recordtest"
	granttestPackage  = "github.com/robotelos/robotelos/runtime/internal/domain/participationgrant/participationgranttest"
)

var testOnlyPackages = []string{testkitPackage, mediatestPackage, recordtestPackage, granttestPackage}

// testOnlyImportViolations returns the imports of test helper packages outside _test.go files, as "file imports
// package", and the number of Go files it saw.
func testOnlyImportViolations(root string) (violations []string, checked int, err error) {
	skip := map[string]bool{".git": true, ".worktrees": true, "vendor": true, "node_modules": true, "testdata": true}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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
			return fmt.Errorf("parse %s: %w", path, err)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path of %s: %w", path, err)
		}
		for _, spec := range file.Imports {
			if p, err := strconv.Unquote(spec.Path.Value); err == nil && slices.Contains(testOnlyPackages, p) {
				violations = append(violations, filepath.ToSlash(rel)+" imports "+p)
			}
		}
		return nil
	})
	if err != nil {
		return nil, checked, fmt.Errorf("scan %s for test helper imports: %w", root, err)
	}
	return violations, checked, nil
}

// TestOnlyTestFilesImportTestHelpers keeps test helpers out of production code: only _test.go files
// may import runtime/internal/testsupport/testkit, voice/mediatest, voice/participation/recordtest and the grant issuer
// of participationgranttest.
func TestOnlyTestFilesImportTestHelpers(t *testing.T) {
	violations, checked, err := testOnlyImportViolations(repo.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no Go file found: the test does not look where the code is")
	}
	for _, v := range violations {
		t.Errorf("%s: only _test.go files may use it", v)
	}
}

// TestTestOnlyPackagesExist keeps the guard from going empty: each listed package must be a directory with Go files,
// so a move of a helper without an update of the list fails here instead of passing unnoticed.
func TestTestOnlyPackagesExist(t *testing.T) {
	root := repo.Path(t)
	const module = "github.com/robotelos/robotelos/"
	for _, p := range testOnlyPackages {
		dir := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(p, module)))
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(p, module) || len(files) == 0 {
			t.Errorf("test helper package %s has no Go files at %s: update testOnlyPackages", p, dir)
		}
	}
}

func TestTestHelperImportCheckReportsProductionCode(t *testing.T) {
	root := t.TempDir()
	for rel, imported := range map[string]string{
		"voice/x/bad.go":         mediatestPackage,
		"voice/x/ok_test.go":     mediatestPackage,
		"voice/y/bad.go":         recordtestPackage,
		"voice/y/ok_test.go":     recordtestPackage,
		"runtime/bad.go":         testkitPackage,
		"runtime/ok_test.go":     testkitPackage,
		"voice/z/bad.go":         granttestPackage,
		"voice/x/other_thing.go": mediatestPackage + "x",
	} {
		writeTestFile(t, filepath.Join(root, filepath.FromSlash(rel)), "package x\nimport _ \""+imported+"\"\n")
	}
	got, checked, err := testOnlyImportViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"runtime/bad.go imports " + testkitPackage, "voice/x/bad.go imports " + mediatestPackage,
		"voice/y/bad.go imports " + recordtestPackage, "voice/z/bad.go imports " + granttestPackage,
	}
	if !slices.Equal(got, want) || checked != 8 {
		t.Errorf("checked %d, violations %q\nwant 8 and %q", checked, got, want)
	}
}

// TestCommonMediaCasesNameNoBackend keeps voice/mediatest free of any one media server: the cases are the same for all.
func TestCommonMediaCasesNameNoBackend(t *testing.T) {
	backend := regexp.MustCompile(`(?i)asterisk|rtpengine|\bari\b`)
	if !backend.MatchString("the ARI client") || backend.MatchString("variable") {
		t.Fatal("the pattern does not find the names it is for")
	}
	files, err := filepath.Glob(filepath.Join(repo.Path(t), "voice", "mediatest", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("voice/mediatest has no files")
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if found := backend.Find(data); found != nil {
			t.Errorf("%s names the backend %q", file, found)
		}
	}
}
