// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type mutationStore struct {
	user                 string
	issue                GitHubIssue
	comment              GitHubComment
	edits                int
	editErr              error
	changeIssueOnList    bool
	listCalls            int
	replaceCommentOnList int
	replaceBodyOnList    int
	replacementBody      string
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
	store.listCalls++
	if store.replaceCommentOnList == store.listCalls {
		store.comment.ID++
	}
	if store.replaceBodyOnList == store.listCalls {
		store.comment.Body = store.replacementBody
	}
	if store.changeIssueOnList {
		store.issue.Body += "changed during final comment listing"
		store.changeIssueOnList = false
	}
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

func TestUpdateCanonicalRejectsIssueBodyChangeDuringFinalReadBeforePatch(t *testing.T) {
	store, payload, baseDigest := mutationFixture(t)
	store.changeIssueOnList = true
	mutation := Mutation{OperationID: "scope-changed", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, mutation, time.Now())
	if err == nil || !strings.Contains(err.Error(), "issue body changed") || store.edits != 0 || result.Applied {
		t.Fatalf("issue-scope race was written before revalidation: result=%+v edits=%d err=%v", result, store.edits, err)
	}
}

func TestUpdateCanonicalForCommentRejectsReplacementBetweenReads(t *testing.T) {
	store, payload, baseDigest := mutationFixture(t)
	expectedCommentID := store.comment.ID
	store.replaceCommentOnList = 2
	mutation := Mutation{OperationID: "comment-replaced", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	result, err := UpdateCanonicalForComment(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, mutation, expectedCommentID, time.Now())
	if err == nil || !strings.Contains(err.Error(), "comment changed before update") || store.edits != 0 || result.Applied {
		t.Fatalf("replacement comment was patched after the initial read: result=%+v edits=%d err=%v", result, store.edits, err)
	}
}

func TestUpdateCanonicalAllowsLastOperationAndKeepsRetriesIdempotentAtLimit(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.Revision = MaxRecordedOperations
	payload.Operations = make([]Operation, MaxRecordedOperations-1)
	for i := range payload.Operations {
		payload.Operations[i] = Operation{ID: fmt.Sprintf("history-%03d", i), Digest: strings.Repeat("a", 64), Revision: i + 2, AppliedAt: "2026-12-19T12:00:00Z"}
	}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	baseDigest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	mutation := Mutation{OperationID: "at-cap", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, mutation, time.Now())
	if err != nil || len(result.Payload.Operations) != MaxRecordedOperations || store.edits != 1 {
		t.Fatalf("final allowed operation = %d, %v; edits=%d", len(result.Payload.Operations), err, store.edits)
	}
	retry, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, mutation, time.Now())
	if err != nil || !retry.Recovered || len(retry.Payload.Operations) != MaxRecordedOperations || store.edits != 1 {
		t.Fatalf("retry at operation limit = %+v, %v; edits=%d", retry, err, store.edits)
	}
	newDigest, err := PayloadDigest(result.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, result.Payload.Revision, newDigest, Mutation{OperationID: "over-cap", Kind: "task.state", TargetID: "T-001", State: TaskBlocked, Value: "waiting"}, time.Now()); err == nil || !strings.Contains(err.Error(), "256-record limit") || !strings.Contains(err.Error(), "does not remove operation identities") {
		t.Fatalf("operation beyond the limit error = %v", err)
	}
	if store.edits != 1 {
		t.Fatalf("operation above the limit performed a remote write: %d edits", store.edits)
	}
}

