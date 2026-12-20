// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

func TestAgentInitDryRunAndAllProfilesAreRepositoryLocal(t *testing.T) {
	root := t.TempDir()
	command := newAgentInitCommand(&root)
	command.SetArgs([]string{"--agent", "all", "--dry-run", "--json"})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".robotelos", "agent-skills.json")); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote manifest: %v", err)
	}
	if !strings.Contains(output.String(), `"profiles"`) || !strings.Contains(output.String(), "copilot") {
		t.Fatalf("JSON preview did not list selected profiles: %s", output.String())
	}
	install := newAgentInitCommand(&root)
	install.SetArgs([]string{"--agent", "codex", "--agent", "claude-code", "--agent", "copilot"})
	install.SetOut(&bytes.Buffer{})
	if err := install.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		".agents/skills/robotelos-issue-workflow/SKILL.md",
		".claude/skills/robotelos-issue-workflow/SKILL.md",
		".github/skills/robotelos-issue-workflow/SKILL.md",
	} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Fatalf("profile skill %s not installed: %v", path, err)
		}
	}
}

func TestSkillsStatusAndRemovePreserveUserInstructions(t *testing.T) {
	root := t.TempDir()
	user := "# Existing instructions\nKeep this paragraph.\n"
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	init := newAgentInitCommand(&root)
	init.SetArgs([]string{"--agent", "codex"})
	init.SetOut(&bytes.Buffer{})
	if err := init.Execute(); err != nil {
		t.Fatal(err)
	}
	status := newAgentSkillsStatusCommand(&root)
	status.SetArgs([]string{"--json"})
	var output bytes.Buffer
	status.SetOut(&output)
	if err := status.Execute(); err != nil || !strings.Contains(output.String(), `"installed": true`) {
		t.Fatalf("skills status=%s error=%v", output.String(), err)
	}
	remove := newAgentSkillsRemoveCommand(&root)
	if err := remove.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil || !strings.HasPrefix(string(data), user) || strings.Contains(string(data), "robotelos-managed:issue-workflow") {
		t.Fatalf("remove changed user-authored instructions: err=%v content=%q", err, data)
	}
}

func TestAgentProfileDetectDoesNotInstall(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("user file"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := newAgentInitCommand(&root)
	command.SetArgs([]string{"--detect", "--json"})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "codex") || strings.Contains(output.String(), `"installed": true`) {
		t.Fatalf("profile detection output = %s", output.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".robotelos", "agent-skills.json")); !os.IsNotExist(err) {
		t.Fatalf("profile detection wrote manifest: %v", err)
	}
}

func TestFreshAgentWorkflowUsesRemotePlanWithoutLocalPlanFile(t *testing.T) {
	root := t.TempDir()
	install := newAgentInitCommand(&root)
	install.SetArgs([]string{"--agent", "codex"})
	install.SetOut(&bytes.Buffer{})
	if err := install.Execute(); err != nil {
		t.Fatal(err)
	}
	skill, err := os.ReadFile(filepath.Join(root, ".agents", "skills", "robotelos-issue-workflow", "SKILL.md"))
	if err != nil || !strings.Contains(string(skill), "plan show") || !strings.Contains(string(skill), "plan next") {
		t.Fatalf("installed skill does not direct a fresh agent to the canonical plan: err=%v", err)
	}

	issue := plan.GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: "Preserve all source records."}
	draft := plan.Draft{
		Objective:  "Import the source",
		Acceptance: []plan.Criterion{{ID: "AC-01", Text: "Preserve IDs", IssueText: "Preserve all source records.", State: plan.CriterionNotVerified, TaskIDs: []string{"T-01"}}},
		Tasks:      []plan.Task{{ID: "T-01", Title: "Import", State: plan.TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
	store := &commandPlanStore{issue: issue}
	clock := func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }
	initPlan := newPlanInitCommandWithStore(&root, func() plan.Store { return store }, clock)
	initPlan.SetArgs([]string{"--repo", "robotelos/robotelos", "--issue", "794", "--input", "-"})
	initPlan.SetIn(strings.NewReader(`{"objective":"Import the source","acceptanceCriteria":[{"id":"AC-01","text":"Preserve IDs","issueText":"Preserve all source records.","state":"not_verified","taskIds":["T-01"]}],"tasks":[{"id":"T-01","title":"Import","state":"pending","acceptanceIds":["AC-01"]}]}`))
	initPlan.SetOut(&bytes.Buffer{})
	if err := initPlan.Execute(); err != nil {
		t.Fatal(err)
	}
	if store.createCount != 1 || len(store.comments) != 1 {
		t.Fatalf("fake canonical store did not receive one managed plan: creates=%d comments=%d", store.createCount, len(store.comments))
	}

	payload, err := plan.BuildPayload(issue, draft, clock())
	if err != nil {
		t.Fatal(err)
	}
	digest, err := plan.PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	mutation := `{"operationId":"fresh-agent-start-task","kind":"task.state","targetId":"T-01","state":"in_progress"}`
	apply := newPlanApplyCommandWithStore(func() plan.Store { return store }, clock)
	apply.SetArgs([]string{"--repo", "robotelos/robotelos", "--issue", "794", "--expect-revision", "1", "--expect-digest", digest})
	apply.SetIn(strings.NewReader(mutation))
	apply.SetOut(&bytes.Buffer{})
	if err := apply.Execute(); err != nil {
		t.Fatal(err)
	}

	// Simulate resuming from another checkout: the plan is read from the fake
	// remote issue comment, not from a per-issue plan file in this directory.
	freshRoot := t.TempDir()
	next := newPlanNextCommandWithStore(func() plan.Store { return store })
	next.SetArgs([]string{"--repo", "robotelos/robotelos", "--issue", "794", "--json"})
	var output bytes.Buffer
	next.SetOut(&output)
	if err := next.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"state": "in_progress"`) {
		t.Fatalf("fresh checkout did not recover persisted task state: %s", output.String())
	}
	if _, err := os.Stat(filepath.Join(freshRoot, "plan-794.json")); !os.IsNotExist(err) {
		t.Fatalf("fresh checkout unexpectedly has a local plan file: %v", err)
	}
}
