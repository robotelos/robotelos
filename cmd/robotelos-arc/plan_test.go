// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

type commandPlanStore struct {
	issue       plan.GitHubIssue
	comments    []plan.GitHubComment
	createCount int
	editCount   int
	commentID   int64
}

func (store *commandPlanStore) AuthenticatedUser(context.Context) (string, error) {
	return "RobWin", nil
}

func (store *commandPlanStore) GetIssue(_ context.Context, repository string, number int) (plan.GitHubIssue, error) {
	issue := store.issue
	issue.Repository, issue.Number = repository, number
	return issue, nil
}

func (store *commandPlanStore) ListIssueComments(context.Context, string, int) ([]plan.GitHubComment, error) {
	return store.comments, nil
}

func (store *commandPlanStore) CreateIssueComment(_ context.Context, _ string, _ int, body string) (plan.GitHubComment, error) {
	store.createCount++
	store.commentID++
	comment := plan.GitHubComment{ID: store.commentID, Body: body, Author: "RobWin", URL: "https://github.com/robotelos/robotelos/issues/794#issuecomment-1"}
	store.comments = append(store.comments, comment)
	return comment, nil
}

func (store *commandPlanStore) EditIssueComment(_ context.Context, _ string, commentID int64, body string) (plan.GitHubComment, error) {
	store.editCount++
	for i := range store.comments {
		if store.comments[i].ID == commentID {
			store.comments[i].Body = body
			return store.comments[i], nil
		}
	}
	return plan.GitHubComment{}, errors.New("comment not found")
}

func TestPlanInitDryRunShowsExactPreviewWithoutWriting(t *testing.T) {
	root := t.TempDir()
	store := &commandPlanStore{issue: plan.GitHubIssue{Body: "Preserve all source records."}}
	clock := func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) }
	command := newPlanInitCommandWithStore(&root, func() plan.Store { return store }, clock)
	command.SetArgs([]string{"--repo", "robotelos/robotelos", "--issue", "794", "--input", "-", "--dry-run"})
	command.SetIn(strings.NewReader(`{"objective":"Import the source","acceptanceCriteria":[{"id":"AC-01","text":"Keep source IDs","issueText":"Preserve all source records.","state":"not_verified","taskIds":["T-01"]}],"tasks":[{"id":"T-01","title":"Import","state":"pending","acceptanceIds":["AC-01"]}]}`))
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if store.createCount != 0 {
		t.Fatalf("dry-run performed %d writes", store.createCount)
	}
	if !strings.Contains(output.String(), "DRY RUN: no issue comment was written") || !strings.Contains(output.String(), plan.MarkerBegin) {
		t.Fatalf("dry-run output did not include exact comment preview: %s", output.String())
	}
}

func TestReadPlanDraftRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	if _, err := readPlanDraft("-", strings.NewReader(`{"unknown":true}`)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown field error = %v", err)
	}
	if _, err := readPlanDraft("-", strings.NewReader(`{} {}`)); err == nil || !strings.Contains(err.Error(), "one JSON value") {
		t.Fatalf("trailing JSON error = %v", err)
	}
}

