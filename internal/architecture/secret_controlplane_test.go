// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// The control plane and the CLI never touch a fleet's secret store (issue 193, item 14): no package under
// runtime/controlplane or runtime/app/cli imports the store (runtime/internal/fleetsecrets) or the revocation write of the
// fleet (secretrevoke), tests included, with and without the integration tag. A revocation reaches a fleet only as an entry
// of its snapshot.
func TestTheControlPlaneAndTheCLIImportNoFleetSecretStore(t *testing.T) {
	banned := []string{modulePath + "runtime/internal/fleetsecrets", secretRevokePkg}
	// One token per import, "package=>import" (goList splits its output on white space).
	format := `{{$p := .ImportPath}}{{$p}}=>self {{range .Imports}}{{$p}}=>{{.}} {{end}}{{range .TestImports}}{{$p}}=>{{.}} {{end}}{{range .XTestImports}}{{$p}}=>{{.}} {{end}}`
	for _, tag := range []string{"", "integration"} {
		tokens := goList(t, repoRoot(t), tag, "-mod=readonly", "-f", format, "./runtime/controlplane/...", "./runtime/app/cli/...")
		packages := 0
		for _, tok := range tokens {
			pkg, imp, ok := strings.Cut(tok, "=>")
			if !ok {
				t.Fatalf("unexpected go list output %q", tok)
			}
			if imp == "self" {
				packages++
				continue
			}
			for _, b := range banned {
				if imp == b || strings.HasPrefix(imp, b+"/") {
					t.Errorf("tag %q: %s imports %s", tag, pkg, imp)
				}
			}
		}
		if packages < 10 {
			t.Fatalf("go list returned %d packages: the walk is broken", packages)
		}
	}
}

// Nor do they link either one transitively, in what they build (go list -deps, with and without the integration tag).
// Test binaries are left out on purpose: the end-to-end tests of runtime/controlplane/internal/e2e start a real data plane
// in process (runtime/dataplane), which holds the fleet's intake and store; the direct check above covers the tests.
func TestTheControlPlaneAndTheCLILinkNoFleetSecretStore(t *testing.T) {
	banned := []string{modulePath + "runtime/internal/fleetsecrets", secretRevokePkg}
	for _, tag := range []string{"", "integration"} {
		deps := goList(t, repoRoot(t), tag, "-mod=readonly", "-deps", "./runtime/controlplane/...", "./runtime/app/cli/...")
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
