// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

const internalPath = modulePath + "runtime/internal/"

// imports returns, per Go file below runtime/internal/<dir>, its import paths. It
// fails the test when there is no non-test Go file, so a moved package cannot pass.
func importsBelow(t *testing.T, dir string) map[string][]string {
	t.Helper()
	root := repo.Path(t, "runtime", "internal", filepath.FromSlash(dir))
	fset := token.NewFileSet()
	files := map[string][]string{}
	sources := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		if !strings.HasSuffix(path, "_test.go") {
			sources++
		}
		name := filepath.ToSlash(path)
		files[name] = nil
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return fmt.Errorf("unquote an import of %s: %w", path, err)
			}
			files[name] = append(files[name], p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	if sources == 0 {
		t.Fatalf("no Go files in runtime/internal/%s", dir)
	}
	return files
}

// The ReAct message set and its decisions are pure (ADR 0020, ADR 0021): steps
// uses the standard library only, react the standard library and steps.
func TestStepsAndReactImportOnlyWhatTheyMay(t *testing.T) {
	for dir, allowed := range map[string][]string{
		"steps": nil,
		"react": {internalPath + "steps"},
	} {
		for file, imports := range importsBelow(t, dir) {
			for _, p := range imports {
				first, _, _ := strings.Cut(p, "/")
				if !strings.Contains(first, ".") {
					continue // standard library
				}
				ok := false
				for _, a := range allowed {
					ok = ok || p == a
				}
				if !ok {
					t.Errorf("%s imports %s, which %s must not", file, p, dir)
				}
			}
		}
	}
}

// The MCP connection layer is shared by the strategies and imports neither (O14).
func TestMCPConnImportsNeitherStrategy(t *testing.T) {
	banned := []string{"react", "mcptools", "steps", "reactagent", "capabilities", "planning/taskplanner", "engine", "goalagent"}
	for file, imports := range importsBelow(t, "mcpconn") {
		for _, p := range imports {
			for _, dir := range banned {
				if b := internalPath + dir; p == b || strings.HasPrefix(p, b+"/") {
					t.Errorf("%s imports %s", file, p)
				}
			}
		}
	}
}

// ReAct's tool provider reaches the engine, the connection layer, observability and
// the message set, nothing else of this module (ADR 0020). Third-party and standard
// library imports are not restricted. Matching is exact, so a subpackage is refused.
func TestMCPToolsImportsOnlyWhatItMay(t *testing.T) {
	allowed := []string{internalPath + "engine", internalPath + "mcpconn", internalPath + "obs", internalPath + "steps"}
	allowedInTests := append([]string{
		internalPath + "mcpclient", internalPath + "mcpmock", internalPath + "obs/obstest",
	}, allowed...)
	for file, imports := range importsBelow(t, "mcptools") {
		list := allowed
		if strings.HasSuffix(file, "_test.go") {
			list = allowedInTests
		}
		for _, p := range imports {
			if !strings.HasPrefix(p, modulePath) {
				continue // standard library or third party
			}
			ok := false
			for _, a := range list {
				ok = ok || p == a
			}
			if !ok {
				t.Errorf("%s imports %s, which mcptools must not", file, p)
			}
		}
	}
}

// The goal path does not see ReAct (ADR 0020, verification).
func TestGoalPathDoesNotImportStepsOrReact(t *testing.T) {
	for _, dir := range []string{"planning/taskplanner", "capabilities"} {
		for file, imports := range importsBelow(t, dir) {
			for _, p := range imports {
				for _, banned := range []string{internalPath + "steps", internalPath + "react", internalPath + "mcptools", internalPath + "reactagent"} {
					if p == banned || strings.HasPrefix(p, banned+"/") {
						t.Errorf("%s imports %s", file, p)
					}
				}
			}
		}
	}
}