func TestUpdateCanonicalRotatesReceiptEpochWithinOneCommentWrite(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.SchemaVersion = compressedFormatVersion
	payload.Revision = 238
	payload.Operations = make([]Operation, 237)
	for index := range payload.Operations {
		id := fmt.Sprintf("history-%03d", index)
		digest := sha256.Sum256([]byte(id))
		payload.Operations[index] = Operation{ID: id, Digest: hex.EncodeToString(digest[:]), MetadataCompacted: true}
	}
	for index := range 500 {
		id := fmt.Sprintf("E-CAP-%03d", index)
		digest := sha256.Sum256([]byte(id))
		payload.Evidence = append(payload.Evidence, Evidence{
			ID: id, Kind: "test", Reference: "https://example.test/evidence/" + hex.EncodeToString(digest[:]),
			Result: "recorded", ObservedAt: "2026-12-19T12:00:00Z",
		})
		if _, err := Render(payload); err != nil {
			payload.Evidence = payload.Evidence[:len(payload.Evidence)-1]
			break
		}
	}
	comment, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(comment); got < MaxCommentBytes-1024 {
		t.Fatalf("rotation fixture is not near the comment limit: %d bytes", got)
	}
	store.comment.Body = comment
	baseDigest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	mutation := Mutation{OperationID: "rotate-receipts", Kind: "operations.rotate", ReceiptEpoch: new(0), KeepReceipts: 32}
	store.editErr = errors.New("connection dropped after patch")
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, mutation, time.Now())
	if err != nil || !result.Recovered || store.edits != 1 {
		t.Fatalf("rotation did not verify one ambiguous patch: result=%+v edits=%d err=%v", result, store.edits, err)
	}
	rotated := result.Payload
	if rotated.SchemaVersion != receiptEpochVersion || rotated.ReceiptEpoch != 1 || len(rotated.Operations) != 32 {
		t.Fatalf("rotation state: schema=%d epoch=%d receipts=%d", rotated.SchemaVersion, rotated.ReceiptEpoch, len(rotated.Operations))
	}
	if rotated.Operations[len(rotated.Operations)-1].ID != mutation.OperationID || rotated.Operations[len(rotated.Operations)-1].ReceiptEpoch != 0 {
		t.Fatalf("rotation receipt must remain in the request's old epoch: %+v", rotated.Operations[len(rotated.Operations)-1])
	}
	if rotated.Objective != payload.Objective || len(rotated.Tasks) != len(payload.Tasks) || len(rotated.Acceptance) != len(payload.Acceptance) || len(rotated.Evidence) != len(payload.Evidence) {
		t.Fatal("rotation changed plan data outside the bounded operation receipt history")
	}
	if bytes, err := Render(rotated); err != nil || len(bytes) > MaxCommentBytes {
		t.Fatalf("rotated canonical comment exceeds its byte budget: bytes=%d err=%v", len(bytes), err)
	}
	retry, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, mutation, time.Now())
	if err != nil || !retry.Recovered || store.edits != 1 {
		t.Fatalf("lost-response retry repeated rotation: result=%+v edits=%d err=%v", retry, store.edits, err)
	}
}

func TestUpdateCanonicalRejectsExpiredAndChangedEpochReceipts(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.SchemaVersion = receiptEpochVersion
	payload.ReceiptEpoch = 2
	oldID := "expired-operation"
	payload.Operations = []Operation{{ID: "retained-operation", ReceiptEpoch: 1, Digest: strings.Repeat("a", 64), MetadataCompacted: true}}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	baseDigest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	oldRetry := Mutation{OperationID: oldID, Kind: "task.state", TargetID: "T-001", State: TaskInProgress, ReceiptEpoch: new(1)}
	if _, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, oldRetry, time.Now()); err == nil || !strings.Contains(err.Error(), "receipt epoch") || store.edits != 0 {
		t.Fatalf("expired receipt retry was not rejected fail-closed: edits=%d err=%v", store.edits, err)
	}
	changed := Mutation{OperationID: "retained-operation", Kind: "task.state", TargetID: "T-001", State: TaskBlocked, Value: "changed", ReceiptEpoch: new(1)}
	if _, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, changed, time.Now()); err == nil || !strings.Contains(err.Error(), "different content") || store.edits != 0 {
		t.Fatalf("retained operation ID accepted changed content: edits=%d err=%v", store.edits, err)
	}
}

