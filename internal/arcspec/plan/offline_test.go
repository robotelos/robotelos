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

func TestOfflineQueueAndReconcileReplaysOnUnchangedTarget(t *testing.T) {
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	base := validPayload()
	cache, err := NewOfflineCache(base, now)
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-start-t001", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	statuses, projected, err := PreviewOfflineReconcile(cache, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 1 || statuses[0].Status != "replayable" || projected.Tasks[0].State != TaskInProgress {
		t.Fatalf("reconcile statuses=%+v projected task=%+v", statuses, projected.Tasks[0])
	}
}

func TestOfflineEvidenceReferenceUpdateIsBoundToCurrentEvidence(t *testing.T) {
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	base := validPayload()
	base.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "long reference", Result: "passed", ObservedAt: now.Format(time.RFC3339)}}
	cache, err := NewOfflineCache(base, now)
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-compact-evidence", Kind: "evidence.reference", TargetID: "E-01", Value: "https://example.test/report"}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	statuses, projected, err := PreviewOfflineReconcile(cache, base)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "replayable" || projected.Evidence[0].Reference != "https://example.test/report" {
		t.Fatalf("evidence reference reconcile statuses=%+v evidence=%+v error=%v", statuses, projected.Evidence, err)
	}
	changed := base
	changed.Evidence = append([]Evidence(nil), base.Evidence...)
	changed.Evidence[0].Reference = "changed after snapshot"
	statuses, _, err = PreviewOfflineReconcile(cache, changed)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "conflict" {
		t.Fatalf("changed evidence reference statuses=%+v error=%v", statuses, err)
	}
}

func TestOfflineReconcileAllowsUnrelatedChangeAndRejectsChangedTarget(t *testing.T) {
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	base := validPayload()
	cache, err := NewOfflineCache(base, now)
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-start-t001", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, now)
	if err != nil {
		t.Fatal(err)
	}

	unrelated := base
	unrelated.Tasks = append(unrelated.Tasks, Task{ID: "T-002", Title: "Independent", State: TaskPending, AcceptanceIDs: []string{"AC-01"}})
	unrelated.Acceptance = append([]Criterion(nil), base.Acceptance...)
	unrelated.Acceptance[0].TaskIDs = []string{"T-001", "T-002"}
	unrelated.Revision++
	unrelated.UpdatedAt = "2026-12-19T16:21:00Z"
	statuses, _, err := PreviewOfflineReconcile(cache, unrelated)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "replayable" {
		t.Fatalf("unrelated change statuses=%+v error=%v", statuses, err)
	}

	conflict := base
	conflict.Tasks = append([]Task(nil), base.Tasks...)
	conflict.Tasks[0].State, conflict.Tasks[0].Blockers = TaskBlocked, []string{"waiting for reviewer"}
	conflict.Revision++
	conflict.UpdatedAt = "2026-12-19T16:21:00Z"
	statuses, _, err = PreviewOfflineReconcile(cache, conflict)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "conflict" || !strings.Contains(statuses[0].Reason, "target state changed") {
		t.Fatalf("changed target statuses=%+v error=%v", statuses, err)
	}
}

