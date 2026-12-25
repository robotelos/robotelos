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

// internalPath is the shared runtime/internal; dataplanePath is the data plane (step 4b); controlplanePath is the control plane (step 4c).
const (
	internalPath     = modulePath + "runtime/internal/"
	dataplanePath    = modulePath + "runtime/dataplane/"
	controlplanePath = modulePath + "runtime/controlplane/"
)

// importsBelow returns, per Go file below runtime/<dir> (dir is relative to runtime/), its import paths. It
// fails the test when there is no non-test Go file, so a moved package cannot pass.
func importsBelow(t *testing.T, dir string) map[string][]string {
	t.Helper()
	root := repo.Path(t, "runtime", filepath.FromSlash(dir))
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
		t.Fatalf("no Go files in runtime/%s", dir)
	}
	return files
}

// The ReAct message set and its decisions are pure (ADR 0020, ADR 0021): steps
// uses the standard library only, react the standard library and steps. The release admission (releaseadmit), which the control plane runs
// at publish time today and the data plane takes over in a later slice (#470), uses the standard library and the tool schema check (toolschema) only, and
// toolschema the standard library only (task 29: no JSON Schema validator in the engine).
func TestStepsAndReactImportOnlyWhatTheyMay(t *testing.T) {
	for dir, allowed := range map[string][]string{
		"dataplane/steps": nil,
		"dataplane/react": {dataplanePath + "steps"},
		"internal/domain/releaseadmit": {
			internalPath + "domain/releaseadmit", // its own external tests
			internalPath + "domain/toolschema",
		},
		"internal/domain/toolschema": {
			internalPath + "domain/toolschema", // its own external tests
		},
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
	banned := []string{
		dataplanePath + "react", dataplanePath + "mcptools", dataplanePath + "steps",
		dataplanePath + "capabilities", dataplanePath + "capabilities/sandbox", dataplanePath + "planning/taskplanner", dataplanePath + "engine", dataplanePath + "goalagent",
		// The connections come from the data database (ADR 0049), never from the control plane's MCP server resource.
		controlplanePath + "internal/mcpservers",
	}
	for file, imports := range importsBelow(t, "dataplane/mcpconn") {
		for _, p := range imports {
			for _, b := range banned {
				if p == b || strings.HasPrefix(p, b+"/") {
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
	allowed := []string{dataplanePath + "engine", dataplanePath + "mcpconn", internalPath + "obs", dataplanePath + "steps"}
	allowedInTests := append([]string{
		internalPath + "mcpclient", modulePath + "mcpmock", internalPath + "testsupport/obstest",
	}, allowed...)
	for file, imports := range importsBelow(t, "dataplane/mcptools") {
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
	for _, dir := range []string{"dataplane/planning/taskplanner", "dataplane/capabilities"} {
		for file, imports := range importsBelow(t, dir) {
			for _, p := range imports {
				for _, banned := range []string{dataplanePath + "steps", dataplanePath + "react", dataplanePath + "mcptools"} {
					if p == banned || strings.HasPrefix(p, banned+"/") {
						t.Errorf("%s imports %s", file, p)
					}
				}
			}
		}
	}
}
