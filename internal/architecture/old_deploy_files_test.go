// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The combined runtime image and the old gateway image are retired (ADR 0037, decision 16; plan item
// R4.8). The release path and the Helm charts replace their Dockerfiles and example manifests, so nothing
// may bring them back or point at them.
//
// The strings are built from fragments so that this source does not contain them.
const (
	oldRuntimeDir = "deploy/" + "runtime"
	oldGatewayDir = "deploy/" + "gateway"

	retiredRuntimeTag = "robotelos-" + "runtime:dev"
	retiredGatewayTag = "robotelos-" + "gateway:dev"
)

var retiredDeployPaths = []string{
	oldRuntimeDir + "/Dockerfile",
	oldRuntimeDir + "/README.md",
	oldRuntimeDir + "/k8s",
	oldGatewayDir + "/Dockerfile",
	oldGatewayDir + "/k8s",
}

// retiredReferences are strings no tracked or new file may contain, outside the historical records.
// deploy/gateway/README.md itself stays: it documents the static token file ADR 0005 and 0016 cite.
var retiredReferences = []string{
	oldRuntimeDir + "/Dockerfile",
	oldGatewayDir + "/Dockerfile",
	oldRuntimeDir + "/k8s",
	oldGatewayDir + "/k8s",
	retiredRuntimeTag,
	retiredGatewayTag,
}

// historicalRecords may name the retired files: decisions and the plan describe what was removed.
// The list is exact; add nothing to it to make a check pass.
var historicalRecords = []string{
	"docs/adr/",
	"docs/architecture/release-and-publishing-plan.md",
}

func TestRetiredDeployFilesStayGone(t *testing.T) {
	root := repoRoot(t)
	for _, p := range retiredDeployPaths {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err == nil {
			t.Errorf("%s exists; it was retired with the combined runtime image (ADR 0037, decision 16)", p)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "deploy", "app", "Dockerfile")); err != nil {
		t.Errorf("deploy/app/Dockerfile is kept for make image-%%: %v", err)
	}
}

// dependabotDockerDirs returns the directories of the docker ecosystem entries.
func dependabotDockerDirs(t *testing.T, data []byte) []string {
	t.Helper()
	var cfg struct {
		Updates []struct {
			Ecosystem   string   `yaml:"package-ecosystem"`
			Directory   string   `yaml:"directory"`
			Directories []string `yaml:"directories"`
		} `yaml:"updates"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("dependabot.yml does not parse: %v", err)
	}
	var dirs []string
	for _, u := range cfg.Updates {
		if u.Ecosystem != "docker" {
			continue
		}
		if u.Directory != "" {
			dirs = append(dirs, u.Directory)
		}
		dirs = append(dirs, u.Directories...)
	}
	return dirs
}

func TestDependabotNamesNoRetiredDirectory(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		bad  []string
	}{
		{"re-added gateway", "updates:\n- package-ecosystem: docker\n  directories: [/deploy/app, /" + oldGatewayDir + "]\n", []string{"/" + oldGatewayDir}},
		{"re-added runtime", "updates:\n- package-ecosystem: docker\n  directory: /" + oldRuntimeDir + "\n", []string{"/" + oldRuntimeDir}},
		{"clean", "updates:\n- package-ecosystem: docker\n  directories: [/deploy/app]\n", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := retiredDirsIn(dependabotDockerDirs(t, []byte(c.yaml))); strings.Join(got, ",") != strings.Join(c.bad, ",") {
				t.Fatalf("retired directories = %v, want %v", got, c.bad)
			}
		})
	}

	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "dependabot.yml"))
	if err != nil {
		t.Fatal(err)
	}
	dirs := dependabotDockerDirs(t, data)
	for _, d := range retiredDirsIn(dirs) {
		t.Errorf(".github/dependabot.yml still lists %s", d)
	}
	found := false
	for _, d := range dirs {
		found = found || d == "/deploy/app"
	}
	if !found {
		t.Error(".github/dependabot.yml must keep /deploy/app")
	}
}

func retiredDirsIn(dirs []string) []string {
	var out []string
	for _, d := range dirs {
		if d == "/"+oldGatewayDir || d == "/"+oldRuntimeDir {
			out = append(out, d)
		}
	}
	return out
}

// refersTo reports whether data refers to the retired string ref. The retired gateway tag is also the start
// of the token audience "<base>:<environment>:<fleet id>", so an occurrence of it followed by ":" is not a
// reference. Every occurrence is checked.
func refersTo(data []byte, ref string) bool {
	if ref != retiredGatewayTag {
		return bytes.Contains(data, []byte(ref))
	}
	// The first piece precedes the first occurrence; each later piece is what follows one.
	for _, after := range bytes.Split(data, []byte(ref))[1:] {
		if !bytes.HasPrefix(after, []byte(":")) {
			return true
		}
	}
	return false
}

func TestRefersToRetiredImageTags(t *testing.T) {
	audience := retiredGatewayTag + ":stg:fleet"
	cases := []struct {
		name string
		data string
		ref  string
		want bool
	}{
		{"bare at end of file", "image: " + retiredGatewayTag, retiredGatewayTag, true},
		{"bare before space", retiredGatewayTag + " up", retiredGatewayTag, true},
		{"bare before quote", `"` + retiredGatewayTag + `"`, retiredGatewayTag, true},
		{"bare before newline", retiredGatewayTag + "\n", retiredGatewayTag, true},
		{"audience form", `aud: "` + audience + `"`, retiredGatewayTag, false},
		{"audience form first, bare tag later", audience + "\nimage: " + retiredGatewayTag + "\n", retiredGatewayTag, true},
		{"runtime tag stays strict", retiredRuntimeTag + ":x", retiredRuntimeTag, true},
		{"absent", "nothing here", retiredGatewayTag, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := refersTo([]byte(c.data), c.ref); got != c.want {
				t.Fatalf("refersTo(%q) = %v, want %v", c.data, got, c.want)
			}
		})
	}
}

func TestNothingReferencesRetiredDeployFiles(t *testing.T) {
	root := repoRoot(t)
	for _, f := range listedFiles(t, root) {
		skip := false
		for _, h := range historicalRecords {
			if f == h || (strings.HasSuffix(h, "/") && strings.HasPrefix(f, h)) {
				skip = true
			}
		}
		if skip {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			continue // deleted in the working tree, or binary
		}
		if matchesPinnedArchive(f, data, importedADRArchive, importedADRArchiveDigest) {
			continue
		}
		for _, ref := range retiredReferences {
			if refersTo(data, ref) {
				t.Errorf("%s refers to %s", f, ref)
			}
		}
	}
}
