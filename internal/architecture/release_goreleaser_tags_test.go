// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// A release run pushes only the exact version as an image tag (ADR 0037, decision 19): X.Y and
// `latest` are moved by scripts/release-promote.sh after the smoke test, for a stable version only.
// .goreleaser.yaml lists four tag templates, IMAGE_TAG_1 to IMAGE_TAG_4, for every image. They are
// empty in a release run because .github/workflows/release.yml:230 runs `scripts/release-env.sh
// release <version>`, which exports IMAGE_TAG_1 = version and empty IMAGE_TAG_2 to IMAGE_TAG_4
// (scripts/release-env_test.sh:43-46 for a stable version, :58-59 for a release candidate).
// This test renders the templates with that environment and requires exactly [version].
//
// Not covered: that GoReleaser drops an empty tag. That is proven for snapshot runs (plan R8.5, CI job
// release-build) and is UNVERIFIED for a push run until release.yml has run once.

var (
	goreleaserEnvTag    = regexp.MustCompile(`\{\{-?\s*\.Env\.IMAGE_TAG_(\d+)\s*-?\}\}`)
	goreleaserImageIDs  = []string{"robotelos-control-plane", "robotelos-data-plane", "robotelos-fleet-agent", "robotelos-operator", "robotelos-mcp-server", "robotelos-migrate", "robotelos-mcpmock"}
	goreleaserBadTopKey = []string{"dockers", "docker_manifests"}
)

// goreleaserTagViolations returns one message per rule that the dockers_v2 section of the
// GoReleaser configuration data breaks for a release run of version.
func goreleaserTagViolations(data []byte, version string) []string {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return []string{"cannot parse the configuration: " + err.Error()}
	}
	var out []string
	for _, key := range goreleaserBadTopKey {
		if _, ok := doc[key]; ok {
			out = append(out, "top-level key "+key+" is not allowed: images belong in dockers_v2")
		}
	}
	entries, _ := doc["dockers_v2"].([]any)
	seen := map[string]bool{}
	for i, raw := range entries {
		entry, _ := raw.(map[string]any)
		id, _ := entry["id"].(string)
		if id == "" {
			out = append(out, fmt.Sprintf("dockers_v2 entry %d has no id", i))
			continue
		}
		seen[id] = true
		if !slices.Contains(goreleaserImageIDs, id) {
			out = append(out, "dockers_v2 entry "+id+" is not an expected image")
		}
		tags, _ := entry["tags"].([]any)
		var rendered []string
		for _, t := range tags {
			tag, _ := t.(string)
			got := goreleaserEnvTag.ReplaceAllStringFunc(tag, func(m string) string {
				if goreleaserEnvTag.FindStringSubmatch(m)[1] == "1" {
					return version
				}
				return ""
			})
			if strings.Contains(got, "{{") {
				out = append(out, fmt.Sprintf("dockers_v2 entry %s: tag %q uses a template other than IMAGE_TAG_n", id, tag))
				continue
			}
			if got = strings.TrimSpace(got); got != "" {
				rendered = append(rendered, got)
			}
		}
		if !slices.Equal(rendered, []string{version}) {
			out = append(out, fmt.Sprintf("dockers_v2 entry %s: tags %q render to %q, want only %q", id, tags, rendered, version))
		}
	}
	for _, id := range goreleaserImageIDs {
		if !seen[id] {
			out = append(out, "dockers_v2 entry "+id+" is missing")
		}
	}
	return out
}

func TestGoreleaserImageTagsAreOnlyTheVersion(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"0.1.0-rc.1", "0.1.0"} {
		for _, v := range goreleaserTagViolations(data, version) {
			t.Errorf("version %s: %s", version, v)
		}
	}
}

