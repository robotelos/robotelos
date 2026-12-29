// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeliveryDriftMarksOnlyChangedRequirementsOutdated(t *testing.T) {
	root := t.TempDir()
	useShippedMetamodel(t, root)
	architecture := "architecture/arc/"
	requirements := architecture + "wiki/functional-requirements/"
	writeCommandFixture(t, root, architecture+"raw/sources/.gitkeep", nil)
	writeCommandFixture(t, root, architecture+"wiki/stakeholders/STK-001.md", []byte("---\nid: STK-001\ntype: stakeholder\ntitle: Buyer\n---\n"))
	writeCommandFixture(t, root, architecture+"wiki/building-blocks/BB-001.md", []byte("---\nid: BB-001\ntype: building-block\ntitle: Ordering\n---\n"))
	pages := map[string]string{
		"FR-001": "stereotype: use-case\nlevel: sea\nprimary-actor: '[[STK-001]]'\nscope-building-block: '[[BB-001]]'\n",
		"FR-002": "stereotype: agile\nlevel: story\nparent: ['[[FR-001]]']\n",
		"FR-003": "stereotype: agile\nlevel: story\n",
		"FR-004": "stereotype: agile\nlevel: story\n",
	}
	record := func(delivery map[string]string) {
		for id, fields := range pages {
			if state := delivery[id]; state != "" {
				fields += "delivery: " + state + " # reviewed\ndelivery-checked: 2026-10-28T10:00:00Z\n"
			}
			writeCommandFixture(t, root, requirements+id+".md", []byte("---\nid: "+id+"\ntype: functional-requirement\ntitle: Order\n"+fields+"---\n\ndelivery: this line is text.\n"))
		}
	}
	record(nil)
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Robotelos test")
	fixtureGit(t, root, "config", "user.email", "robotelos-test@example.invalid")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "add requirements")
	record(map[string]string{"FR-001": "partial", "FR-002": "implemented", "FR-003": "implemented"})
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "record delivery")

	drift := func(args ...string) (string, error) {
		var output bytes.Buffer
		command := newRootCommand()
		command.SetOut(&output)
		command.SetArgs(append([]string{"--root", root, "delivery", "drift"}, args...))
		err := command.Execute()
		return output.String(), err
	}
	output, err := drift()
	require.NoError(t, err)
	require.Contains(t, output, "checked 3 requirements, no delivery drift", "FR-004 has no delivery record")

	storyPath := filepath.Join(root, filepath.FromSlash(requirements+"FR-002.md"))
	story, err := os.ReadFile(storyPath)
	require.NoError(t, err)
	changed := string(story) + "Ship it safely.\n"
	require.NoError(t, os.WriteFile(storyPath, []byte(changed), 0o644))

	output, err = drift("FR-001")
	require.ErrorContains(t, err, "2 delivery records need attention")
	require.Contains(t, output, "FR-002: drift; compare with: git diff ", "a use case includes its stories")
	require.Contains(t, output, "FR-001: recheck the use case, outdated stories: FR-002")
	require.NotContains(t, output, "FR-003")
	unwritten, err := os.ReadFile(storyPath)
	require.NoError(t, err)
	require.Equal(t, changed, string(unwritten), "the default only reports")

	rechecked := strings.Replace(changed, "2026-10-28T10", "2026-12-28T10", 1)
	require.NoError(t, os.WriteFile(storyPath, []byte(rechecked), 0o644))
	output, err = drift("--write")
	require.Error(t, err)
	require.Contains(t, output, "not marked: the delivery record is not committed yet")
	kept, err := os.ReadFile(storyPath)
	require.NoError(t, err)
	require.Equal(t, rechecked, string(kept), "a new check that is not committed stays")
	require.NoError(t, os.WriteFile(storyPath, []byte(changed), 0o644))

	output, err = drift("--write")
	require.Error(t, err)
	require.Contains(t, output, "FR-002.md (marked outdated)")
	marked, err := os.ReadFile(storyPath)
	require.NoError(t, err)
	require.Equal(t, strings.Replace(changed, "delivery: implemented # reviewed", "delivery: outdated", 1), string(marked))

	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "mark outdated")
	output, err = drift("--write")
	require.Error(t, err, "the outdated mark is no new baseline")
	require.Contains(t, output, "FR-002: drift")
	require.NotContains(t, output, "marked outdated")

	_, err = drift("FR-999")
	require.ErrorContains(t, err, "unknown functional requirement")
}
