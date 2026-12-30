// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"os"
	"path/filepath"
	"slices"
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
		modulePath + "runtime/internal/testsupport/platformtest",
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

// The released main of the mock is built, shipped in the tools archive with robotelos-arc and robotelos-chat, and built into its image
// (issue 529); the tooling main is not (the test above).
func TestGoreleaserBuildsTheReleasedMockAndTheDeveloperTools(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Builds []struct {
			ID     string   `yaml:"id"`
			Main   string   `yaml:"main"`
			Binary string   `yaml:"binary"`
			Goos   []string `yaml:"goos"`
			Goarch []string `yaml:"goarch"`
		} `yaml:"builds"`
		Archives []struct {
			ID           string   `yaml:"id"`
			IDs          []string `yaml:"ids"`
			NameTemplate string   `yaml:"name_template"`
		} `yaml:"archives"`
		Dockers []struct {
			ID        string            `yaml:"id"`
			IDs       []string          `yaml:"ids"`
			BuildArgs map[string]string `yaml:"build_args"`
		} `yaml:"dockers_v2"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	var cliOS, cliArch []string
	for _, b := range doc.Builds {
		if b.ID == "robotelos" {
			cliOS, cliArch = b.Goos, b.Goarch
		}
	}
	for _, name := range []string{"robotelos-arc", "robotelos-chat", "robotelos-mcpmock"} {
		found := false
		for _, b := range doc.Builds {
			if b.ID != name {
				continue
			}
			found = true
			if strings.Trim(strings.TrimPrefix(b.Main, "./"), "/") != "cmd/"+name || b.Binary != name {
				t.Errorf("build %s: main %q binary %q, want ./cmd/%s and %s", name, b.Main, b.Binary, name, name)
			}
			if !slices.Equal(b.Goos, cliOS) || !slices.Equal(b.Goarch, cliArch) {
				t.Errorf("build %s targets %v/%v, want the CLI's %v/%v", name, b.Goos, b.Goarch, cliOS, cliArch)
			}
		}
		if !found {
			t.Errorf(".goreleaser.yaml has no build %s", name)
		}
	}
	tools := false
	for _, a := range doc.Archives {
		if a.ID != "tools" {
			continue
		}
		tools = true
		if !slices.Equal(sortedSet(a.IDs), []string{"robotelos-arc", "robotelos-chat", "robotelos-mcpmock"}) {
			t.Errorf("archive tools holds %q, want robotelos-arc, robotelos-chat and robotelos-mcpmock", a.IDs)
		}
		if a.NameTemplate != "robotelos-tools_{{ .Version }}_{{ .Os }}_{{ .Arch }}" {
			t.Errorf("archive tools is named %q", a.NameTemplate)
		}
	}
	if !tools {
		t.Error(".goreleaser.yaml has no archive tools")
	}
	image := false
	for _, d := range doc.Dockers {
		if d.ID != "robotelos-mcpmock" {
			continue
		}
		image = true
		if !slices.Equal(d.IDs, []string{"robotelos-mcpmock"}) || d.BuildArgs["APP"] != "robotelos-mcpmock" {
			t.Errorf("dockers_v2 robotelos-mcpmock copies %q with APP=%q, want robotelos-mcpmock", d.IDs, d.BuildArgs["APP"])
		}
	}
	if !image {
		t.Error(".goreleaser.yaml has no dockers_v2 entry robotelos-mcpmock")
	}
}

// refersToMockToolingMain reports whether a GoReleaser main or dir value points at runtime/cmd/mcpmock,
// as "./runtime/cmd/mcpmock", "runtime/cmd/mcpmock/" or "./runtime/cmd/mcpmock/main.go".
func refersToMockToolingMain(value string) bool {
	v := strings.Trim(strings.TrimPrefix(filepath.ToSlash(value), "./"), "/")
	return v == mockToolingMain || strings.HasPrefix(v, mockToolingMain+"/")
}

// mockToolingMain is the tooling main of the mock MCP server; stale_paths_test.go requires that it exists.
const mockToolingMain = "runtime/cmd/mcpmock"

func TestRefersToMockToolingMain(t *testing.T) {
	for value, want := range map[string]bool{
		"./runtime/cmd/mcpmock":            true,
		"runtime/cmd/mcpmock/":             true,
		"./runtime/cmd/mcpmock/main.go":    true,
		"./cmd/robotelos-mcpmock":          false,
		"./runtime/cmd/mcpmockery":         false,
		"":                                 false,
		"./mcpmock/app/main.go":            false,
		"./cmd/robotelos-mcp-server":       false,
		"./runtime/cmd/mcpmock-other/x.go": false,
	} {
		if got := refersToMockToolingMain(value); got != want {
			t.Errorf("refersToMockToolingMain(%q) = %v, want %v", value, got, want)
		}
	}
}
