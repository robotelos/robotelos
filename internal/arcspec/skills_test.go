// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"
)

var (
	// A name in bold or backticks, followed by the word "skill".
	skillReference = regexp.MustCompile("(?:\\*\\*|`)([a-z][a-z0-9-]*)(?:\\*\\*|`)\\s+skill\\b")
	skillPath      = regexp.MustCompile("`((?:\\.claude|\\.agents)/skills/[A-Za-z0-9._/-]*SKILL\\.md)`")
	skillName      = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// An agent that is told to use a skill that is not installed skips it without
// an error. So the names in the workflows and the installed skills must agree.
func TestArchitectureSkillsMatchTheWorkflowsThatNameThem(t *testing.T) {
	root := filepath.Join("..", "..", "architecture", "arc")
	skills, err := filepath.Glob(filepath.Join(root, ".agents", "skills", "*", "SKILL.md"))
	require.NoError(t, err)
	require.NotEmpty(t, skills)
	installed := make(map[string]bool, len(skills))
	for _, path := range skills {
		name := filepath.Base(filepath.Dir(path))
		installed[name] = true
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		block, _, found := splitFrontmatter(content)
		require.True(t, found, path)
		var metadata struct {
			Name        string `yaml:"name"`
			Description string `yaml:"description"`
		}
		require.NoError(t, yaml.Unmarshal(block, &metadata), path)
		require.Equal(t, name, metadata.Name, "a skill is addressed by its folder name")
		require.Regexp(t, skillName, metadata.Name)
		require.NotEmpty(t, metadata.Description, path)

		// Claude Code reads only .claude/skills. A copy there could drift.
		target, err := os.Readlink(filepath.Join(root, ".claude", "skills", name))
		require.NoError(t, err)
		require.Equal(t, "../../.agents/skills/"+name, filepath.ToSlash(target))
	}
	links, err := os.ReadDir(filepath.Join(root, ".claude", "skills"))
	require.NoError(t, err)
	for _, link := range links {
		require.True(t, installed[link.Name()], "link to a missing skill: %s", link.Name())
	}

	documents, err := filepath.Glob(filepath.Join(root, "_system", "workflows", "*.md"))
	require.NoError(t, err)
	require.NotEmpty(t, documents)
	named := make(map[string]bool)
	for _, path := range append(append(documents, filepath.Join(root, "AGENTS.md")), skills...) {
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		for _, match := range skillReference.FindAllSubmatch(content, -1) {
			named[string(match[1])] = true
			require.True(t, installed[string(match[1])], "%s names the missing skill %s", path, match[1])
		}
		for _, match := range skillPath.FindAllSubmatch(content, -1) {
			require.FileExists(t, filepath.Join(root, filepath.FromSlash(string(match[1]))), path)
		}
	}
	require.True(t, named["grill-requirements"], "the workflows no longer name the skill that gates every capture")

	claude, err := os.ReadFile(filepath.Join(root, "CLAUDE.md"))
	require.NoError(t, err)
	require.Regexp(t, `(?m)^@AGENTS\.md\s*$`, string(claude))
}
