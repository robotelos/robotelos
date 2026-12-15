// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The released mock MCP server has no database mode (issue 528): its binary links no database driver, no database
// fixtures and no package of the platform's planes or persistence. The database mode stays in runtime/cmd/mcpmock,
// the test build.
func TestTheReleasedMCPMockLinksNoDatabaseOrPlaneCode(t *testing.T) {
	forbidden := []string{
		"github.com/jackc/pgx/",
		modulePath + "runtime/internal/mcpmock/pgfixtures",
		modulePath + "runtime/internal/persistence",
		modulePath + "runtime/controlplane",
		modulePath + "runtime/internal/controlplane",
		modulePath + "runtime/dataplane",
	}
	deps := goList(t, repoRoot(t), "", "-mod=readonly", "-deps", modulePath+"cmd/robotelos-mcpmock")
	if len(deps) == 0 {
		t.Fatal("go list returned no dependencies for cmd/robotelos-mcpmock")
	}
	for _, dep := range deps {
		for _, prefix := range forbidden {
			if dep == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(dep, strings.TrimSuffix(prefix, "/")+"/") {
				t.Errorf("robotelos-mcpmock links %s", dep)
			}
		}
	}
}

// The tooling main of the mock, with its database mode, is never a release build.
func TestGoreleaserNeverBuildsTheMockToolingMain(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Builds []struct {
			ID   string `yaml:"id"`
			Main string `yaml:"main"`
			Dir  string `yaml:"dir"`
		} `yaml:"builds"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	if len(doc.Builds) == 0 {
		t.Fatal(".goreleaser.yaml has no builds; the check would pass for nothing")
	}
	for _, b := range doc.Builds {
		// A build can name the package in main or in dir, with or without ./ and a file name.
		if refersToMockToolingMain(b.Main) || refersToMockToolingMain(b.Dir) {
			t.Errorf("build %s releases runtime/cmd/mcpmock, the test build with the database mode", b.ID)
		}
	}
}

// refersToMockToolingMain reports whether a GoReleaser main or dir value points at runtime/cmd/mcpmock,
// as "./runtime/cmd/mcpmock", "runtime/cmd/mcpmock/" or "./runtime/cmd/mcpmock/main.go".
func refersToMockToolingMain(value string) bool {
	const tooling = "runtime/cmd/mcpmock"
	v := strings.Trim(strings.TrimPrefix(filepath.ToSlash(value), "./"), "/")
	return v == tooling || strings.HasPrefix(v, tooling+"/")
}

func TestRefersToMockToolingMain(t *testing.T) {
	for value, want := range map[string]bool{
		"./runtime/cmd/mcpmock":            true,
		"runtime/cmd/mcpmock/":             true,
		"./runtime/cmd/mcpmock/main.go":    true,
		"./cmd/robotelos-mcpmock":          false,
		"./runtime/cmd/mcpmockery":         false,
		"":                                 false,
		"./runtime/app/mcpmock/main.go":    false,
		"./cmd/robotelos-mcp-server":       false,
		"./runtime/cmd/mcpmock-other/x.go": false,
	} {
		if got := refersToMockToolingMain(value); got != want {
			t.Errorf("refersToMockToolingMain(%q) = %v, want %v", value, got, want)
		}
	}
}