// goreleaserDoc builds a configuration with the seven expected images; tags replaces the tag lines of
// the image robotelos-migrate, and extra is appended at the top level.
func goreleaserDoc(tags []string, skipID, extra string) []byte {
	var b strings.Builder
	b.WriteString("version: 2\ndockers_v2:\n")
	for _, id := range goreleaserImageIDs {
		if id == skipID {
			continue
		}
		fmt.Fprintf(&b, "  - id: %s\n    tags:\n", id)
		list := []string{"{{ .Env.IMAGE_TAG_1 }}", "{{ .Env.IMAGE_TAG_2 }}", "{{ .Env.IMAGE_TAG_3 }}", "{{ .Env.IMAGE_TAG_4 }}"}
		if id == "robotelos-migrate" && tags != nil {
			list = tags
		}
		for _, tag := range list {
			fmt.Fprintf(&b, "      - %q\n", tag)
		}
	}
	b.WriteString(extra)
	return []byte(b.String())
}

func TestGoreleaserTagViolationsCases(t *testing.T) {
	const version = "0.1.0"
	t.Run("accepted", func(t *testing.T) {
		for name, tags := range map[string][]string{
			"default":          nil,
			"no spacing":       {"{{.Env.IMAGE_TAG_1}}", "{{.Env.IMAGE_TAG_2}}"},
			"trim marks":       {"{{- .Env.IMAGE_TAG_1 -}}", "{{- .Env.IMAGE_TAG_3 -}}"},
			"unset tags only":  {"{{ .Env.IMAGE_TAG_2 }}", "{{ .Env.IMAGE_TAG_1 }}"},
			"empty tag string": {"{{ .Env.IMAGE_TAG_1 }}", ""},
		} {
			if got := goreleaserTagViolations(goreleaserDoc(tags, "", ""), version); len(got) != 0 {
				t.Errorf("%s: unexpected violations: %v", name, got)
			}
		}
	})
	rejected := []struct {
		name  string
		data  []byte
		wants string // must appear in a violation
	}{
		{"literal latest", goreleaserDoc([]string{"{{ .Env.IMAGE_TAG_1 }}", "latest"}, "", ""), "robotelos-migrate"},
		{"literal X.Y", goreleaserDoc([]string{"{{ .Env.IMAGE_TAG_1 }}", "0.1"}, "", ""), "robotelos-migrate"},
		{"major minor template", goreleaserDoc([]string{"{{ .Env.IMAGE_TAG_1 }}", "{{ .Major }}.{{ .Minor }}"}, "", ""), "robotelos-migrate"},
		{"tag template", goreleaserDoc([]string{"{{ .Tag }}"}, "", ""), "robotelos-migrate"},
		{"version template", goreleaserDoc([]string{"{{ .Version }}"}, "", ""), "robotelos-migrate"},
		{"fifth tag", goreleaserDoc([]string{"{{ .Env.IMAGE_TAG_1 }}", "{{ .Env.IMAGE_TAG_2 }}", "{{ .Env.IMAGE_TAG_3 }}", "{{ .Env.IMAGE_TAG_4 }}", "extra"}, "", ""), "robotelos-migrate"},
		{"no tags at all", goreleaserDoc([]string{"{{ .Env.IMAGE_TAG_2 }}"}, "", ""), "robotelos-migrate"},
		{"wrong literal version", goreleaserDoc([]string{"0.0.9"}, "", ""), "robotelos-migrate"},
		{"top-level docker_manifests", goreleaserDoc(nil, "", "docker_manifests:\n  - name_template: x\n"), "docker_manifests"},
		{"top-level dockers", goreleaserDoc(nil, "", "dockers:\n  - id: x\n"), "dockers"},
		{"missing id", goreleaserDoc(nil, "robotelos-operator", ""), "robotelos-operator"},
		{"unparsable", []byte("dockers_v2: [\n"), "cannot parse"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			got := goreleaserTagViolations(tc.data, version)
			if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, tc.wants) }) {
				t.Errorf("want a violation naming %q, got %v", tc.wants, got)
			}
		})
	}
}