func TestUpdateCanonicalRequiresExplicitFreshEpochAfterRotation(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.SchemaVersion = receiptEpochVersion
	payload.ReceiptEpoch = 1
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	baseDigest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	missingEpoch := Mutation{OperationID: "fresh-missing-epoch", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	if _, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, missingEpoch, time.Now()); err == nil || !strings.Contains(err.Error(), "explicit receipt epoch") || store.edits != 0 {
		t.Fatalf("schema v5 accepted an implicit epoch: edits=%d err=%v", store.edits, err)
	}
	fresh := missingEpoch
	fresh.OperationID = "fresh-current-epoch"
	fresh.ReceiptEpoch = new(1)
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, fresh, time.Now())
	if err != nil || !result.Applied || result.Payload.Operations[len(result.Payload.Operations)-1].ReceiptEpoch != 1 || store.edits != 1 {
		t.Fatalf("explicit current epoch write failed: result=%+v edits=%d err=%v", result, store.edits, err)
	}
}

func TestMutationDigestPreservesLegacyOmittedEpochBytes(t *testing.T) {
	legacy := Mutation{OperationID: "op-001", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	encoded, err := MutationDigest(legacy)
	if err != nil {
		t.Fatal(err)
	}
	want := "526518447d2bf7781299681936c156da8bd6cc728f22f3f7b29d546f42d0a2ad"
	if encoded != want {
		t.Fatalf("legacy mutation digest changed: got %s want %s", encoded, want)
	}
	zeroEpoch, err := MutationDigest(Mutation{OperationID: legacy.OperationID, Kind: legacy.Kind, TargetID: legacy.TargetID, State: legacy.State, ReceiptEpoch: new(0)})
	if err != nil || zeroEpoch == encoded {
		t.Fatalf("explicit epoch zero was not distinguished from a legacy omitted epoch: digest=%s err=%v", zeroEpoch, err)
	}
}

func TestLegacyPlanAtHistoryLimitCanUpgradeWithoutDroppingOperations(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.SchemaVersion = auditCompactionVersion
	payload.Revision = 129
	payload.UpdatedAt = "2026-12-19T12:00:00Z"
	for i := range 128 {
		payload.Operations = append(payload.Operations, Operation{ID: fmt.Sprintf("history-%03d", i), Digest: strings.Repeat("a", 64), Revision: i + 2, AppliedAt: payload.UpdatedAt})
	}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	digest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	start := Mutation{OperationID: "start", Kind: "task.state", TargetID: "T-001", State: TaskInProgress}
	if _, err := UpdateCanonical(t.Context(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, start, now); err == nil || !strings.Contains(err.Error(), "128-record limit") || store.edits != 0 {
		t.Fatalf("legacy plan should still enforce its operation limit: %v", err)
	}
	upgrade := Mutation{OperationID: "upgrade-full-history", Kind: "format.compact"}
	result, err := UpdateCanonical(t.Context(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, upgrade, now)
	if err != nil || len(result.Payload.Operations) != 129 || result.Payload.Operations[0] != payload.Operations[0] {
		t.Fatalf("legacy plan at its operation limit could not migrate losslessly: %v", err)
	}
}

func TestCompressedPlanRetainsEveryPriorRecordAndFreesCommentSpace(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	payload.Revision = 121
	for i := range 120 {
		payload.Operations = append(payload.Operations, Operation{
			ID: fmt.Sprintf("prior-operation-%03d", i), Digest: strings.Repeat("a", 64),
			Revision: i + 2, AppliedAt: now.Format(time.RFC3339),
		})
	}
	before, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = before
	digest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	mutation := Mutation{OperationID: "compress-saved-plan", Kind: "format.compress"}
	result, err := UpdateCanonical(t.Context(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, mutation, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Comment.Body) >= len(before)/2 {
		t.Fatalf("compression left %d bytes of %d", len(result.Comment.Body), len(before))
	}
	checklist := strings.SplitN(result.Comment.Body, ProjectionBegin, 2)
	if len(checklist) != 2 || !strings.Contains(checklist[1], "- [ ] **T-001**") {
		t.Fatal("human checklist is unavailable")
	}
	got, err := ParseComment(result.Comment.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != payload.Revision+1 || len(got.Operations) != len(payload.Operations)+1 {
		t.Fatal("compression changed the operation history")
	}
	got.SchemaVersion, got.Revision, got.UpdatedAt = payload.SchemaVersion, payload.Revision, payload.UpdatedAt
	got.Operations = got.Operations[:len(payload.Operations)]
	normalized, err := PayloadDigest(got)
	if err != nil || normalized != digest {
		t.Fatalf("compression changed pre-existing plan data: %v", err)
	}
	if _, err := ParseComment(strings.Replace(result.Comment.Body, "- [ ] **T-001**", "- [x] **T-001**", 1)); err == nil {
		t.Fatal("edited checklist was accepted")
	}
	retry, err := UpdateCanonical(t.Context(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, mutation, now)
	if err != nil || !retry.Recovered || store.edits != 1 {
		t.Fatalf("compression retry did not recover the existing operation: edits=%d err=%v", store.edits, err)
	}
}

func TestUpdateCanonicalCompactsOperationMetadataAndPreservesRetryIdentity(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	oldMutation := Mutation{OperationID: "old-evidence-operation", Kind: "evidence.add", Evidence: &Evidence{ID: "E-01", Kind: "test", Reference: "old test record", Result: "passed", ObservedAt: "2026-12-19T12:00:00Z"}}
	oldDigest, err := MutationDigest(oldMutation)
	if err != nil {
		t.Fatal(err)
	}
	payload.Revision = 8
	payload.Operations = []Operation{{ID: oldMutation.OperationID, Digest: oldDigest, Revision: 8, AppliedAt: "2026-12-19T12:00:00Z"}}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	baseDigest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, baseDigest, Mutation{OperationID: "compact-history", Kind: "operations.compact"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Payload.Operations) != 2 || result.Payload.Operations[0].Revision != 0 || result.Payload.Operations[0].AppliedAt != "" || !result.Payload.Operations[0].MetadataCompacted {
		t.Fatalf("old operation metadata was not compacted while retaining its ID/digest: %+v", result.Payload.Operations)
	}
	compaction := result.Payload.Operations[1]
	if compaction.ID != "compact-history" || compaction.Revision != result.Payload.Revision || compaction.AppliedAt == "" {
		t.Fatalf("new compaction operation lacks a durable lifecycle record: %+v", compaction)
	}
	newDigest, err := PayloadDigest(result.Payload)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, result.Payload.Revision, newDigest, oldMutation, time.Now())
	if err != nil || !retry.Recovered || store.edits != 1 {
		t.Fatalf("compacted operation retry was not recovered idempotently: %+v, %v; edits=%d", retry, err, store.edits)
	}
}

func TestOperationCompactionCreatesCommentHeadroomWithoutDroppingRetryDigests(t *testing.T) {
	payload := validPayload()
	payload.Revision = 104
	payload.Operations = make([]Operation, 103)
	for i := range payload.Operations {
		payload.Operations[i] = Operation{ID: fmt.Sprintf("history-%03d", i), Digest: strings.Repeat("a", 64), Revision: i + 2, AppliedAt: "2026-12-19T12:00:00Z"}
	}
	before, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyMutation(&payload, Mutation{OperationID: "compact-history", Kind: "operations.compact"}); err != nil {
		t.Fatal(err)
	}
	payload.Revision++
	payload.UpdatedAt = "2026-12-19T13:00:00Z"
	payload.Operations = append(payload.Operations, Operation{ID: "compact-history", Digest: strings.Repeat("b", 64), Revision: payload.Revision, AppliedAt: payload.UpdatedAt})
	after, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) >= len(before)-2*1024 || len(after) > MaxCommentBytes || len(payload.Operations) != 104 {
		t.Fatalf("compaction did not create useful byte headroom: before=%d after=%d operations=%d", len(before), len(after), len(payload.Operations))
	}
	for i, operation := range payload.Operations[:103] {
		if operation.ID != fmt.Sprintf("history-%03d", i) || operation.Digest != strings.Repeat("a", 64) || !operation.MetadataCompacted {
			t.Fatalf("compaction lost retry identity at operation %d: %+v", i, operation)
		}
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
	if err := applyMutation(&payload, Mutation{Kind: "task.dependencies", TargetID: "T-002", DependsOn: []string{"T-001"}}); err == nil || !strings.Contains(err.Error(), "cannot be active before dependency T-001 is started") {
		t.Fatalf("dependency change while active error = %v", err)
	}
}

func TestEvidenceReferenceCanBeShortenedWithoutChangingVerification(t *testing.T) {
	payload := validPayload()
	payload.Evidence = []Evidence{{
		ID: "E-01", Kind: "test", Reference: "A long test and result description that links to the source report.",
		Result: "passed", CheckID: "verify-import", AcceptanceIDs: []string{"AC-01"},
		CodeRevision: strings.Repeat("d", 40), ObservedAt: "2026-12-19T12:00:00Z",
	}}
	if err := applyMutation(&payload, Mutation{Kind: "evidence.reference", TargetID: "E-01", Value: "https://github.com/robotelos/robotelos/pull/796#issuecomment-1"}); err != nil {
		t.Fatalf("shorten evidence reference: %v", err)
	}
	got := payload.Evidence[0]
	if got.Reference != "https://github.com/robotelos/robotelos/pull/796#issuecomment-1" || got.Result != "passed" || got.CheckID != "verify-import" || got.CodeRevision != strings.Repeat("d", 40) || len(got.AcceptanceIDs) != 1 || got.AcceptanceIDs[0] != "AC-01" {
		t.Fatalf("evidence changed beyond its reference: %+v", got)
	}
	if err := applyMutation(&payload, Mutation{Kind: "evidence.reference", TargetID: "E-01", Value: "  "}); err == nil {
		t.Fatal("empty evidence reference was accepted")
	}
}

func TestEvidenceReferenceShorteningRecoversCommentSizeBudget(t *testing.T) {
	payload := validPayload()
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: strings.Repeat("x", MaxCommentBytes), Result: "passed", ObservedAt: "2026-12-19T12:00:00Z"}}
	if _, err := Render(payload); err == nil || !strings.Contains(err.Error(), "maximum is") {
		t.Fatalf("oversized reference render error = %v", err)
	}
	if err := applyMutation(&payload, Mutation{Kind: "evidence.reference", TargetID: "E-01", Value: "https://example.test/record"}); err != nil {
		t.Fatalf("shorten reference: %v", err)
	}
	if _, err := Render(payload); err != nil {
		t.Fatalf("render after shortening evidence reference: %v", err)
	}
}

func TestCompactFormatMakesRoomForEvidenceWithoutDroppingHistory(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.SchemaVersion = 2
	payload.Revision = 21
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	for i := range 20 {
		payload.Operations = append(payload.Operations, Operation{ID: fmt.Sprintf("previous-%d", i), Digest: strings.Repeat("a", 64), Revision: i + 2, AppliedAt: now.Format(time.RFC3339)})
	}
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "x", Result: "passed", ObservedAt: now.Format(time.RFC3339)}}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	payload.Evidence[0].Reference = strings.Repeat("x", 1+(MaxCommentBytes-len(body))/2)
	store.comment.Body, err = Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	add := Mutation{OperationID: "new-evidence", Kind: "evidence.add", Evidence: &Evidence{ID: "E-02", Kind: "test", Reference: "CI", Result: "passed", ObservedAt: now.Format(time.RFC3339)}}
	if _, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, add, now); err == nil || !strings.Contains(err.Error(), "maximum is") || store.edits != 0 {
		t.Fatalf("oversized update should fail before editing: %v, edits=%d", err, store.edits)
	}
	compact := Mutation{OperationID: "compact-format", Kind: "format.compact"}
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, compact, now)
	if err != nil {
		t.Fatal(err)
	}
	after := result.Payload
	if after.SchemaVersion != compactFormatVersion || after.Revision != payload.Revision+1 || len(after.Operations) != len(payload.Operations)+1 {
		t.Fatal("format migration did not advance the plan")
	}
	normalized := after
	normalized.SchemaVersion, normalized.Revision, normalized.UpdatedAt = payload.SchemaVersion, payload.Revision, payload.UpdatedAt
	normalized.Operations = normalized.Operations[:len(payload.Operations)]
	normalizedDigest, err := PayloadDigest(normalized)
	if err != nil || normalizedDigest != digest {
		t.Fatal("format migration changed existing plan data")
	}
	replayed, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, compact, now)
	if err != nil || !replayed.Recovered || store.edits != 1 {
		t.Fatalf("migration retry should recover without editing: %v, edits=%d", err, store.edits)
	}
	digest, err = PayloadDigest(after)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, after.Revision, digest, add, now)
	if err != nil || len(updated.Payload.Evidence) != 2 {
		t.Fatalf("evidence should fit after compaction: %v", err)
	}
}

