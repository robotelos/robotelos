// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/arcspec"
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

func TestAgentManagedContentPreview(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "AGENTS.md")
	userContent := "Private user instructions.\n"
	if err := os.WriteFile(path, []byte(userContent), 0o644); err != nil {
		t.Fatal(err)
	}
	init := newAgentInitCommand(&root)
	init.SetArgs([]string{"--agent", "codex", "--dry-run", "--diff", "--json"})
	var output bytes.Buffer
	init.SetOut(&output)
	if err := init.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); strings.Contains(got, strings.TrimSpace(userContent)) ||
		!strings.Contains(got, `"after":`) || !strings.Contains(got, "robotelos-managed:issue-workflow") ||
		!strings.Contains(got, ".robotelos/agent-skills.json") {
		t.Fatalf("unexpected preview: %s", got)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != "AGENTS.md" {
		t.Fatalf("preview created files or directories: %v, %v", entries, err)
	}
	install := newAgentInitCommand(&root)
	install.SetArgs([]string{"--agent", "codex"})
	install.SetOut(&bytes.Buffer{})
	if err := install.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	drift := bytes.Replace(data, []byte("robotelos-arc"), []byte("locally-edited-cli"), 1)
	if err := os.WriteFile(path, drift, 0o644); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	update := newAgentSkillsUpdateCommand(&root)
	update.SetArgs([]string{"--dry-run", "--diff"})
	update.SetOut(&output)
	if err := update.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); strings.Contains(got, "Private user instructions") ||
		!strings.Contains(got, "conflict AGENTS.md") ||
		!strings.Contains(got, "locally-edited-cli") || !strings.Contains(got, "robotelos-arc") {
		t.Fatalf("unexpected drift preview: %s", got)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, drift) {
		t.Fatalf("preview changed drifted file: %v", err)
	}
}

