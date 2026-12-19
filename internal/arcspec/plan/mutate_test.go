// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type mutationStore struct {
	user    string
	issue   GitHubIssue
	comment GitHubComment
	edits   int
	editErr error
}

func (store *mutationStore) AuthenticatedUser(context.Context) (string, error) {
	return store.user, nil
}
func (store *mutationStore) GetIssue(_ context.Context, repository string, number int) (GitHubIssue, error) {
	issue := store.issue
	issue.Repository, issue.Number = repository, number
	return issue, nil
}
func (store *mutationStore) ListIssueComments(context.Context, string, int) ([]GitHubComment, error) {
	return []GitHubComment{store.comment}, nil
}
func (*mutationStore) CreateIssueComment(context.Context, string, int, string) (GitHubComment, error) {
	return GitHubComment{}, errors.New("unexpected create")
}
func (store *mutationStore) EditIssueComment(_ context.Context, _ string, id int64, body string) (GitHubComment, error) {
	store.edits++
	store.comment.ID, store.comment.Body = id, body
	return store.comment, store.editErr
}

func mutationFixture(t *testing.T) (*mutationStore, Payload, string) {
	t.Helper()
	issue := GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: "scope", UpdatedAt: "2026-12-19T12:00:00Z"}
	payload := validPayload()
	payload.IssueDigest = IssueBodyDigest(issue.Body)
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store := &mutationStore{user: "reviewer", issue: issue, comment: GitHubComment{ID: 47, Body: body, Author: "reviewer", URL: "https://github.com/robotelos/robotelos/issues/794#issuecomment-47"}}
	digest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	return store, payload, digest
}

func TestUpdateCanonicalRevisionChecksAndIdempotentOperationRecovery(t *testing.T) {
	store, payload, baseDigest := mutationFixture(t)
	mutation := Mutation{OperationID: "op-001", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	now := time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC)
	first, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, mutation, now)
	if err != nil || !first.Applied || first.Payload.Revision != 2 || first.Payload.Tasks[0].State != TaskInProgress || store.edits != 1 {
		t.Fatalf("first update = %+v, %v; edits=%d", first, err, store.edits)
	}
	second, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, mutation, now.Add(time.Hour))
	if err != nil || !second.Recovered || second.Payload.Revision != 2 || store.edits != 1 {
		t.Fatalf("retry = %+v, %v; edits=%d", second, err, store.edits)
	}
}

func TestUpdateCanonicalRejectsRevisionConflictAndInvalidCompletion(t *testing.T) {
	store, payload, digest := mutationFixture(t)
	if _, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, 7, digest, Mutation{OperationID: "op-a", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now()); err == nil || !strings.Contains(err.Error(), "revision conflict") {
		t.Fatalf("revision conflict error = %v", err)
	}
	payload.Tasks[0].State = TaskInProgress
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	digest, err = PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, Mutation{OperationID: "op-b", Kind: "task.state", TargetID: "T-001", State: TaskDone}, time.Now()); err == nil || !strings.Contains(err.Error(), "completion proof") {
		t.Fatalf("completion proof error = %v", err)
	}
	if store.edits != 0 {
		t.Fatalf("rejected updates performed %d writes", store.edits)
	}
}

func TestUpdateCanonicalRecoversAmbiguousEditAndRejectsOperationIDReuse(t *testing.T) {
	store, payload, digest := mutationFixture(t)
	store.editErr = errors.New("connection dropped after patch")
	mutation := Mutation{OperationID: "op-retry", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, mutation, time.Now())
	if err != nil || !result.Recovered || store.edits != 1 {
		t.Fatalf("ambiguous edit recovery = %+v, %v; edits=%d", result, err, store.edits)
	}
	different := mutation
	different.State = TaskBlocked
	different.Value = "waiting on review"
	if _, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, different, time.Now()); err == nil || !strings.Contains(err.Error(), "already used for different content") {
		t.Fatalf("operation ID reuse error = %v", err)
	}
}

func TestTaskStartRequiresDependenciesAndDependencyChangesAreValidated(t *testing.T) {
	payload := validPayload()
	payload.Tasks = append(payload.Tasks, Task{ID: "T-002", Title: "Dependent task", State: TaskPending, DependsOn: []string{"T-001"}, AcceptanceIDs: []string{"AC-01"}})
	payload.Acceptance[0].TaskIDs = []string{"T-001", "T-002"}
	if err := Validate(payload); err != nil {
		t.Fatal(err)
	}
	if err := applyMutation(&payload, Mutation{Kind: "task.state", TargetID: "T-002", State: TaskInProgress}); err == nil || !strings.Contains(err.Error(), "cannot start before dependency") {
		t.Fatalf("start before dependency error = %v", err)
	}
	if err := applyMutation(&payload, Mutation{Kind: "task.dependencies", TargetID: "T-001", DependsOn: []string{"T-002"}}); err == nil || !strings.Contains(err.Error(), "task dependency cycle") {
		t.Fatalf("dependency cycle update error = %v", err)
	}
}

func TestDependencyChangeCannotBlockAlreadyInProgressTask(t *testing.T) {
	payload := validPayload()
	payload.Tasks = append(payload.Tasks, Task{ID: "T-002", Title: "Already started", State: TaskInProgress})
	if err := applyMutation(&payload, Mutation{Kind: "task.dependencies", TargetID: "T-002", DependsOn: []string{"T-001"}}); err == nil || !strings.Contains(err.Error(), "cannot be active before dependency T-001 is done") {
		t.Fatalf("dependency change while active error = %v", err)
	}
}