func TestAcceptanceCheckAndCheckpointChangesInvalidateVerification(t *testing.T) {
	payload := validPayload()
	commit := strings.Repeat("a", 40)
	timestamp := "2026-12-19T12:00:00Z"
	payload.Checkpoint = Checkpoint{Commit: commit, ObservedAt: timestamp}
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "fixture test result", Result: "passed", CheckID: "verify-import", CodeRevision: commit, AcceptanceIDs: []string{"AC-01"}, ObservedAt: timestamp}}
	pass := Mutation{Kind: "acceptance.state", TargetID: "AC-01", State: CriterionPassed, Value: "E-01"}
	if err := applyMutation(&payload, pass); err != nil {
		t.Fatal(err)
	}
	next := payload.Checkpoint
	next.Commit = strings.Repeat("b", 40)
	cache, err := NewOfflineCache(payload, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	advance := Mutation{OperationID: "advance", Kind: "checkpoint.advance", Checkpoint: &next}
	for _, invalid := range []Checkpoint{{}, payload.Checkpoint} {
		request := advance
		request.Checkpoint = &invalid
		if err := applyMutation(&payload, request); err == nil || payload.Acceptance[0].State != CriterionPassed {
			t.Fatal("invalid checkpoint advance cleared current verification")
		}
	}
	if _, err := QueueOfflineOperation(cache, advance, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("an advance that invalidates verification must be applied online")
	}
	if err := applyMutation(&payload, advance); err != nil {
		t.Fatalf("advance checkpoint: %v", err)
	}
	if payload.Acceptance[0].State != CriterionStale || len(payload.Evidence) != 1 {
		t.Fatal("checkpoint change should invalidate verification and retain evidence")
	}
	if err := applyMutation(&payload, pass); err == nil {
		t.Fatal("old checkpoint evidence verified a new commit")
	}
}

