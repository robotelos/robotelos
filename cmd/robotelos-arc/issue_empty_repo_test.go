// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestIssuesOfEveryKindCanBeDraftedInAnEmptyRepository(t *testing.T) {
	root := t.TempDir()
	kinds := map[string][]string{
		"epic":         {"outcome", "scope", "acceptanceCriteria"},
		"feature":      {"outcome", "scope", "acceptanceCriteria"},
		"story":        {"userStory", "acceptanceCriteria"},
		"task":         {"objective", "work", "verification"},
		"bug":          {"observed", "expected", "reproduction", "acceptanceCriteria"},
		"spike":        {"question", "timebox", "decisionOutput"},
		"e2e-scenario": {"scenarioId", "journey", "fixture", "assertions"},
	}
	run := func(kind string, extra ...string) (string, string, error) {
		args := []string{"issue", "create", "--root", root, "--repo", "owner/name", "--request-id", "empty-repo", "--type", kind, "--title", "A title", "--dry-run"}
		for _, section := range kinds[kind] {
			value := "text"
			if section == "acceptanceCriteria" {
				value = "AC-01: it works"
			}
			args = append(args, "--section", section+"="+value)
		}
		command := newRootCommand()
		var stdout, stderr bytes.Buffer
		command.SetOut(&stdout)
		command.SetErr(&stderr)
		command.SetArgs(append(args, extra...))
		err := command.Execute()
		return stdout.String(), stderr.String(), err
	}
	for kind := range kinds {
		body, note, err := run(kind)
		if err != nil || !strings.Contains(body, "robotelos-backlog:v1:begin") || !strings.Contains(note, "no specification") {
			t.Errorf("%s: err=%v note=%q body=%q", kind, err, note, body)
		}
	}
	_, _, err := run("epic", "--trace", `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}`)
	if err == nil || !strings.Contains(err.Error(), "has no specification") {
		t.Errorf("a page reference without pages: %v", err)
	}
}
