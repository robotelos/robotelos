// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

const (
	planTaskScope      = "- [ ] Build it"
	planTaskCommentURL = "https://github.com/acme/repo/issues/7#issuecomment-1"
)

// planIssueStore holds one issue and its plan comment in memory.
type planIssueStore struct {
	body, comment string
	author        string // of the plan comment; "me" when empty
	patchErr      error
	lostPatch     bool
	patches       int
}

func (*planIssueStore) AuthenticatedUser(context.Context) (string, error) { return "me", nil }

func (store *planIssueStore) GetIssue(_ context.Context, repository string, number int) (plan.GitHubIssue, error) {
	return plan.GitHubIssue{Repository: repository, Number: number, Body: store.body, UpdatedAt: "2026-12-19T12:00:00Z"}, nil
}

func (store *planIssueStore) ListIssueComments(context.Context, string, int) ([]plan.GitHubComment, error) {
	if store.comment == "" {
		return nil, nil
	}
	return []plan.GitHubComment{{ID: 1, Author: cmp.Or(store.author, "me"), Body: store.comment, URL: planTaskCommentURL}}, nil
}

func (store *planIssueStore) CreateIssueComment(context.Context, string, int, string) (plan.GitHubComment, error) {
	return plan.GitHubComment{}, errors.New("unexpected comment create")
}

func (store *planIssueStore) EditIssueComment(_ context.Context, _ string, id int64, body string) (plan.GitHubComment, error) {
	store.comment = body
	return plan.GitHubComment{ID: id, Author: "me", Body: body, URL: planTaskCommentURL}, nil
}

func (store *planIssueStore) readIssue(_ context.Context, repository string, number int) (backlogIssue, error) {
	return backlogIssue{ID: 70, Number: number, Body: store.body, URL: "https://github.com/" + repository + "/issues/7"}, nil
}

func (store *planIssueStore) patchIssueBody(_ context.Context, _ string, _ int, body string) error {
	store.patches++
	if !store.lostPatch {
		store.body = body
	}
	return store.patchErr
}