func TestConfigureAcceptanceChecksOnceAndRecoverRetry(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.Acceptance[0].Checks = nil
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	digest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	configure := Mutation{OperationID: "configure-checks", Kind: "acceptance.checks", TargetID: "AC-01", Checks: []string{"verify-import"}}
	result, err := UpdateCanonical(t.Context(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, configure, now)
	if err != nil || len(result.Payload.Acceptance[0].Checks) != 1 || result.Payload.Acceptance[0].Checks[0] != "verify-import" {
		t.Fatalf("configure missing checks on an initialized plan: %v", err)
	}
	retry, err := UpdateCanonical(t.Context(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, configure, now)
	if err != nil || !retry.Recovered || store.edits != 1 {
		t.Fatalf("repeat configuration wrote twice or failed: %v", err)
	}
	currentDigest, err := PayloadDigest(result.Payload)
	if err != nil {
		t.Fatal(err)
	}
	configure.OperationID, configure.Checks = "replace-checks", []string{"different-check"}
	_, err = UpdateCanonical(t.Context(), store, payload.Repository, payload.IssueNumber, result.Payload.Revision, currentDigest, configure, now)
	if err == nil || !strings.Contains(err.Error(), "already has configured checks") || store.edits != 1 {
		t.Fatalf("existing checks were not protected: %v", err)
	}
}

func TestUpdateCanonicalPersistsEvidenceReferenceOnlyMutation(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "old locator", Result: "passed", CheckID: "verify-import", AcceptanceIDs: []string{"AC-01"}, CodeRevision: strings.Repeat("d", 40), ObservedAt: "2026-12-19T12:00:00Z"}}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	digest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, Mutation{OperationID: "op-evidence-reference", Kind: "evidence.reference", TargetID: "E-01", Value: "https://example.test/report"}, time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC))
	if err != nil || !result.Applied || result.Payload.Revision != payload.Revision+1 {
		t.Fatalf("canonical evidence update = %+v, %v", result, err)
	}
	got := result.Payload.Evidence[0]
	if got.Reference != "https://example.test/report" || got.Result != "passed" || got.CheckID != "verify-import" || got.CodeRevision != strings.Repeat("d", 40) {
		t.Fatalf("canonical update changed immutable evidence fields: %+v", got)
	}
}

