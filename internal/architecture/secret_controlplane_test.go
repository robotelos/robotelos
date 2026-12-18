// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// The control plane and the CLI never touch a fleet's secret store (issue 193, item 14): no package under
// runtime/controlplane or runtime/app/cli imports the store (runtime/dataplane/fleetsecrets) or the revocation write of the
// fleet (secretrevoke), with and without the integration tag. A revocation reaches a fleet only as an entry of its
// snapshot. The walk lists every package with what it imports, what it links (Deps) and what its tests import, each on its
// own, so an exception for one package's tests cannot let another package or a non-test file through.
func TestTheControlPlaneAndTheCLIImportNoFleetSecretStore(t *testing.T) {
	// One token per entry, "package=>kind=>import" (goList splits its output on white space).
	format := `{{$p := .ImportPath}}{{$p}}=>self=> {{range .Imports}}{{$p}}=>import=>{{.}} {{end}}{{range .Deps}}{{$p}}=>dep=>{{.}} {{end}}{{range .TestImports}}{{$p}}=>test=>{{.}} {{end}}{{range .XTestImports}}{{$p}}=>test=>{{.}} {{end}}`
	for _, tag := range []string{"", "integration"} {
		tokens := goList(t, repoRoot(t), tag, append([]string{"-mod=readonly", "-f", format}, controlPlaneAndCLIPatterns...)...)
		graph, err := parseImportGraph(tokens)
		if err != nil {
			t.Fatal(err)
		}
		if len(graph) < 10 {
			t.Fatalf("go list returned %d packages: the walk is broken", len(graph))
		}
		for _, v := range fleetSecretViolations(graph) {
			t.Errorf("tag %q: %s", tag, v)
		}
	}
}

// controlPlaneAndCLIPatterns are the packages of the control plane and the CLI. A pattern that matches nothing makes
// go list warn, not fail, so stale_paths_test.go requires that each matches a package.
var controlPlaneAndCLIPatterns = []string{"./runtime/controlplane/...", "./runtime/app/cli/..."}

// fleetSecretBanned is what the control plane and the CLI never import.
var fleetSecretBanned = []string{modulePath + "runtime/dataplane/fleetsecrets", secretRevokePkg}

// fleetSecretTestException is the one named exception: the TESTS of the end-to-end package, and nothing else of it, may
// import both banned packages. Its tests run a real fleet next to the control plane: they open the fleet's store
// (fleetsecrets) to show that a revoked version no longer opens, and they give the fleet agent the revoker production gives
// it (secretrevoke.NewRevoker). Neither may reach a non-test file of the package, nor any other package, which is also why
// TestTheControlPlaneAndTheCLILinkNoFleetSecretStore below has no exception.
var fleetSecretTestException = map[string][]string{
	modulePath + "runtime/controlplane/internal/e2e": {modulePath + "runtime/dataplane/fleetsecrets", secretRevokePkg},
}

// importGraph is, per package, what it imports ("import"), links ("dep") and imports in its tests ("test").
type importGraph map[string]map[string][]string

func parseImportGraph(tokens []string) (importGraph, error) {
	g := importGraph{}
	for _, tok := range tokens {
		parts := strings.SplitN(tok, "=>", 3)
		if len(parts) != 3 {
			return nil, fmt.Errorf("unexpected go list output %q", tok)
		}
		pkg, kind, imp := parts[0], parts[1], parts[2]
		if g[pkg] == nil {
			g[pkg] = map[string][]string{}
		}
		if kind != "self" {
			g[pkg][kind] = append(g[pkg][kind], imp)
		}
	}
	return g, nil
}

// fleetSecretViolations lists every banned import of the graph that the exception does not name.
func fleetSecretViolations(g importGraph) []string {
	var out []string
	for pkg, kinds := range g {
		for _, kind := range []string{"import", "dep", "test"} {
			for _, imp := range kinds[kind] {
				for _, b := range fleetSecretBanned {
					if imp != b && !strings.HasPrefix(imp, b+"/") {
						continue
					}
					if kind == "test" && slices.Contains(fleetSecretTestException[pkg], imp) {
						continue
					}
					out = append(out, fmt.Sprintf("%s %s %s", pkg, map[string]string{"import": "imports", "dep": "links", "test": "imports in a test"}[kind], imp))
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// The exception is exactly as wide as it is named: the end-to-end package's tests only, the two packages only.
func TestTheFleetSecretExceptionIsNoWiderThanItsName(t *testing.T) {
	e2e, store, cp := modulePath+"runtime/controlplane/internal/e2e", modulePath+"runtime/dataplane/fleetsecrets", modulePath+"runtime/controlplane/platformtest/stack"
	for _, c := range []struct {
		name  string
		graph importGraph
		want  int
	}{
		{"the e2e tests import both", importGraph{e2e: {"test": {store, secretRevokePkg}}}, 0},
		{"a non-test file of the e2e package imports the store", importGraph{e2e: {"import": {store}}}, 1},
		{"a non-test file of the e2e package links the revoker", importGraph{e2e: {"dep": {secretRevokePkg}}}, 1},
		{"the e2e tests import a sub-package of the store", importGraph{e2e: {"test": {store + "/keyprovidertest"}}}, 1},
		{"the tests of another package import the store", importGraph{cp: {"test": {store}}}, 1},
		{"a non-test file of another package imports the revoker", importGraph{cp: {"import": {secretRevokePkg}}}, 1},
	} {
		if got := fleetSecretViolations(c.graph); len(got) != c.want {
			t.Errorf("%s: %v, want %d violations", c.name, got, c.want)
		}
	}
}

// Nor do they link either one transitively, in what they build (go list -deps, with and without the integration tag).
// Test binaries are left out on purpose: the end-to-end tests of runtime/controlplane/internal/e2e start a real data plane
// in process (runtime/dataplane), which holds the fleet's intake and store; the direct check above covers the tests.
func TestTheControlPlaneAndTheCLILinkNoFleetSecretStore(t *testing.T) {
	banned := []string{modulePath + "runtime/dataplane/fleetsecrets", secretRevokePkg}
	for _, tag := range []string{"", "integration"} {
		deps := goList(t, repoRoot(t), tag, append([]string{"-mod=readonly", "-deps"}, controlPlaneAndCLIPatterns...)...)
		if len(deps) < 50 {
			t.Fatalf("go list -deps returned %d packages: the walk is broken", len(deps))
		}
		for _, dep := range deps {
			for _, b := range banned {
				if dep == b || strings.HasPrefix(dep, b+"/") {
					t.Errorf("tag %q: the control plane or the CLI links %s", tag, dep)
				}
			}
		}
	}
}

// No control-plane Go file names the fleet's own tables: those live in the fleet's data database, which the control plane
// never reaches.
func TestNoControlPlaneFileNamesTheFleetSecretTables(t *testing.T) {
	root := repo.Path(t, "runtime", "controlplane")
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		checked++
		for _, table := range []string{"fleet_secret_versions", "fleet_secret_revocations"} {
			if strings.Contains(string(body), table) {
				t.Errorf("%s names %s", filepath.ToSlash(path), table)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk runtime/controlplane: %v", err)
	}
	if checked < 50 {
		t.Fatalf("only %d files were checked", checked)
	}
}