func TestOfflineReconcileRecognizesPreviouslyAppliedOperationAndCacheTampering(t *testing.T) {
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	base := validPayload()
	cache, err := NewOfflineCache(base, now)
	if err != nil {
		t.Fatal(err)
	}
	mutation := Mutation{OperationID: "offline-start-t001", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	cache, err = QueueOfflineOperation(cache, mutation, now)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := MutationDigest(mutation)
	if err != nil {
		t.Fatal(err)
	}
	already := base
	already.Tasks = append([]Task(nil), base.Tasks...)
	already.Tasks[0].State = TaskInProgress
	already.Revision++
	already.UpdatedAt = "2026-12-19T16:21:00Z"
	already.Operations = append(already.Operations, Operation{ID: mutation.OperationID, Digest: digest, Revision: already.Revision, AppliedAt: already.UpdatedAt})
	statuses, _, err := PreviewOfflineReconcile(cache, already)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "already_applied" {
		t.Fatalf("already-applied operation statuses=%+v error=%v", statuses, err)
	}
	cache.Operations[0].Mutation.State = TaskBlocked
	if err := ValidateOfflineCache(cache); err == nil || !strings.Contains(err.Error(), "digest does not match") {
		t.Fatalf("tampered offline operation error = %v", err)
	}
}

func TestOfflineQueuePreservesSequentialPreconditionsAndRejectsDuplicateIDs(t *testing.T) {
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	base := validPayload()
	cache, err := NewOfflineCache(base, now)
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, now)
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-finish", Kind: "task.state", TargetID: "T-001", State: TaskDone, Value: "Reviewed in offline session"}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	statuses, projected, err := PreviewOfflineReconcile(cache, base)
	if err != nil || len(statuses) != 2 || statuses[0].Status != "replayable" || statuses[1].Status != "replayable" || projected.Tasks[0].State != TaskDone {
		t.Fatalf("sequential replay statuses=%+v task=%+v error=%v", statuses, projected.Tasks[0], err)
	}
	if _, err := QueueOfflineOperation(cache, Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, now); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate offline operation error = %v", err)
	}
}

func TestReconcileOfflineStopsOnChangedTargetAndKeepsQueuedOperation(t *testing.T) {
	store, base, _ := mutationFixture(t)
	cache, err := NewOfflineCache(base, time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.Tasks = append([]Task(nil), base.Tasks...)
	current.Tasks[0].State, current.Tasks[0].Blockers = TaskBlocked, []string{"another writer changed this task"}
	current.Revision++
	current.UpdatedAt = "2026-12-19T16:21:00Z"
	body, err := Render(current)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, time.Now(), func(OfflineCache) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Cache.Operations) != 1 || len(result.Statuses) != 1 || result.Statuses[0].Status != "conflict" || store.edits != 0 {
		t.Fatalf("conflict result=%+v edits=%d", result, store.edits)
	}
}

func TestReconcileOfflineRecoversAmbiguousWriteAndPersistsEmptyCache(t *testing.T) {
	store, base, _ := mutationFixture(t)
	cache, err := NewOfflineCache(base, time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	store.editErr = errors.New("connection dropped after patch")
	persisted := 0
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, time.Now(), func(updated OfflineCache) error {
		persisted++
		return ValidateOfflineCache(updated)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Complete || len(result.Cache.Operations) != 0 || result.Payload.Tasks[0].State != TaskInProgress || persisted != 1 || result.Statuses[0].Status != "already_applied" {
		t.Fatalf("ambiguous reconcile result=%+v persists=%d", result, persisted)
	}
}

func TestReconcileOfflineRejectsCanonicalPayloadForDifferentIssue(t *testing.T) {
	store, base, _ := mutationFixture(t)
	cache, err := NewOfflineCache(base, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	foreign := base
	foreign.IssueNumber++
	body, err := Render(foreign)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, time.Now(), func(OfflineCache) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "different issue scope") || len(result.Cache.Operations) != 0 {
		t.Fatalf("foreign payload accepted: result=%+v error=%v", result, err)
	}
}

func TestReconcileOfflinePersistFailureDoesNotClaimComplete(t *testing.T) {
	store, base, _ := mutationFixture(t)
	cache, err := NewOfflineCache(base, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mutation := Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	cache, err = QueueOfflineOperation(cache, mutation, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	updated, err := UpdateCanonical(context.Background(), store, base.Repository, base.IssueNumber, base.Revision, cache.BaseDigest, mutation, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = updated.Comment.Body
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, time.Now(), func(OfflineCache) error { return errors.New("disk full") })
	if err == nil || result.Complete || len(result.Cache.Operations) != 1 {
		t.Fatalf("failed local persist was reported complete: result=%+v error=%v", result, err)
	}
}
