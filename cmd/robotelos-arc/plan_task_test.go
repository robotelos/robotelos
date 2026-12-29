// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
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