func newPlanIssueStore(t *testing.T) *planIssueStore {
	t.Helper()
	payload := plan.Payload{
		Marker: "robotelos-implementation-plan", SchemaVersion: 5, ReceiptEpoch: 3, Revision: 1,
		PlanID: strings.Repeat("a", 64), DraftDigest: strings.Repeat("b", 64), IssueDigest: plan.IssueBodyDigest(planTaskScope),
		Repository: "acme/repo", IssueNumber: 7, IssueUpdatedAt: "2026-12-19T12:00:00Z", UpdatedAt: "2026-12-19T12:00:00Z",
		Objective:  "Build it",
		Acceptance: []plan.Criterion{{ID: "AC-01", Text: "It works", IssueText: "It works", State: plan.CriterionNotVerified, TaskIDs: []string{"T-001"}}},
		Tasks:      []plan.Task{{ID: "T-001", Title: "Build", State: plan.TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
	comment, err := plan.Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &planIssueStore{body: planTaskScope, comment: comment}
}

func runPlanStoreCommand(store *planIssueStore, build func(func() planStores) *cobra.Command, args ...string) (string, error) {
	command := build(func() planStores { return planStores{plan: store, body: store} })
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&output)
	command.SetArgs(append(args, "--repo", "acme/repo", "--issue", "7"))
	err := command.Execute()
	return output.String(), err
}

func planTaskCommand(newStores func() planStores) *cobra.Command {
	return newPlanTaskCommand(newStores, func() time.Time { return time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC) })
}

func TestPlanTaskCommandsUpdateThePlanAndAPublishedStatus(t *testing.T) {
	store := newPlanIssueStore(t)
	if output, err := runPlanStoreCommand(store, planTaskCommand, "start", "--task", "T-001"); err != nil || store.patches != 0 || !strings.Contains(output, `"state": "in_progress"`) {
		t.Fatalf("start: %s, %v; an issue without a status block was changed %d times", output, err, store.patches)
	}
	if output, err := runPlanStoreCommand(store, newPlanPublishCommand, "--done", "Build it"); err != nil || !strings.Contains(output, `"status": "published"`) || !strings.HasSuffix(store.body, "- [x] Build it") {
		t.Fatalf("publish: %s, %v, body %q", output, err, store.body)
	}
	if output, err := runPlanStoreCommand(store, newPlanPublishCommand); err != nil || !strings.Contains(output, `"status": "unchanged"`) || store.patches != 1 {
		t.Fatalf("repeated publish: %s, %v, patches %d", output, err, store.patches)
	}
	if output, err := runPlanStoreCommand(store, planTaskCommand, "add", "--title", "Document it", "--acceptance", "AC-01", "--depends-on", "T-001"); err != nil || !strings.Contains(output, `"task": "T-002"`) {
		t.Fatalf("add: %s, %v", output, err)
	}
	if output, err := runPlanStoreCommand(store, planTaskCommand, "done", "--task", "T-001", "--proof", "commit abc"); err != nil || !strings.Contains(output, `"statusPublished": true`) {
		t.Fatalf("done: %s, %v", output, err)
	}
	if output, err := runPlanStoreCommand(store, planTaskCommand, "block", "--task", "T-002", "--reason", "waits for review"); err != nil {
		t.Fatalf("block: %s, %v", output, err)
	}
	for _, want := range []string{"**Tasks: 1 of 2 done**", "- [x] **T-001** Build\n", "- [ ] **T-002** Document it _(blocked)_", "- [x] Build it"} {
		if !strings.Contains(store.body, want) {
			t.Errorf("missing %q in %s", want, store.body)
		}
	}
}

func TestPlanTaskAndPublishReportFailedWrites(t *testing.T) {
	store := newPlanIssueStore(t)
	for _, args := range [][]string{{"start"}, {"done", "--task", "T-001"}, {"block", "--task", "T-001"}, {"add", "--title", "x"}, {"start", "--task", "T-009"}} {
		if output, err := runPlanStoreCommand(store, planTaskCommand, args...); err == nil {
			t.Errorf("%v was accepted: %s", args, output)
		}
	}
	if output, err := runPlanStoreCommand(store, newPlanPublishCommand, "--dry-run"); err != nil || store.patches != 0 || !strings.Contains(output, "Acceptance criteria: 0 of 1 met") {
		t.Fatalf("preview: %s, %v, patches %d", output, err, store.patches)
	}
	store.patchErr = errors.New("connection dropped after patch")
	if output, err := runPlanStoreCommand(store, newPlanPublishCommand); err != nil {
		t.Fatalf("a write that landed was not recovered: %s, %v", output, err)
	}
	store.lostPatch = true
	if output, err := runPlanStoreCommand(store, planTaskCommand, "start", "--task", "T-001"); err == nil || !strings.Contains(err.Error(), "the plan is saved") || !strings.Contains(output, `"state": "in_progress"`) {
		t.Fatalf("lost status write: %s, %v", output, err)
	}
	store.comment = ""
	if _, err := runPlanStoreCommand(store, newPlanPublishCommand); err == nil || !strings.Contains(err.Error(), "no managed plan") {
		t.Fatalf("missing plan error = %v", err)
	}
}

func TestPlanTaskAddRefusesARepeatedTitle(t *testing.T) {
	store := newPlanIssueStore(t)
	add := []string{"add", "--title", "Document it", "--acceptance", "AC-01"}
	if output, err := runPlanStoreCommand(store, planTaskCommand, add...); err != nil {
		t.Fatalf("add: %s, %v", output, err)
	}
	if output, err := runPlanStoreCommand(store, planTaskCommand, add...); err == nil || !strings.Contains(err.Error(), "T-002 already has this title") {
		t.Fatalf("retry added the task again: %s, %v", output, err)
	}
	if output, err := runPlanStoreCommand(store, planTaskCommand, append(add, "--task", "T-003")...); err != nil {
		t.Fatalf("an explicit ID was refused: %s, %v", output, err)
	}
}

func TestPlanPublishRefusesThePlanOfAnotherUser(t *testing.T) {
	store := newPlanIssueStore(t)
	store.author = "mallory"
	if output, err := runPlanStoreCommand(store, newPlanPublishCommand); err == nil || store.patches != 0 || !strings.Contains(err.Error(), "mallory") {
		t.Fatalf("published a foreign plan: %s, %v, patches %d", output, err, store.patches)
	}
}

// Two coding agents hand over through the issue alone: the second one starts without a chat history or a local plan,
// sees what is done, blocked and left with the branch to continue on, and is not offered what the first one finished.
func TestSecondAgentResumesDoneBlockedAndRemainingWork(t *testing.T) {
	store := &commandPlanStore{issue: plan.GitHubIssue{Repository: "acme/repo", Number: 7, Body: "It works."}}
	newStore := func() plan.Store { return store }
	clock := func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	scope := []string{"--repo", "acme/repo", "--issue", "7"}
	run := func(command *cobra.Command, input any, args ...string) (string, error) {
		t.Helper()
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		command.SetIn(bytes.NewReader(data))
		command.SetOut(&output)
		command.SetErr(&output)
		command.SetArgs(append(args, scope...))
		err = command.Execute()
		return output.String(), err
	}
	must := func(output string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatalf("%v: %s", err, output)
		}
		return output
	}
	stores := func() planStores { return planStores{plan: store, body: &planIssueStore{body: store.issue.Body}} }

	firstCheckout := t.TempDir()
	draft := plan.Draft{
		Objective:  "Build it",
		Acceptance: []plan.Criterion{{ID: "AC-01", Text: "It works", IssueText: "It works.", State: plan.CriterionNotVerified, TaskIDs: []string{"T-001", "T-002", "T-003"}}},
	}
	for i, title := range []string{"Build", "Deploy", "Document"} {
		draft.Tasks = append(draft.Tasks, plan.Task{ID: "T-00" + strconv.Itoa(i+1), Title: title, State: plan.TaskPending, AcceptanceIDs: []string{"AC-01"}})
	}
	must(run(newPlanInitCommandWithStore(&firstCheckout, newStore, clock), draft))
	must(run(planTaskCommand(stores), nil, "start", "--task", "T-001"))
	must(run(planTaskCommand(stores), nil, "done", "--task", "T-001", "--proof", "go test ./... passed"))
	must(run(planTaskCommand(stores), nil, "block", "--task", "T-002", "--reason", "waits for the cluster"))
	payload, err := plan.ParseComment(store.comments[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := plan.PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	commit := strings.Repeat("a", 40)
	must(run(newPlanApplyCommandWithStore(newStore, clock), plan.Mutation{
		OperationID: "checkpoint", Kind: "checkpoint.set", Checkpoint: &plan.Checkpoint{Branch: "feat/7-build", Commit: commit, ObservedAt: clock().Format(time.RFC3339)},
	}, "--expect-revision", strconv.Itoa(payload.Revision), "--expect-digest", digest))

	view := must(run(newPlanNextCommandWithStore(newStore), nil, "--json"))
	for _, want := range []string{"T-002", "waits for the cluster", "T-003", "feat/7-build", commit} {
		if !strings.Contains(view, want) {
			t.Errorf("the second agent does not see %q in %s", want, view)
		}
	}
	shown := must(run(newPlanShowCommandWithStore(false, newStore), nil))
	if !strings.Contains(shown, "- [x] **T-001**") && !strings.Contains(shown, `"state": "done"`) {
		t.Errorf("the finished task is not shown: %s", shown)
	}
	var next plan.NextView
	if err := json.Unmarshal([]byte(view), &next); err != nil {
		t.Fatal(err)
	}
	if len(next.ReadyTasks) != 1 || next.ReadyTasks[0].ID != "T-003" {
		t.Errorf("only the untouched task may be offered as ready, got %+v", next.ReadyTasks)
	}
	must(run(planTaskCommand(stores), nil, "start", "--task", "T-003"))
	if store.createCount != 1 || len(store.comments) != 1 {
		t.Errorf("%d comments were created", store.createCount)
	}
}

func TestPlanTaskDescribeStoresTheImplementationDetail(t *testing.T) {
	store := newPlanIssueStore(t)
	command := newPlanTaskCommand(func() planStores { return planStores{plan: store, body: store} }, time.Now)
	command.SetArgs([]string{"describe", "--repo", "acme/repo", "--issue", "7", "--task", "T-001", "--file", "-"})
	command.SetIn(strings.NewReader("Approach: one column.\r\nTests: pgTAP.\r\n"))
	command.SetOut(&bytes.Buffer{})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	payload, err := plan.ParseComment(store.comment)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := payload.Tasks[0].Description, "Approach: one column.\nTests: pgTAP."; got != want {
		t.Fatalf("description = %q, want %q", got, want)
	}
}

func TestPlanTaskAddReadsTheDescriptionFromAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "task.md")
	if err := os.WriteFile(file, []byte("Approach.\r\nTests.\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	huge := filepath.Join(t.TempDir(), "huge.md")
	if err := os.WriteFile(huge, bytes.Repeat([]byte("a"), plan.MaxCommentBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	add := []string{"add", "--repo", "acme/repo", "--issue", "7", "--title", "Test", "--acceptance", "AC-01"}
	describe := []string{"describe", "--repo", "acme/repo", "--issue", "7", "--task", "T-001"}
	for name, test := range map[string]struct {
		args []string
		want string
	}{
		"add from file":    {append(add, "--description-file", file), ""},
		"two descriptions": {append(add, "--description", "x", "--description-file", file), "either --description or --description-file"},
		"missing add file": {append(add, "--description-file", file+".none"), "open description"},
		"too large":        {append(describe, "--file", huge), "larger than the plan comment"},
		"missing file":     {append(describe, "--file", file+".none"), "open description"},
		"no file named":    {describe, "--task and --file are required"},
	} {
		t.Run(name, func(t *testing.T) {
			store := newPlanIssueStore(t)
			before := store.comment
			_, err := runPlanStoreCommand(store, func(stores func() planStores) *cobra.Command { return newPlanTaskCommand(stores, time.Now) }, test.args...)
			if test.want != "" {
				if err == nil || !strings.Contains(err.Error(), test.want) || store.comment != before {
					t.Fatalf("error = %v, want %q and no write", err, test.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			payload, err := plan.ParseComment(store.comment)
			if err != nil {
				t.Fatal(err)
			}
			if got := payload.Tasks[len(payload.Tasks)-1].Description; got != "Approach.\nTests." {
				t.Fatalf("description = %q", got)
			}
		})
	}
}
