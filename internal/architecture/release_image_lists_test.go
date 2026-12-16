// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The release images are listed in many places: the dockers_v2 entries of .goreleaser.yaml, the image lists of the
// release and snapshot scripts (and of their tests) and the provenance steps of .github/workflows/release.yml. A list
// that misses an image ships it unsigned, unattested or unchecked (issue 529). This test requires every list to name
// exactly the images of goreleaserImageIDs.
//
// Exempt on purpose: release_images in scripts/k8s-install.sh, the images the local Kubernetes install loads. It stays
// at six until the mock MCP server has a chart (issue 555); its name does not match the patterns below.

var (
	// IMAGES="a b c", images="a b c" and images=(a b c) at the start of a line.
	scriptImageList = regexp.MustCompile(`(?m)^\s*(?:IMAGES|images)=(?:"([^"]*)"|\(([^)]*)\))`)
	// for img in robotelos-a robotelos-b; do
	scriptImageLoop = regexp.MustCompile(`(?m)^\s*for img in (robotelos-[a-z-]+(?: robotelos-[a-z-]+)+); do`)
	// subject-name: ghcr.io/robotelos/<image> of an actions/attest-build-provenance step.
	workflowAttestSubject = regexp.MustCompile(`(?m)^\s*subject-name:\s*ghcr\.io/robotelos/([a-z0-9-]+)\s*$`)
)

func sortedSet(names []string) []string {
	out := slices.Clone(names)
	slices.Sort(out)
	return slices.Compact(out)
}

// scriptImageLists returns every image list in the text of a script, each sorted.
func scriptImageLists(text string) [][]string {
	var lists [][]string
	for _, m := range scriptImageList.FindAllStringSubmatch(text, -1) {
		lists = append(lists, sortedSet(strings.Fields(m[1]+" "+m[2])))
	}
	for _, m := range scriptImageLoop.FindAllStringSubmatch(text, -1) {
		lists = append(lists, sortedSet(strings.Fields(m[1])))
	}
	return lists
}

func TestScriptImageListsParse(t *testing.T) {
	text := "IMAGES=\"b a\"\n  images=(c d)\nrelease_images=(x y)\nfor img in robotelos-a robotelos-b; do\nfor c in robotelos-x robotelos-y; do\n# IMAGES=\"z\" is a comment\n"
	got := scriptImageLists(text)
	want := [][]string{{"a", "b"}, {"c", "d"}, {"robotelos-a", "robotelos-b"}}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("scriptImageLists = %q, want %q", got, want)
	}
}

func TestEveryReleaseImageListNamesTheSameImages(t *testing.T) {
	root := repoRoot(t)
	want := sortedSet(goreleaserImageIDs)

	data, err := os.ReadFile(filepath.Join(root, ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Dockers []struct {
			ID     string   `yaml:"id"`
			Images []string `yaml:"images"`
		} `yaml:"dockers_v2"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	var ids []string
	for _, d := range doc.Dockers {
		ids = append(ids, d.ID)
		if !slices.Equal(d.Images, []string{"ghcr.io/robotelos/" + d.ID}) {
			t.Errorf(".goreleaser.yaml dockers_v2 %s pushes %q, want only ghcr.io/robotelos/%s", d.ID, d.Images, d.ID)
		}
	}
	if got := sortedSet(ids); !slices.Equal(got, want) {
		t.Errorf(".goreleaser.yaml dockers_v2 ids are %q, want %q", got, want)
	}

	scripts, err := filepath.Glob(filepath.Join(root, "scripts", "*.sh"))
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, path := range scripts {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, got := range scriptImageLists(string(text)) {
			found++
			if !slices.Equal(got, want) {
				t.Errorf("scripts/%s lists the images %q, want %q", filepath.Base(path), got, want)
			}
		}
	}
	// 16 lists in the release and snapshot scripts and their tests when this test was written; fewer means the
	// patterns no longer find them and the check would pass for nothing.
	if found < 16 {
		t.Errorf("found %d image lists in scripts/*.sh, want at least 16: the patterns no longer match", found)
	}

	wf, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var attested []string
	for _, m := range workflowAttestSubject.FindAllStringSubmatch(string(wf), -1) {
		attested = append(attested, m[1])
	}
	if len(attested) != len(sortedSet(attested)) {
		t.Errorf("release.yml attests an image twice: %q", attested)
	}
	if got := sortedSet(attested); !slices.Equal(got, want) {
		t.Errorf("release.yml attests the provenance of %q, want %q", got, want)
	}
}