func TestAgentContentPreviewRequiresDryRun(t *testing.T) {
	root := t.TempDir()
	init := newAgentInitCommand(&root)
	init.SetArgs([]string{"--agent", "codex", "--diff"})
	if err := init.Execute(); err == nil || !strings.Contains(err.Error(), "requires --dry-run") {
		t.Fatalf("init --diff: %v", err)
	}
	update := newAgentSkillsUpdateCommand(&root)
	update.SetArgs([]string{"--diff"})
	if err := update.Execute(); err == nil || !strings.Contains(err.Error(), "requires --dry-run") {
		t.Fatalf("skills update --diff: %v", err)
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
	root, freshRoot := t.TempDir(), writeSpecCommandFixture(t)
	installFixtureAgent(t, root, "codex", ".agents", "AGENTS.md")
	issue := plan.GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: "Preserve all source records.\n" + snapshotTraceBody("")}
	store := &commandPlanStore{issue: issue}
	newStore := func() plan.Store { return store }
	clock := func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }
	draft := plan.Draft{
		Objective:  "Import the source",
		Acceptance: []plan.Criterion{{ID: "AC-01", Text: "Preserve IDs", IssueText: "Preserve all source records.", State: plan.CriterionNotVerified, TaskIDs: []string{"T-01"}, Checks: []string{"trace-goal"}}},
		Tasks:      []plan.Task{{ID: "T-01", Title: "Import", State: plan.TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
	input, err := json.Marshal(draft)
	if err != nil {
		t.Fatal(err)
	}
	scope := []string{"--repo", issue.Repository, "--issue", strconv.Itoa(issue.Number)}
	initPlan := newPlanInitCommandWithStore(&root, newStore, clock)
	initPlan.SetArgs(scope)
	initPlan.SetIn(bytes.NewReader(input))
	initPlan.SetOut(&bytes.Buffer{})
	if err := initPlan.Execute(); err != nil {
		t.Fatal(err)
	}
	if store.createCount != 1 || len(store.comments) != 1 {
		t.Fatalf("expected one canonical comment: creates=%d comments=%d", store.createCount, len(store.comments))
	}
	apply := func(mutation plan.Mutation) {
		t.Helper()
		payload, err := plan.ParseComment(store.comments[0].Body)
		if err != nil {
			t.Fatal(err)
		}
		digest, err := plan.PayloadDigest(payload)
		if err != nil {
			t.Fatal(err)
		}
		input, err := json.Marshal(mutation)
		if err != nil {
			t.Fatal(err)
		}
		cmd := newPlanApplyCommandWithStore(newStore, clock)
		cmd.SetArgs(append(append([]string{}, scope...), "--expect-revision", strconv.Itoa(payload.Revision), "--expect-digest", digest))
		cmd.SetIn(bytes.NewReader(input))
		cmd.SetOut(&bytes.Buffer{})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	apply(plan.Mutation{OperationID: "start-task", Kind: "task.state", TargetID: "T-01", State: plan.TaskInProgress})
	installFixtureAgent(t, freshRoot, "claude-code", ".claude", "CLAUDE.md")
	next := newPlanNextCommandWithStore(newStore)
	next.SetArgs(append(append([]string{}, scope...), "--json"))
	var output bytes.Buffer
	next.SetOut(&output)
	if err := next.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"state": "in_progress"`) {
		t.Fatalf("fresh checkout did not recover persisted task state: %s", output.String())
	}
	verifyFixtureIssueTrace(t, freshRoot, issue, clock)
	commit := strings.Repeat("a", 40)
	stamp := clock().Format(time.RFC3339)
	apply(plan.Mutation{OperationID: "checkpoint", Kind: "checkpoint.set", Checkpoint: &plan.Checkpoint{Commit: commit, ObservedAt: stamp}})
	apply(plan.Mutation{OperationID: "trace-result", Kind: "evidence.add", Evidence: &plan.Evidence{
		ID: "E-TRACE", Kind: "test", Reference: "Successful local fixture CLI trace for GOAL-001", Result: "passed", CheckID: "trace-goal", AcceptanceIDs: []string{"AC-01"}, CodeRevision: commit, ObservedAt: stamp,
	}})
	apply(plan.Mutation{OperationID: "complete-task", Kind: "task.state", TargetID: "T-01", State: plan.TaskDone, Value: "Trace fixture passed, see E-TRACE."})
	apply(plan.Mutation{OperationID: "verify-criterion", Kind: "acceptance.state", TargetID: "AC-01", State: plan.CriterionPassed, Value: "E-TRACE"})
	gate := newPlanNextCommandWithStore(newStore)
	gate.SetArgs(append(append([]string{}, scope...), "--json", "--require-ready"))
	output.Reset()
	gate.SetOut(&output)
	if err := gate.Execute(); err != nil || !strings.Contains(output.String(), `"ready": true`) {
		t.Fatalf("verified fixture is not ready: %v, output=%s", err, output.String())
	}
	body := store.comments[0].Body
	if !strings.Contains(body, "- [x] **T-01**") || !strings.Contains(body, "- [x] **AC-01**") || store.createCount != 1 {
		t.Fatal("canonical checklist did not reflect the verified work")
	}
	if _, err := os.Stat(filepath.Join(freshRoot, ".cache", "robotelos-arc", "plans")); !os.IsNotExist(err) {
		t.Fatalf("fresh checkout unexpectedly has local plan state: %v", err)
	}
}

func installFixtureAgent(t *testing.T, root, profile, directory, entrypoint string) {
	t.Helper()
	install := newAgentInitCommand(&root)
	install.SetArgs([]string{"--agent", profile})
	install.SetOut(&bytes.Buffer{})
	if err := install.Execute(); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(directory, "skills", "robotelos-issue-workflow", "SKILL.md")
	entry, err := os.ReadFile(filepath.Join(root, entrypoint))
	if err != nil || !bytes.Contains(entry, []byte(filepath.ToSlash(skillPath))) {
		t.Fatalf("entry point for %s does not reference its installed skill: %v", profile, err)
	}
	skill, err := os.ReadFile(filepath.Join(root, skillPath))
	if err != nil || !bytes.Contains(skill, []byte("plan show")) || !bytes.Contains(skill, []byte("--require-ready --json")) {
		t.Fatalf("installed skill for %s does not direct the agent to the canonical plan: %v", profile, err)
	}
}

func verifyFixtureIssueTrace(t *testing.T, outputRoot string, issue plan.GitHubIssue, clock func() time.Time) {
	t.Helper()
	const catalogFile = "architecture/backlog/v1/template-catalog.yaml"
	for _, path := range []string{catalogFile, "architecture/backlog/v1/trace-payload.schema.json", "architecture/backlog/v1/snapshot.schema.json"} {
		data, err := os.ReadFile(filepath.Join("..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		writeCommandFixture(t, outputRoot, path, data)
	}
	catalog := filepath.Join(outputRoot, catalogFile)
	model, err := arcspec.LoadModel(filepath.Join(outputRoot, "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	remote := snapshotRemoteIssue(issue.Number, "Migration fixture", nil)
	remote.URL = "https://github.com/" + issue.Repository + "/issues/" + strconv.Itoa(issue.Number)
	remote.Body = issue.Body
	snapshot, err := arcspec.BuildIssueSnapshot(catalog, model, issue.Repository, clock().Format(time.RFC3339), "state=all", 1, true, nil, []arcspec.RemoteIssue{remote})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	snapshotPath := filepath.Join(outputRoot, "trace-snapshot.json")
	if err := os.WriteFile(snapshotPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := newIssueTraceCommand(&outputRoot, clock)
	cmd.SetArgs([]string{"--snapshot", snapshotPath, "--issue", strconv.Itoa(issue.Number)})
	var output bytes.Buffer
	cmd.SetOut(&output)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var result issueTraceResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil || !result.Complete || result.Stale || len(result.Edges) != 1 || result.Edges[0].SpecID != "GOAL-001" {
		t.Fatalf("fresh agent trace result = %+v, error=%v", result, err)
	}
}

func TestDoctorAsksGitHubInsteadOfTheStoredLogin(t *testing.T) {
	gh := filepath.Join(t.TempDir(), "gh")
	// Like a cloud session: "auth status" fails although the token works.
	if err := os.WriteFile(gh, []byte("#!/bin/sh\n[ \"$1 $2\" = \"api rate_limit\" ]\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for gh is a shell script")
	}
	if !githubReachable(t.Context(), gh) {
		t.Fatal("a working token was reported as not authenticated")
	}
	if err := os.WriteFile(gh, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if githubReachable(t.Context(), gh) {
		t.Fatal("a refused token was reported as authenticated")
	}
}
