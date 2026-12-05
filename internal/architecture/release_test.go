// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repoRoot finds the directory with go.mod above the working directory of the test.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the working directory")
		}
		dir = parent
	}
}

// goList runs `go list` in the repository root with no inherited flags, so a -tags in GOFLAGS cannot change what is built.
func goList(t *testing.T, root string, tags string, args ...string) []string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("the go tool is needed to prove what the binaries link: %v", err)
	}
	full := []string{"list"}
	if tags != "" {
		full = append(full, "-tags", tags)
	}
	full = append(full, args...)
	cmd := exec.CommandContext(t.Context(), goBin, full...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOFLAGS=")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(full, " "), err, errOut.String())
	}
	return strings.Fields(out.String())
}

// mainPackages lists every main package of the root module, except the coverage gate script.
func mainPackages(t *testing.T, root string) []string {
	t.Helper()
	var mains []string
	for _, p := range goList(t, root, "", "-f", `{{if eq .Name "main"}}{{.ImportPath}}{{end}}`, "./...") {
		if strings.HasSuffix(p, "/scripts/coveragegate") {
			continue
		}
		mains = append(mains, p)
	}
	if len(mains) == 0 {
		t.Fatal("no main package found")
	}
	return mains
}

// A release binary carries no fault code: no main package of the module links faultkit (docs/architecture/fault-injection-strategy.md, section 2).
func TestTheReleaseBinariesLinkNoFaultkit(t *testing.T) {
	root := repoRoot(t)
	for _, main := range mainPackages(t, root) {
		for _, dep := range goList(t, root, "", "-deps", "-f", "{{.ImportPath}}", main) {
			if strings.Contains(dep, "/faultkit") {
				t.Errorf("the release build of %s links %s", main, dep)
			}
		}
	}
}

// The tag devtools is what brings the provider simulator in: without this the test above would pass for a binary that cannot simulate anything.
func TestTheDevtoolsBuildLinksTheProviderSimulator(t *testing.T) {
	root := repoRoot(t)
	for _, dep := range goList(t, root, "devtools", "-deps", "-f", "{{.ImportPath}}", modulePath+"cmd/robotelos") {
		if strings.HasSuffix(dep, "/faultkit/providerstub") {
			return
		}
	}
	t.Error("the devtools build of robotelos does not link faultkit/providerstub")
}

// The control agents are wrong on purpose (docs/architecture/robotelos-agent/PROPOSAL-EVAL-PLATFORM.md, section 6.5): no release binary carries them.
func TestTheReleaseBinariesLinkNoControlAgents(t *testing.T) {
	root := repoRoot(t)
	for _, main := range mainPackages(t, root) {
		for _, dep := range goList(t, root, "", "-deps", "-f", "{{.ImportPath}}", main) {
			if strings.Contains(dep, "/controlagents") {
				t.Errorf("the release build of %s links %s", main, dep)
			}
		}
	}
}

// Without this the test above would pass for a binary that has no controls command at all.
func TestTheDevtoolsBuildLinksTheControlAgents(t *testing.T) {
	root := repoRoot(t)
	for _, dep := range goList(t, root, "devtools", "-deps", "-f", "{{.ImportPath}}", modulePath+"cmd/robotelos") {
		if strings.HasSuffix(dep, "/runtime/internal/controlagents") {
			return
		}
	}
	t.Error("the devtools build of robotelos does not link runtime/internal/controlagents")
}

func TestManagementAndServerBinariesLinkNoKubernetesClients(t *testing.T) {
	root := repoRoot(t)
	for _, name := range []string{"robotelos", "robotelos-control-plane", "robotelos-data-plane", "robotelos-mcp-server"} {
		t.Run(name, func(t *testing.T) {
			for _, dep := range goList(t, root, "", "-mod=readonly", "-deps", modulePath+"cmd/"+name) {
				if dep == "sigs.k8s.io/controller-runtime" || strings.HasPrefix(dep, "sigs.k8s.io/controller-runtime/") ||
					strings.HasPrefix(dep, "k8s.io/client-go/") {
					t.Errorf("%s links Kubernetes client package %s", name, dep)
				}
			}
		})
	}
}

func TestPublicManagementClientLinksNoServer(t *testing.T) {
	for _, dep := range goList(t, repoRoot(t), "", "-mod=readonly", "-deps", modulePath+"platform", "./client/...", "./api/scopes", "./api/permissions") {
		if strings.HasPrefix(dep, modulePath+"runtime/") || strings.HasPrefix(dep, "github.com/jackc/pgx/") {
			t.Errorf("public management client links %s", dep)
		}
	}
}

func TestMCPServerLinksNoPersistence(t *testing.T) {
	for _, dep := range goList(t, repoRoot(t), "", "-mod=readonly", "-deps", modulePath+"cmd/robotelos-mcp-server") {
		if strings.HasPrefix(dep, "github.com/jackc/pgx/") || strings.HasPrefix(dep, modulePath+"runtime/internal/persistence/") {
			t.Errorf("MCP server links persistence package %s", dep)
		}
	}
}

func TestFleetAndOperatorDependenciesFollowOwnership(t *testing.T) {
	root := repoRoot(t)
	for name, forbidden := range map[string][]string{
		"robotelos-fleet-agent": {modulePath + "operator/internal/controller"},
		"robotelos-operator":    {modulePath + "operator/projector", modulePath + "fleet", modulePath + "fleetlink", modulePath + "releasestore", modulePath + "usagestore"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, dep := range goList(t, root, "", "-mod=readonly", "-deps", modulePath+"cmd/"+name) {
				for _, prefix := range forbidden {
					if dep == prefix || strings.HasPrefix(dep, prefix+"/") {
						t.Errorf("%s links %s across the fleet/operator boundary", name, dep)
					}
				}
			}
		})
	}
}