func TestEvidencePruneDropsOnlySupersededRemoteAccessRecords(t *testing.T) {
	store, payload, _ := mutationFixture(t)
	payload.Checkpoint.Commit = strings.Repeat("d", 40)
	payload.Checkpoint.ObservedAt = "2026-12-19T12:00:00Z"
	payload.Checkpoint.CommitRemotelyAccessible = true
	payload.Checkpoint.RemoteAccessEvidenceID = "E-CURRENT"
	record := func(id, kind, commit string) Evidence {
		return Evidence{ID: id, Kind: kind, Reference: "origin/feature", Result: "verified", CodeRevision: strings.Repeat(commit, 40), ObservedAt: "2026-12-19T12:00:00Z"}
	}
	payload.Evidence = []Evidence{
		record("E-OLD", "remote_commit_access", "a"), record("E-TASK", "remote_commit_access", "b"),
		record("E-CRITERION", "remote_commit_access", "b"), record("E-TEST", "test", "c"),
		record("E-CURRENT", "remote_commit_access", "d"),
	}
	payload.Tasks[0].EvidenceIDs = []string{"E-TASK"}
	payload.Acceptance[0].EvidenceIDs = []string{"E-CRITERION"}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comment.Body = body
	digest, err := PayloadDigest(payload)
	if err != nil {
		t.Fatal(err)
	}
	mutation := Mutation{OperationID: "prune", Kind: "evidence.prune"}
	result, err := UpdateCanonical(context.Background(), store, payload.Repository, payload.IssueNumber, payload.Revision, digest, mutation, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, evidence := range result.Payload.Evidence {
		kept = append(kept, evidence.ID)
	}
	if got := strings.Join(kept, " "); got != "E-TASK E-CRITERION E-TEST E-CURRENT" {
		t.Errorf("kept evidence %q", got)
	}
	if err := applyMutation(&result.Payload, mutation); err == nil || !strings.Contains(err.Error(), "no superseded") {
		t.Errorf("second prune error = %v", err)
	}
	cache, err := NewOfflineCache(payload, time.Now(), store.comment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := QueueOfflineOperation(cache, mutation, time.Now()); err == nil || !strings.Contains(err.Error(), "online-only") {
		t.Errorf("offline prune error = %v", err)
	}
}
