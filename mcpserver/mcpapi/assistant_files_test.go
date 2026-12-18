// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// assistantToolName finds what reads as a tool name in the prose of the assistant. fetch_skill, the
// planned tool that is not registered yet, has none of these prefixes.
var assistantToolName = regexp.MustCompile(`\b(?:create|list|get|update|delete)_[a-z0-9_]+`)

func TestTheAssistantFilesNameOnlyRegisteredTools(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	for _, tool := range listed.Tools {
		registered[tool.Name] = true
	}

	root := repo.Path(t, "assistant")
	read := func(path string) string {
		t.Helper()
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	check := func(source string, names []string) {
		t.Helper()
		for _, name := range names {
			if !registered[name] {
				t.Errorf("%s names %q, which is not a registered tool", source, name)
			}
		}
	}
	check("prompt.md", assistantToolName.FindAllString(read(filepath.Join(root, "prompt.md")), -1))

	dirs, err := filepath.Glob(filepath.Join(root, "skills", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Fatal("no skill found")
	}
	for _, dir := range dirs {
		skill := filepath.Base(dir)
		var manifest struct {
			Tools []string `json:"tools"`
		}
		if err := json.Unmarshal([]byte(read(filepath.Join(dir, "skill.json"))), &manifest); err != nil {
			t.Fatalf("%s/skill.json: %v", skill, err)
		}
		instructions := read(filepath.Join(dir, "instructions.md"))
		linked := linkedTools(instructions)
		if len(manifest.Tools) == 0 || len(linked) == 0 {
			t.Errorf("%s: %d tools in skill.json, %d linked in instructions.md", skill, len(manifest.Tools), len(linked))
		}
		check(skill+"/skill.json", manifest.Tools)
		check(skill+"/instructions.md linked tools", linked)
		check(skill+"/instructions.md", assistantToolName.FindAllString(instructions, -1))

		declared := slices.Compact(slices.Sorted(slices.Values(manifest.Tools)))
		slices.Sort(linked)
		if linked = slices.Compact(linked); !slices.Equal(declared, linked) {
			t.Errorf("%s: skill.json has %v, instructions.md links %v", skill, declared, linked)
		}
	}
}

// linkedTools reads the "- Label: tool, tool" lines below the "Linked MCP tools" heading.
func linkedTools(instructions string) []string {
	_, section, found := strings.Cut(strings.ReplaceAll(instructions, "\r\n", "\n"), "Linked MCP tools")
	if !found {
		return nil
	}
	section, _, _ = strings.Cut(section, "\n\n")
	var names []string
	for _, line := range strings.Split(section, "\n")[1:] {
		_, list, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		for name := range strings.SplitSeq(list, ",") {
			names = append(names, strings.TrimSpace(name))
		}
	}
	return names
}
