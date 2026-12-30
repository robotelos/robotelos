// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// importerAllow names, per guarded package tree, the repository paths whose Go files may import it
// (robotelos/robotelos#690, step 2). A path is a directory (its own files, not its sub-directories) or a single file,
// relative to the repository root with forward slashes. An entry with anyKind allows every file there; one with testKind
// only the _test.go files. The guarded tree itself (with its sub-packages, such as fleetsecrets/keyprovidertest) may
// always import itself.
var importerAllow = map[string]map[string]string{
	// The envelope store of fleet secrets: the intake role of the data plane (intake_role.go and its integration test), the
	// intake handler, the credentials of personal connections (their tables have the same envelope, robotelos/robotelos#946), and the end-to-end tests of the control plane, which open the fleet's store to show that a revoked
	// version no longer opens (see fleetSecretTestException in secret_controlplane_test.go).
	modulePath + "runtime/dataplane/fleetsecrets": {
		"runtime/dataplane":                 anyKind,
		"runtime/dataplane/internal/intake": anyKind,
		"runtime/dataplane/personalconn":    anyKind,
		"runtime/internal/suites/scenarios": testKind,
		"runtime/controlplane/internal/e2e": testKind,
	},
	// The outbound rules of MCP calls: the engine role of the data plane, and the tests of the MCP client, which check the
	// gate against these rules.
	modulePath + "runtime/dataplane/mcpegress": {
		"runtime/dataplane":          anyKind,
		"runtime/internal/mcpclient": testKind,
	},
	// The MCP tools left runtime/internal in step 5 and lost the protection of Go's internal visibility: the MCP server
	// command that serves them, and the CLI parity tests, which run the same operation through the CLI and the MCP tool.
	modulePath + "mcpserver/mcpapi": {
		"mcpserver": anyKind,
		"cli":       testKind,
	},
	// The evaluation kit left runtime/internal in step 7 and lost the protection of Go's internal visibility (its own
	// evalkit/internal packages keep it): the CLI's test commands, and the tests that run its specs against the data plane,
	// the control plane's end-to-end stack and the in-process scenarios.
	modulePath + "evalkit": {
		"cli":                               anyKind,
		"runtime/dataplane":                 testKind,
		"runtime/controlplane/internal/e2e": testKind,
		"runtime/internal/suites/scenarios": testKind,
	},
	// The CLI left runtime/app in step 6b and lost the protection of Go's internal visibility (its own cli/internal
	// packages keep it): only the thin main of the robotelos binary imports it.
	modulePath + "cli": {
		"cmd/robotelos": anyKind,
	},
	// The mock MCP server left runtime/internal and runtime/app in step 8a and lost the protection of Go's internal
	// visibility: the mains of the released and the test build, the database fixtures of the test build, the control
	// plane's test stack, and the tests that call a real MCP server (the MCP client, the data plane's connection and tool
	// packages, the scenarios, and the compatibility tests of MCP bindings, which serve the released mock).
	modulePath + "mcpmock": {
		"cmd/robotelos-mcpmock":                    anyKind,
		"runtime/cmd/mcpmock":                      anyKind,
		"runtime/internal/mcpmock/pgfixtures":      anyKind,
		"runtime/controlplane/platformtest/stack":  anyKind,
		"runtime/dataplane":                        testKind,
		"runtime/dataplane/internal/split":         testKind,
		"runtime/dataplane/mcpcapability":          testKind,
		"runtime/dataplane/mcpconn":                testKind,
		"runtime/dataplane/mcptools":               testKind,
		"runtime/internal/mcpclient":               testKind,
		"runtime/internal/suites/scenarios":        testKind,
		"runtime/controlplane/internal/mcpservers": testKind,
	},
}

const (
	anyKind  = "any"
	testKind = "test"

	// minScannedGoFiles is well below the number of Go files in the repository; a scan that finds fewer is broken.
	minScannedGoFiles = 2000
)

// goFileImport is one import of one Go file, with the file's path relative to the scanned root.
type goFileImport struct {
	file string
	path string
}

// scanGoImports reads the imports of every .go file in fsys, whatever its build constraints or file-name suffix,
// testdata included. It skips every directory whose name starts with "." and vendor and node_modules at the root, and
// fails on a file it cannot parse.
func scanGoImports(fsys fs.FS) (imports []goFileImport, files int, err error) {
	fset := token.NewFileSet()
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != "." && (strings.HasPrefix(d.Name(), ".") || p == "vendor" || p == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		src, err := fs.ReadFile(fsys, p)
		if err != nil {
			return fmt.Errorf("read %s: %w", p, err)
		}
		f, err := parser.ParseFile(fset, p, src, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse imports of %s: %w", p, err)
		}
		files++
		for _, spec := range f.Imports {
			ip, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("import path %s in %s: %w", spec.Path.Value, p, err)
			}
			imports = append(imports, goFileImport{file: p, path: ip})
		}
		return nil
	})
	if err != nil {
		return nil, files, fmt.Errorf("scan Go imports: %w", err)
	}
	return imports, files, nil
}