func TestPlanShowAndValidateAllowReadOnlyRecoveryByAnotherIdentity(t *testing.T) {
	issue := plan.GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: "Preserve all source records."}
	draft := plan.Draft{
		Objective:  "Import the source",
		Acceptance: []plan.Criterion{{ID: "AC-01", Text: "Preserve IDs", IssueText: "Preserve all source records.", State: plan.CriterionNotVerified, TaskIDs: []string{"T-01"}}},
		Tasks:      []plan.Task{{ID: "T-01", Title: "Import", State: plan.TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
	payload, err := plan.BuildPayload(issue, draft, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	body, err := plan.Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store := &commandPlanStore{issue: issue, comments: []plan.GitHubComment{{ID: 1, Body: body, Author: "someone-else"}}}
	for _, validateOnly := range []bool{false, true} {
		command := newPlanShowCommandWithStore(validateOnly, func() plan.Store { return store })
		command.SetArgs([]string{"--repo", "robotelos/robotelos", "--issue", "794"})
		var output bytes.Buffer
		command.SetOut(&output)
		if err := command.Execute(); err != nil {
			t.Fatalf("validateOnly=%t read-only recovery failed for another reader: %v", validateOnly, err)
		}
		if output.Len() == 0 || store.createCount != 0 || store.editCount != 0 {
			t.Fatalf("validateOnly=%t recovery output=%q writes=%d/%d", validateOnly, output.String(), store.createCount, store.editCount)
		}
	}
}

func TestPlanCommandsAcceptRepositoryCaseAfterInitialization(t *testing.T) {
	issue := plan.GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: "Preserve all source records."}
	draft := plan.Draft{
		Objective:  "Import the source",
		Acceptance: []plan.Criterion{{ID: "AC-01", Text: "Preserve IDs", IssueText: "Preserve all source records.", State: plan.CriterionNotVerified, TaskIDs: []string{"T-01"}}},
		Tasks:      []plan.Task{{ID: "T-01", Title: "Import", State: plan.TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
	payload, err := plan.BuildPayload(issue, draft, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	body, err := plan.Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store := &commandPlanStore{issue: issue, comments: []plan.GitHubComment{{ID: 1, Body: body, Author: "RobWin", URL: "https://github.com/robotelos/robotelos/issues/794#issuecomment-1"}}}
	repository := "Robotelos/Robotelos"

	show := newPlanShowCommandWithStore(false, func() plan.Store { return store })
	show.SetArgs([]string{"--repo", repository, "--issue", "794"})
	if err := show.Execute(); err != nil {
		t.Fatalf("show rejected case variant after init: %v", err)
	}
	next := newPlanNextCommandWithStore(func() plan.Store { return store })
	next.SetArgs([]string{"--repo", repository, "--issue", "794"})
	if err := next.Execute(); err != nil {
		t.Fatalf("next rejected case variant after init: %v", err)
	}

	root := t.TempDir()
	snapshot := newPlanSnapshotCommandWithStore(&root, func() plan.Store { return store }, func() time.Time { return time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC) })
	snapshot.SetArgs([]string{"--repo", repository, "--issue", "794"})
	if err := snapshot.Execute(); err != nil {
		t.Fatalf("snapshot rejected case variant after init: %v", err)
	}

	digest, err := plan.PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	operation := `{"operationId":"case-variant-apply","kind":"task.state","targetId":"T-01","state":"in_progress"}`
	apply := newPlanApplyCommandWithStore(func() plan.Store { return store }, func() time.Time { return time.Date(2026, 12, 19, 13, 1, 0, 0, time.UTC) })
	apply.SetArgs([]string{"--repo", repository, "--issue", "794", "--expect-revision", "1", "--expect-digest", digest})
	apply.SetIn(strings.NewReader(operation))
	if err := apply.Execute(); err != nil {
		t.Fatalf("apply rejected case variant after init: %v", err)
	}
}

func TestPlanReadCommandsEmitJSONAndNameTheFirstStep(t *testing.T) {
	issue := plan.GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: "Preserve all source records."}
	draft := plan.Draft{
		Objective:  "Import the source",
		Acceptance: []plan.Criterion{{ID: "AC-01", Text: "Preserve IDs", IssueText: "Preserve all source records.", State: plan.CriterionNotVerified, TaskIDs: []string{"T-01"}}},
		Tasks:      []plan.Task{{ID: "T-01", Title: "Import", State: plan.TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
	payload, body, err := plan.PreviewInitialization(issue, draft, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	digest, err := plan.PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	run := func(validateOnly bool, comments []plan.GitHubComment) ([]byte, error) {
		command := newPlanShowCommandWithStore(validateOnly, func() plan.Store { return &commandPlanStore{issue: issue, comments: comments} })
		command.SetArgs([]string{"--repo", "robotelos/robotelos", "--issue", "794", "--json"})
		var output bytes.Buffer
		command.SetOut(&output)
		command.SetErr(&bytes.Buffer{})
		err := command.Execute()
		return output.Bytes(), err
	}
	for _, validateOnly := range []bool{false, true} {
		output, err := run(validateOnly, []plan.GitHubComment{{ID: 1, Body: body, Author: "RobWin", URL: "https://example.org/1"}})
		if err != nil {
			t.Fatal(err)
		}
		var report planReadReport
		if err := json.Unmarshal(output, &report); err != nil {
			t.Fatalf("output is not one JSON value: %v: %s", err, output)
		}
		if !report.Valid || report.Revision != 1 || report.PayloadDigest != digest || (report.Plan == nil) != validateOnly {
			t.Fatalf("validateOnly=%t report=%+v", validateOnly, report)
		}
		if _, err := run(validateOnly, nil); err == nil || !strings.Contains(err.Error(), "plan init") {
			t.Fatalf("an issue without a plan does not name the first step: %v", err)
		}
	}
}
