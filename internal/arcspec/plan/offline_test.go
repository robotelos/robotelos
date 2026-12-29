// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

func TestOfflineExpiredReceiptEpochStopsBeforePatchOrCachePersist(t *testing.T) {
	store, base, _ := mutationFixture(t)
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	cache, err := NewOfflineCache(base, now, store.comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	mutation := Mutation{OperationID: "offline-expired-epoch", Kind: "task.state", TargetID: "T-001", State: TaskInProgress, ReceiptEpoch: new(0)}
	cache, err = QueueOfflineOperation(cache, mutation, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.SchemaVersion = receiptEpochVersion
	current.ReceiptEpoch = 1
	current.Revision++
	current.UpdatedAt = "2026-12-19T16:22:00Z"
	body, err := Render(current)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	statuses, _, err := PreviewOfflineReconcile(cache, current)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "conflict" || !strings.Contains(statuses[0].Reason, "receipt epoch") {
		t.Fatalf("expired offline receipt was not rejected by preflight: statuses=%+v err=%v", statuses, err)
	}
	persisted := 0
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, now, func(OfflineCache) error {
		persisted++
		return nil
	})
	if err != nil || result.Complete || len(result.Statuses) != 1 || store.edits != 0 || persisted != 0 {
		t.Fatalf("expired offline receipt caused a write or cache change: result=%+v edits=%d persisted=%d err=%v", result, store.edits, persisted, err)
	}
}

func TestOfflineReconcileRecognizesRetainedReceiptAcrossEpochRotation(t *testing.T) {
	store, base, _ := mutationFixture(t)
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	cache, err := NewOfflineCache(base, now, store.comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	mutation := Mutation{OperationID: "offline-retained-epoch", Kind: "task.state", TargetID: "T-001", State: TaskInProgress, ReceiptEpoch: new(0)}
	cache, err = QueueOfflineOperation(cache, mutation, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.SchemaVersion = receiptEpochVersion
	current.ReceiptEpoch = 1
	current.Revision++
	current.UpdatedAt = "2026-12-19T16:22:00Z"
	current.Tasks = append([]Task(nil), base.Tasks...)
	current.Tasks[0].State = TaskInProgress
	current.Operations = []Operation{{ID: mutation.OperationID, Digest: cache.Operations[0].Digest, ReceiptEpoch: 0, MetadataCompacted: true}}
	body, err := Render(current)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	statuses, _, err := PreviewOfflineReconcile(cache, current)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "already_applied" {
		t.Fatalf("retained receipt did not recover as already applied: statuses=%+v err=%v", statuses, err)
	}
	persisted := 0
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, now, func(OfflineCache) error {
		persisted++
		return nil
	})
	if err != nil || !result.Complete || store.edits != 0 || persisted != 1 || len(result.Cache.Operations) != 0 {
		t.Fatalf("retained receipt reconciliation: result=%+v edits=%d persisted=%d err=%v", result, store.edits, persisted, err)
	}
}

func TestOfflineReconcilePersistsRetainedReceiptPrefixAtomically(t *testing.T) {
	store, base, _ := mutationFixture(t)
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	cache, err := NewOfflineCache(base, now, store.comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	mutations := []Mutation{
		{OperationID: "offline-retained-prefix-a", Kind: "task.state", TargetID: "T-001", State: TaskInProgress, ReceiptEpoch: new(0)},
		{OperationID: "offline-retained-prefix-b", Kind: "task.state", TargetID: "T-001", State: TaskInProgress, ReceiptEpoch: new(0)},
	}
	for _, mutation := range mutations {
		cache, err = QueueOfflineOperation(cache, mutation, now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
	}
	current := base
	current.SchemaVersion = receiptEpochVersion
	current.ReceiptEpoch = 1
	current.Revision += len(mutations)
	current.UpdatedAt = "2026-12-19T16:22:00Z"
	current.Tasks = append([]Task(nil), base.Tasks...)
	current.Tasks[0].State = TaskInProgress
	current.Operations = make([]Operation, 0, len(mutations))
	for _, mutation := range mutations {
		digest, digestErr := MutationDigest(mutation)
		if digestErr != nil {
			t.Fatal(digestErr)
		}
		current.Operations = append(current.Operations, Operation{ID: mutation.OperationID, Digest: digest, ReceiptEpoch: 0, MetadataCompacted: true})
	}
	body, err := Render(current)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	root := t.TempDir()
	cachePath, err := DefaultOfflineCachePath(root, base.Repository, base.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	persistCalls := 0
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, now, func(updated OfflineCache) error {
		persistCalls++
		return WriteOfflineCache(root, cachePath, updated)
	})
	if err != nil || !result.Complete || len(result.Statuses) != 2 || result.Statuses[0].Status != "already_applied" || result.Statuses[1].Status != "already_applied" || len(result.Cache.Operations) != 0 || store.edits != 0 || persistCalls != 1 {
		t.Fatalf("retained prefix was not removed in one valid cache write: result=%+v edits=%d persists=%d err=%v", result, store.edits, persistCalls, err)
	}
	reloaded, err := ReadOfflineCache(root, cachePath)
	if err != nil || len(reloaded.Operations) != 0 || reloaded.BasePayload.ReceiptEpoch != 1 {
		t.Fatalf("durable cache did not retain the rotated canonical state: cache=%+v err=%v", reloaded, err)
	}
}

func TestOfflineReconcileRemovesInterspersedAcknowledgementsBeforePatch(t *testing.T) {
	store, base, _ := mutationFixture(t)
	base.Tasks = append(base.Tasks, Task{ID: "T-002", Title: "Independent queued task", State: TaskPending, AcceptanceIDs: []string{"AC-01"}})
	base.Acceptance[0].TaskIDs = append(base.Acceptance[0].TaskIDs, "T-002")
	base.SchemaVersion = receiptEpochVersion
	base.ReceiptEpoch = 1
	if err := Validate(base); err != nil {
		t.Fatal(err)
	}
	baseBody, err := Render(base)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = baseBody
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	cache, err := NewOfflineCache(base, now, store.comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	first := Mutation{OperationID: "offline-interspersed-a", Kind: "task.state", TargetID: "T-001", State: TaskInProgress, ReceiptEpoch: new(1)}
	second := Mutation{OperationID: "offline-interspersed-b", Kind: "task.state", TargetID: "T-002", State: TaskInProgress, ReceiptEpoch: new(1)}
	cache, err = QueueOfflineOperation(cache, first, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, second, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.Revision++
	current.UpdatedAt = "2026-12-19T16:22:00Z"
	current.Tasks = append([]Task(nil), base.Tasks...)
	current.Tasks[1].State = TaskInProgress
	digest, err := MutationDigest(second)
	if err != nil {
		t.Fatal(err)
	}
	current.Operations = []Operation{{ID: second.OperationID, Digest: digest, ReceiptEpoch: 1, MetadataCompacted: true}}
	body, err := Render(current)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	root := t.TempDir()
	cachePath, err := DefaultOfflineCachePath(root, base.Repository, base.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	persistCalls := 0
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, now, func(updated OfflineCache) error {
		persistCalls++
		return WriteOfflineCache(root, cachePath, updated)
	})
	if err != nil || !result.Complete || len(result.Statuses) != 2 || result.Statuses[0].Status != "applied" || result.Statuses[1].Status != "already_applied" || len(result.Cache.Operations) != 0 || store.edits != 1 || persistCalls != 2 {
		t.Fatalf("interspersed receipt was not safely reconciled: result=%+v edits=%d persists=%d err=%v", result, store.edits, persistCalls, err)
	}
	reloaded, err := ReadOfflineCache(root, cachePath)
	if err != nil || len(reloaded.Operations) != 0 || reloaded.BasePayload.Tasks[0].State != TaskInProgress || reloaded.BasePayload.Tasks[1].State != TaskInProgress {
		t.Fatalf("durable cache did not retain both applied task states: cache=%+v err=%v", reloaded, err)
	}
}

func TestOfflineReconcileReportsIncompleteWhenRecoveredReceiptConflictsWithSuffix(t *testing.T) {
	store, base, _ := mutationFixture(t)
	base.Tasks = append(base.Tasks, Task{ID: "T-002", Title: "Independent queued task", State: TaskPending, AcceptanceIDs: []string{"AC-01"}})
	base.Acceptance[0].TaskIDs = append(base.Acceptance[0].TaskIDs, "T-002")
	base.SchemaVersion = receiptEpochVersion
	base.ReceiptEpoch = 1
	baseBody, err := Render(base)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = baseBody
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	cache, err := NewOfflineCache(base, now, store.comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	first := Mutation{OperationID: "offline-recovered-a", Kind: "task.state", TargetID: "T-001", State: TaskInProgress, ReceiptEpoch: new(1)}
	second := Mutation{OperationID: "offline-conflicted-b", Kind: "task.state", TargetID: "T-002", State: TaskInProgress, ReceiptEpoch: new(1)}
	cache, err = QueueOfflineOperation(cache, first, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, second, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.Revision += 2
	current.UpdatedAt = "2026-12-19T16:22:00Z"
	current.Tasks = append([]Task(nil), base.Tasks...)
	current.Tasks[0].State = TaskInProgress
	firstDigest, err := MutationDigest(first)
	if err != nil {
		t.Fatal(err)
	}
	current.Operations = []Operation{
		{ID: first.OperationID, Digest: firstDigest, ReceiptEpoch: 1, MetadataCompacted: true},
		{ID: second.OperationID, Digest: strings.Repeat("a", 64), ReceiptEpoch: 1, MetadataCompacted: true},
	}
	store.replacementBody, err = Render(current)
	if err != nil {
		t.Fatal(err)
	}
	store.replaceBodyOnList = 2 // Reconcile sees the old base; the mutation retry sees the newer receipts.
	root := t.TempDir()
	cachePath, err := DefaultOfflineCachePath(root, base.Repository, base.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	persistCalls := 0
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, now, func(updated OfflineCache) error {
		persistCalls++
		return WriteOfflineCache(root, cachePath, updated)
	})
	if err == nil || result.Complete || len(result.Statuses) != 2 || result.Statuses[0].Status != "already_applied" || result.Statuses[1].Status != "conflict" || len(result.Cache.Operations) != 2 || persistCalls != 0 {
		t.Fatalf("conflicting recovered suffix was reported complete or persisted: result=%+v persists=%d err=%v", result, persistCalls, err)
	}
}

func TestOfflineQueueSurvivesOnlineFormatMigration(t *testing.T) {
	store, base, _ := mutationFixture(t)
	base.SchemaVersion = auditCompactionVersion
	now := time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC)
	base.Revision = legacyOperationLimit
	base.UpdatedAt = now.Format(time.RFC3339)
	for i := range legacyOperationLimit - 1 {
		base.Operations = append(base.Operations, Operation{ID: fmt.Sprintf("prior-%d", i), Digest: strings.Repeat("a", 64), Revision: i + 2, AppliedAt: base.UpdatedAt})
	}
	body, err := Render(base)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	cache, err := NewOfflineCache(base, now, store.comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	compact := Mutation{OperationID: "compact-format", Kind: "format.compact"}
	if _, err := QueueOfflineOperation(cache, compact, now); err == nil {
		t.Fatal("format migration must be applied online")
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, now)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := PayloadDigest(base)
	if err != nil {
		t.Fatal(err)
	}
	fill := Mutation{OperationID: "fill-legacy-history", Kind: "evidence.add", Evidence: &Evidence{ID: "E-01", Kind: "test", Reference: "fixture", Result: "passed", ObservedAt: base.UpdatedAt}}
	current, err := UpdateCanonical(t.Context(), store, base.Repository, base.IssueNumber, base.Revision, digest, fill, now)
	if err != nil {
		t.Fatal(err)
	}
	blocked, err := ReconcileOffline(t.Context(), store, base.Repository, base.IssueNumber, cache, now, func(OfflineCache) error {
		t.Error("capacity conflict unexpectedly persisted a cache")
		return nil
	})
	if err != nil || blocked.Complete || len(blocked.Statuses) != 1 || blocked.Statuses[0].Status != "conflict" || store.edits != 1 {
		t.Fatalf("full legacy history did not block replay: %v, edits=%d", err, store.edits)
	}
	digest, err = PayloadDigest(current.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateCanonical(t.Context(), store, base.Repository, base.IssueNumber, current.Payload.Revision, digest, compact, now); err != nil {
		t.Fatal(err)
	}
	var persisted OfflineCache
	result, err := ReconcileOffline(t.Context(), store, base.Repository, base.IssueNumber, cache, now, func(next OfflineCache) error {
		persisted = next
		return nil
	})
	if err != nil || !result.Complete || len(persisted.Operations) != 0 || store.edits != 3 {
		t.Fatalf("reconcile after migration: complete=%v edits=%d err=%v", result.Complete, store.edits, err)
	}
	got, err := ParseComment(store.comment.Body)
	if err != nil || got.SchemaVersion != compactFormatVersion || got.Tasks[0].State != TaskInProgress {
		t.Fatalf("read reconciled comment: %v", err)
	}
	if err := ValidateOfflineCache(persisted); err != nil {
		t.Fatalf("validate reconciled cache: %v", err)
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

func TestReconcileOfflinePreflightsLaterConflictBeforeWritingPrefix(t *testing.T) {
	store, base, _ := mutationFixture(t)
	base.Tasks = append(base.Tasks, Task{ID: "T-002", Title: "Update second target", State: TaskPending})
	if err := Validate(base); err != nil {
		t.Fatal(err)
	}
	cache, err := NewOfflineCache(base, time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-first", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-second", Kind: "task.state", TargetID: "T-002", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	remote := base
	remote.Tasks = append([]Task(nil), base.Tasks...)
	remote.Tasks[1].State = TaskBlocked
	remote.Tasks[1].Blockers = []string{"another writer changed only the second target"}
	remote.Revision++
	remote.UpdatedAt = "2026-12-19T16:21:00Z"
	body, err := Render(remote)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body

	root := t.TempDir()
	cachePath := ".cache/robotelos-arc/plans/robotelos--robotelos-794.json"
	if err := WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	persistCalls := 0
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, time.Now(), func(updated OfflineCache) error {
		persistCalls++
		return WriteOfflineCache(root, cachePath, updated)
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Statuses) != 2 || result.Statuses[0].Status != "replayable" || result.Statuses[1].Status != "conflict" || store.edits != 0 || persistCalls != 0 {
		t.Fatalf("conflicted batch was not rejected before any online prefix write: result=%+v edits=%d persists=%d", result, store.edits, persistCalls)
	}
	reloaded, err := ReadOfflineCache(root, cachePath)
	if err != nil || len(reloaded.Operations) != 2 {
		t.Fatalf("durable original queue was not preserved: operations=%d err=%v", len(reloaded.Operations), err)
	}
}

func TestReconcileOfflinePreflightsOperationHistoryCapacity(t *testing.T) {
	store, base, _ := mutationFixture(t)
	base.Tasks = append(base.Tasks, Task{ID: "T-002", Title: "Update second target", State: TaskPending})
	base.Revision = MaxRecordedOperations - 1
	base.Operations = make([]Operation, MaxRecordedOperations-2)
	for index := range base.Operations {
		base.Operations[index] = Operation{ID: fmt.Sprintf("history-%03d", index), Digest: strings.Repeat("a", 64), Revision: index + 2, AppliedAt: "2026-12-19T12:00:00Z"}
	}
	if err := Validate(base); err != nil {
		t.Fatal(err)
	}
	cache, err := NewOfflineCache(base, time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-first", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-second", Kind: "task.state", TargetID: "T-002", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	current := base
	current.Revision++
	current.Operations = append(append([]Operation(nil), base.Operations...), Operation{ID: "remote-writer", Digest: strings.Repeat("b", 64), Revision: current.Revision, AppliedAt: "2026-12-19T16:21:00Z"})
	current.UpdatedAt = "2026-12-19T16:21:00Z"
	body, err := Render(current)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, time.Now(), ValidateOfflineCache)
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Statuses) != 2 || result.Statuses[0].Status != "replayable" || result.Statuses[1].Status != "conflict" || store.edits != 0 {
		t.Fatalf("operation-capacity conflict was not rejected before the first write: result=%+v edits=%d", result, store.edits)
	}
}

func TestReconcileOfflineRejectsAReplacementPlanWithSameIssueAndTargets(t *testing.T) {
	store, base, _ := mutationFixture(t)
	cache, err := NewOfflineCache(base, time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-old-plan", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	replacement := base
	replacement.PlanID = strings.Repeat("d", 64)
	replacement.DraftDigest = strings.Repeat("e", 64)
	replacement.Revision++
	replacement.UpdatedAt = "2026-12-19T16:21:00Z"
	body, err := Render(replacement)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, time.Now(), ValidateOfflineCache)
	if err == nil || !strings.Contains(err.Error(), "plan identity") || store.edits != 0 || len(result.Cache.Operations) != 0 {
		t.Fatalf("queue from a replaced plan was not rejected before writes: result=%+v edits=%d err=%v", result, store.edits, err)
	}
	if statuses, _, previewErr := PreviewOfflineReconcile(cache, replacement); previewErr == nil || !strings.Contains(previewErr.Error(), "plan identity") || len(statuses) != 0 {
		t.Fatalf("preview accepted a queue from a replaced plan: statuses=%+v err=%v", statuses, previewErr)
	}
}

func TestReconcileOfflineRejectsReplacementCanonicalCommentWithSamePlanID(t *testing.T) {
	store, base, _ := mutationFixture(t)
	cache, err := NewOfflineCache(base, time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC), store.comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-comment-bound", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	store.comment.ID++
	result, err := ReconcileOffline(context.Background(), store, base.Repository, base.IssueNumber, cache, time.Now(), ValidateOfflineCache)
	if err == nil || !strings.Contains(err.Error(), "comment identity") || store.edits != 0 || len(result.Cache.Operations) != 0 {
		t.Fatalf("queue from a replaced canonical comment was not rejected before writes: result=%+v edits=%d err=%v", result, store.edits, err)
	}
}

func TestReconcileOfflineCarriesCommentIdentityThroughPatchChecks(t *testing.T) {
	store, base, _ := mutationFixture(t)
	// Legacy v1 cache without an explicit comment ID must be adopted by the
	// reconciliation using the canonical comment ID observed at entry.
	cache, err := NewOfflineCache(base, time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "offline-comment-race", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	store.replaceCommentOnList = 3
	result, err := ReconcileOffline(context.Background(), store, strings.ToUpper(base.Repository), base.IssueNumber, cache, time.Now(), ValidateOfflineCache)
	if err == nil || !strings.Contains(err.Error(), "comment changed before update") || store.edits != 0 || result.Complete {
		t.Fatalf("reconciliation patched a replacement comment after cache validation: result=%+v edits=%d err=%v", result, store.edits, err)
	}
}

func TestOfflineCacheScopeComparisonsIgnoreRepositoryCase(t *testing.T) {
	base := validPayload()
	cache, err := NewOfflineCache(base, time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cache.Repository = strings.ToUpper(base.Repository)
	if err := ValidateOfflineCache(cache); err != nil {
		t.Fatalf("mixed-case v1 cache repository failed validation: %v", err)
	}
	if _, _, err := PreviewOfflineReconcile(cache, base); err != nil {
		t.Fatalf("mixed-case cache scope failed preview: %v", err)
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

func TestOfflineQueueRefusesAChangeThatCouldNeverBePublished(t *testing.T) {
	base := validPayload()
	base.SchemaVersion, base.ReceiptEpoch = receiptEpochVersion, 1
	base.Tasks[0].State, base.Tasks[0].CompletionProof = TaskDone, "commit"
	base.Tasks = append(base.Tasks, Task{ID: "T-900", Title: "Next", State: TaskDone, CompletionProof: "commit", DependsOn: []string{base.Tasks[0].ID}, AcceptanceIDs: base.Tasks[0].AcceptanceIDs})
	for i := range base.Acceptance {
		if slices.Contains(base.Tasks[0].AcceptanceIDs, base.Acceptance[i].ID) {
			base.Acceptance[i].TaskIDs = append(base.Acceptance[i].TaskIDs, "T-900")
		}
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cache, err := NewOfflineCache(base, now)
	if err != nil {
		t.Fatal(err)
	}
	epoch := 1
	reopen := Mutation{OperationID: "reopen", Kind: "task.state", TargetID: base.Tasks[0].ID, State: TaskInProgress, ReceiptEpoch: &epoch}
	if _, err := QueueOfflineOperation(cache, reopen, now.Add(time.Minute)); err == nil {
		t.Fatal("reopening a task below a done task was queued")
	}
}