// TestOnlyNamedPackagesImportTheGuardedPackages reads the imports of every Go file of the repository, ignoring
// build constraints, so a tagged, other-OS or testdata file cannot import a guarded tree unnoticed.
func TestOnlyNamedPackagesImportTheGuardedPackages(t *testing.T) {
	root := repoRoot(t)
	imports, files, err := scanGoImports(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	if files < minScannedGoFiles {
		t.Fatalf("scanned %d Go files, want at least %d: the walk is broken", files, minScannedGoFiles)
	}
	for guarded := range importerAllow {
		dir := strings.TrimPrefix(guarded, modulePath)
		if st, err := os.Stat(root + "/" + dir); err != nil || !st.IsDir() {
			t.Errorf("%s is not a directory of the repository; update importerAllow", guarded)
		}
	}
	violations, used := importerViolations(imports, importerAllow)
	for _, v := range violations {
		t.Error(v)
	}
	for guarded, importers := range importerAllow {
		for _, importer := range slices.Sorted(mapKeys(importers)) {
			if !used[guarded+" "+importer] {
				t.Errorf("importerAllow lets %s import %s, but no file there does; remove the entry", importer, guarded)
			}
		}
	}
}

// importerViolations lists every import of a guarded tree that allow does not name, and returns which allow entries
// ("guarded importer") were used.
func importerViolations(imports []goFileImport, allow map[string]map[string]string) ([]string, map[string]bool) {
	var out []string
	used := map[string]bool{}
	for _, imp := range imports {
		for guarded, importers := range allow {
			if imp.path != guarded && !strings.HasPrefix(imp.path, guarded+"/") {
				continue
			}
			dir, isTest := path.Dir(imp.file), strings.HasSuffix(imp.file, "_test.go")
			guardedDir := strings.TrimPrefix(guarded, modulePath)
			if dir == guardedDir || strings.HasPrefix(dir, guardedDir+"/") {
				continue
			}
			allowed := false
			for _, key := range []string{imp.file, dir} {
				if k, ok := importers[key]; ok && (k == anyKind || isTest) {
					used[guarded+" "+key] = true
					allowed = true
					break
				}
			}
			if !allowed {
				out = append(out, fmt.Sprintf("%s imports %s, which only %s may import", imp.file, imp.path, strings.Join(slices.Sorted(mapKeys(importers)), ", ")))
			}
		}
	}
	slices.Sort(out)
	return out, used
}

// graphImports turns a package-level case (package path => "import" or "test" => imports) into file imports: a.go for
// "import", a_test.go for "test".
func graphImports(g importGraph) []goFileImport {
	var out []goFileImport
	for pkg, kinds := range g {
		dir := strings.TrimPrefix(pkg, modulePath)
		for kind, file := range map[string]string{"import": "a.go", "test": "a_test.go"} {
			for _, imp := range kinds[kind] {
				out = append(out, goFileImport{file: dir + "/" + file, path: imp})
			}
		}
	}
	return out
}

// The allow-list is as wide as it is named: an exact directory, a test-only entry only in tests, sub-packages included in
// what is guarded but not in who may import.
func TestImporterAllowListIsNoWiderThanItsNames(t *testing.T) {
	store, egress := modulePath+"runtime/dataplane/fleetsecrets", modulePath+"runtime/dataplane/mcpegress"
	root, intake, e2e := modulePath+"runtime/dataplane", modulePath+"runtime/dataplane/internal/intake", modulePath+"runtime/controlplane/internal/e2e"
	mcpclient, gateway := modulePath+"runtime/internal/mcpclient", modulePath+"runtime/dataplane/gateway"
	cli, scenarios := modulePath+"cli", modulePath+"runtime/internal/suites/scenarios"
	e2eKit, evals := modulePath+"evalkit/e2e", modulePath+"evalkit/evals"
	mock := modulePath + "mcpmock"
	for _, c := range []struct {
		name  string
		graph importGraph
		want  int
	}{
		{"the intake role and the intake handler import the store", importGraph{root: {"import": {store}}, intake: {"import": {store}, "test": {store}}}, 0},
		{"the store's own tests import its test key provider", importGraph{store: {"test": {store + "/keyprovidertest"}}, store + "/keyprovidertest": {"import": {store}}}, 0},
		{"the e2e tests import the store", importGraph{e2e: {"test": {store}}}, 0},
		{"a non-test file of the e2e package imports the store", importGraph{e2e: {"import": {store}}}, 1},
		{"another data-plane package imports the store", importGraph{gateway: {"import": {store}}}, 1},
		{"another package imports the test key provider in a test", importGraph{gateway: {"test": {store + "/keyprovidertest"}}}, 1},
		{"a sub-package of an allowed importer imports the store", importGraph{intake + "/x": {"import": {store}}}, 1},
		{"the engine role and the MCP client tests import the egress rules", importGraph{root: {"import": {egress}}, mcpclient: {"test": {egress}}}, 0},
		{"a non-test file of the MCP client imports the egress rules", importGraph{mcpclient: {"import": {egress}}}, 1},
		{"the intake handler imports the egress rules", importGraph{intake: {"import": {egress}}}, 1},
		{"the CLI imports the evaluation kit, its tests too", importGraph{cli: {"import": {e2eKit, evals}, "test": {modulePath + "evalkit/trials"}}}, 0},
		{"the evaluation kit's packages import each other", importGraph{e2eKit: {"import": {evals}}, modulePath + "evalkit/cmd/robotelos-e2e": {"import": {modulePath + "evalkit/e2ecli"}}}, 0},
		{"the tests of the data plane, the e2e stack and the scenarios import the evaluation kit", importGraph{root: {"test": {e2eKit, evals}}, e2e: {"test": {e2eKit}}, scenarios: {"test": {evals}}}, 0},
		{"a non-test file of the data plane imports the evaluation kit", importGraph{root: {"import": {e2eKit}}}, 1},
		{"a non-test file of the scenarios imports the evaluation kit", importGraph{scenarios: {"import": {evals}}}, 1},
		{"a test of another data-plane package imports the evaluation kit", importGraph{gateway: {"test": {evals}}}, 1},
		{"a sub-package of the CLI imports the evaluation kit", importGraph{cli + "/x": {"import": {e2eKit}}}, 1},
		{"the mock's mains and the MCP client tests import the mock", importGraph{modulePath + "cmd/robotelos-mcpmock": {"import": {mock + "/app"}}, mcpclient: {"test": {mock}}}, 0},
		{"a non-test file of the MCP client imports the mock", importGraph{mcpclient: {"import": {mock}}}, 1},
		{"a test of another data-plane package imports the mock", importGraph{gateway: {"test": {mock + "/app"}}}, 1},
	} {
		if got, _ := importerViolations(graphImports(c.graph), importerAllow); len(got) != c.want {
			t.Errorf("%s: %v, want %d violations", c.name, got, c.want)
		}
	}
}

// The scan reads files that go list never selects: a file behind a build tag no gate sets, a file for another OS, and a
// file under testdata. Each one importing a guarded tree is a violation.
func TestImporterScanIgnoresBuildConstraintsAndReadsTestdata(t *testing.T) {
	store := modulePath + "runtime/dataplane/fleetsecrets"
	file := func(src string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(src)} }
	fsys := fstest.MapFS{
		"runtime/dataplane/gateway/envtest.go":          file("//go:build envtest\n\npackage gateway\n\nimport _ \"" + store + "\"\n"),
		"runtime/dataplane/gateway/disk_plan9.go":       file("package gateway\n\nimport (\n\t\"fmt\"\n\tfs \"" + store + "/keyprovidertest\"\n)\n"),
		"runtime/dataplane/testdata/fixture.go":         file("package fixture\n\nimport \"" + store + "\"\n"),
		"runtime/dataplane/intake_role.go":              file("package dataplane\n\nimport \"" + store + "\"\n"),
		".worktrees/x/runtime/dataplane/gateway/a.go":   file("package gateway\n\nimport \"" + store + "\"\n"),
		"vendor/example.com/x/a.go":                     file("package x\n\nimport \"" + store + "\"\n"),
		"runtime/dataplane/gateway/vendor/example/a.go": file("package example\n\nimport \"" + store + "\"\n"),
	}
	imports, files, err := scanGoImports(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if files != 5 {
		t.Errorf("scanned %d files, want 5 (dot directories and the root vendor skipped, a nested vendor read)", files)
	}
	got, used := importerViolations(imports, importerAllow)
	want := []string{
		"runtime/dataplane/gateway/disk_plan9.go imports " + store + "/keyprovidertest",
		"runtime/dataplane/gateway/envtest.go imports " + store,
		"runtime/dataplane/gateway/vendor/example/a.go imports " + store,
		"runtime/dataplane/testdata/fixture.go imports " + store,
	}
	if len(got) != len(want) {
		t.Fatalf("violations %v, want %d", got, len(want))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]+",") {
			t.Errorf("violation %d = %q, want prefix %q", i, got[i], want[i])
		}
	}
	if !used[store+" runtime/dataplane"] {
		t.Errorf("the intake role's import did not mark its allow entry as used: %v", used)
	}
}

// A file the parser cannot read fails the scan instead of being skipped.
func TestImporterScanFailsOnParseError(t *testing.T) {
	fsys := fstest.MapFS{"a/broken.go": &fstest.MapFile{Data: []byte("package a\n\nimport \"unterminated\n")}}
	if _, _, err := scanGoImports(fsys); err == nil || !strings.Contains(err.Error(), "a/broken.go") {
		t.Fatalf("scan error = %v, want a parse error naming a/broken.go", err)
	}
}

// A single file can be allowed without its directory.
func TestImporterAllowByFileName(t *testing.T) {
	g := modulePath + "runtime/dataplane/mcpegress"
	one, two := "runtime/dataplane/engine_role.go", "runtime/dataplane/intake_role.go"
	allow := map[string]map[string]string{g: {one: anyKind}}
	got, used := importerViolations([]goFileImport{{one, g}, {two, g}}, allow)
	if len(got) != 1 || !strings.HasPrefix(got[0], two+" ") || !used[g+" "+one] {
		t.Fatalf("violations %v, used %v: want only %s refused and %s used", got, used, two, one)
	}
}
