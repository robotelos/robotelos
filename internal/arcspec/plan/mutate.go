// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	MaxRecordedOperations = 256
	legacyOperationLimit  = 128
	MinRetainedReceipts   = 16
	MaxRetainedReceipts   = 64
)

func operationLimit(version int) int {
	if version < compactFormatVersion {
		return legacyOperationLimit
	}
	return MaxRecordedOperations
}

// Mutation is one explicit, replayable user operation. OperationID must be
// stable across retries of the same requested transition.
type Mutation struct {
	OperationID  string      `json:"operationId"`
	Kind         string      `json:"kind"`
	TargetID     string      `json:"targetId,omitempty"`
	State        string      `json:"state,omitempty"`
	Value        string      `json:"value,omitempty"`
	Task         *Task       `json:"task,omitempty"`
	Evidence     *Evidence   `json:"evidence,omitempty"`
	Checkpoint   *Checkpoint `json:"checkpoint,omitempty"`
	DependsOn    []string    `json:"dependsOn,omitempty"`
	Checks       []string    `json:"checks,omitempty"`
	ReceiptEpoch *int        `json:"receiptEpoch,omitempty"`
	KeepReceipts int         `json:"keepReceipts,omitempty"`
}

type MutationResult struct {
	Payload   Payload
	Comment   GitHubComment
	Applied   bool
	Recovered bool
}

// UpdateCanonical applies a single-writer, revision-checked state transition.
// GitHub comments have no compare-and-swap API, so callers must not run
// concurrent writers for one issue. Every write is followed by a fresh read.
func UpdateCanonical(ctx context.Context, store Store, repository string, number, expectedRevision int, expectedDigest string, mutation Mutation, now time.Time) (MutationResult, error) {
	return UpdateCanonicalForComment(ctx, store, repository, number, expectedRevision, expectedDigest, mutation, 0, now)
}

// UpdateCanonicalForComment also binds the write and read-back to the exact
// comment observed by a caller, such as an offline cache reconciler.
func UpdateCanonicalForComment(ctx context.Context, store Store, repository string, number, expectedRevision int, expectedDigest string, mutation Mutation, expectedCommentID int64, now time.Time) (MutationResult, error) {
	if !identifierPattern.MatchString(mutation.OperationID) {
		return MutationResult{}, errors.New("operation ID is invalid")
	}
	operationDigest, err := MutationDigest(mutation)
	if err != nil {
		return MutationResult{}, err
	}
	issue, err := store.GetIssue(ctx, repository, number)
	if err != nil {
		return MutationResult{}, err
	}
	user, err := store.AuthenticatedUser(ctx)
	if err != nil {
		return MutationResult{}, err
	}
	comments, err := store.ListIssueComments(ctx, repository, number)
	if err != nil {
		return MutationResult{}, err
	}
	comment, err := findCanonicalComment(comments)
	if err != nil {
		return MutationResult{}, err
	}
	if comment == nil {
		return MutationResult{}, ErrNoPlan
	}
	if expectedCommentID > 0 && comment.ID != expectedCommentID {
		return MutationResult{}, errors.New("canonical plan comment identity changed since caller read it")
	}
	payload, err := ParseComment(comment.Body)
	if err != nil {
		return MutationResult{}, fmt.Errorf("parse canonical plan comment: %w", err)
	}
	if comment.Author != user {
		return MutationResult{}, fmt.Errorf("managed plan comment is owned by %q, authenticated user is %q", comment.Author, user)
	}
	if !strings.EqualFold(payload.Repository, repository) || payload.IssueNumber != number || payload.IssueDigest != IssueBodyDigest(issue.Body) {
		return MutationResult{}, errors.New("managed plan is not bound to the current issue scope")
	}
	for _, operation := range payload.Operations {
		if operation.ID != mutation.OperationID || operation.ReceiptEpoch != mutationReceiptEpoch(mutation) {
			continue
		}
		if operation.Digest != operationDigest {
			return MutationResult{}, fmt.Errorf("operation ID %q was already used for different content", mutation.OperationID)
		}
		return MutationResult{Payload: payload, Comment: *comment, Recovered: true}, nil
	}
	if expectedRevision != payload.Revision {
		return MutationResult{}, fmt.Errorf("plan revision conflict: expected %d, current revision is %d", expectedRevision, payload.Revision)
	}
	baseDigest, err := PayloadDigest(payload)
	if err != nil {
		return MutationResult{}, err
	}
	if expectedDigest == "" || expectedDigest != baseDigest {
		return MutationResult{}, errors.New("plan payload conflict: expected digest does not match current revision")
	}
	if err := applyMutation(&payload, mutation); err != nil {
		return MutationResult{}, err
	}
	if limit := operationLimit(payload.SchemaVersion); len(payload.Operations) >= limit {
		return MutationResult{}, fmt.Errorf("plan operation history reached the %d-record limit; history compaction does not remove operation identities", limit)
	}
	payload.Revision++
	payload.UpdatedAt = now.UTC().Format(time.RFC3339)
	payload.Operations = append(payload.Operations, Operation{
		ID: mutation.OperationID, Digest: operationDigest, ReceiptEpoch: mutationReceiptEpoch(mutation),
		Revision: payload.Revision, AppliedAt: payload.UpdatedAt,
	})
	newBody, err := Render(payload)
	if err != nil {
		return MutationResult{}, err
	}
	// GitHub comment edits do not support compare-and-swap. Re-read the issue
	// and canonical comment immediately before PATCH so already-observed scope
	// or comment changes fail before writing. A concurrent change can still land
	// between this check and GitHub applying the PATCH.
	latestComments, err := store.ListIssueComments(ctx, repository, number)
	if err != nil {
		return MutationResult{}, fmt.Errorf("recheck canonical comment before plan update: %w", err)
	}
	latestComment, err := findCanonicalComment(latestComments)
	if err != nil {
		return MutationResult{}, err
	}
	if latestComment == nil || latestComment.ID != comment.ID || expectedCommentID > 0 && latestComment.ID != expectedCommentID || latestComment.Body != comment.Body || latestComment.Author != user {
		return MutationResult{}, errors.New("canonical plan comment changed before update; refresh before retrying")
	}
	latestIssue, err := store.GetIssue(ctx, repository, number)
	if err != nil {
		return MutationResult{}, fmt.Errorf("recheck issue before plan update: %w", err)
	}
	if IssueBodyDigest(latestIssue.Body) != payload.IssueDigest {
		return MutationResult{}, errors.New("issue body changed before plan update; refresh before retrying")
	}
	updated, updateErr := store.EditIssueComment(ctx, repository, comment.ID, newBody)
	// The PATCH may have committed even if the request timed out. Read the
	// canonical state before deciding whether the caller should retry.
	comments, readErr := store.ListIssueComments(ctx, repository, number)
	if readErr != nil {
		if updateErr != nil {
			return MutationResult{}, fmt.Errorf("plan update outcome is unknown and reconciliation failed: %w", readErr)
		}
		return MutationResult{}, fmt.Errorf("plan update may have committed but read-after-write failed: %w", readErr)
	}
	verified, err := findCanonicalComment(comments)
	if err != nil {
		return MutationResult{}, err
	}
	if verified == nil {
		return MutationResult{}, errors.New("canonical plan comment disappeared after update")
	}
	if expectedCommentID > 0 && verified.ID != expectedCommentID {
		return MutationResult{}, errors.New("canonical plan comment identity changed during update")
	}
	actual, err := ParseComment(verified.Body)
	if err != nil {
		return MutationResult{}, fmt.Errorf("parse plan after update: %w", err)
	}
	if verified.Author != user || !strings.EqualFold(actual.Repository, repository) || actual.IssueNumber != number || actual.IssueDigest != IssueBodyDigest(issue.Body) {
		return MutationResult{}, errors.New("plan scope or ownership changed during update")
	}
	refetchedIssue, err := store.GetIssue(ctx, repository, number)
	if err != nil {
		return MutationResult{}, fmt.Errorf("verify issue after plan update: %w", err)
	}
	if actual.IssueDigest != IssueBodyDigest(refetchedIssue.Body) {
		return MutationResult{}, errors.New("issue body changed during plan update; the new revision is stale")
	}
	for _, operation := range actual.Operations {
		if operation.ID == mutation.OperationID && operation.ReceiptEpoch == mutationReceiptEpoch(mutation) && operation.Digest == operationDigest {
			if verified.Body != newBody {
				return MutationResult{}, errors.New("plan changed again after this operation; refresh before retrying")
			}
			return MutationResult{Payload: actual, Comment: *verified, Applied: updateErr == nil && updated.ID == verified.ID, Recovered: updateErr != nil}, nil
		}
	}
	if updateErr != nil {
		return MutationResult{}, fmt.Errorf("update plan comment; operation was not found after reconciliation: %w", updateErr)
	}
	return MutationResult{}, errors.New("GitHub update did not persist the expected plan operation")
}

// MutationDigest returns a stable SHA-256 digest for operation replay checks.
func MutationDigest(mutation Mutation) (string, error) {
	operationData, err := json.Marshal(mutation)
	if err != nil {
		return "", fmt.Errorf("encode plan operation: %w", err)
	}
	operationSum := sha256.Sum256(operationData)
	return hex.EncodeToString(operationSum[:]), nil
}

func mutationReceiptEpoch(mutation Mutation) int {
	if mutation.ReceiptEpoch == nil {
		return 0
	}
	return *mutation.ReceiptEpoch
}

func applyMutation(payload *Payload, mutation Mutation) error {
	data, err := json.Marshal(mutation)
	if err != nil {
		return fmt.Errorf("encode plan change: %w", err)
	}
	if err := refuseCredentials(string(data)); err != nil {
		return err
	}
	if err := validateMutationReceiptEpoch(*payload, mutation); err != nil {
		return err
	}
	switch mutation.Kind {
	case "task.state":
		for i := range payload.Tasks {
			task := &payload.Tasks[i]
			if task.ID != mutation.TargetID {
				continue
			}
			if !validTaskState(mutation.State) || !validTaskTransition(task.State, mutation.State) {
				if task.State == TaskPending && mutation.State == TaskDone {
					return fmt.Errorf("task %s is still pending: start it first with `robotelos-arc plan task start`", task.ID)
				}
				return fmt.Errorf("invalid task state transition %s -> %s", task.State, mutation.State)
			}
			if mutation.State == TaskInProgress {
				for _, dependencyID := range task.DependsOn {
					for _, dependency := range payload.Tasks {
						if dependency.ID == dependencyID && dependency.State != TaskInProgress && dependency.State != TaskDone {
							return fmt.Errorf("task %s cannot start before dependency %s is in progress or done", task.ID, dependencyID)
						}
					}
				}
			}
			if mutation.State == TaskBlocked || mutation.State == TaskCancelled {
				if strings.TrimSpace(mutation.Value) == "" {
					return fmt.Errorf("task state %s requires a reason", mutation.State)
				}
				task.Blockers = []string{strings.TrimSpace(mutation.Value)}
			} else {
				task.Blockers = nil
			}
			if mutation.State == TaskDone {
				if strings.TrimSpace(mutation.Value) != "" {
					task.CompletionProof = strings.TrimSpace(mutation.Value)
				}
				if len(task.EvidenceIDs) == 0 && strings.TrimSpace(task.CompletionProof) == "" {
					return errors.New("done task requires task evidence or a completion proof")
				}
			}
			task.State = mutation.State
			return nil
		}
		return fmt.Errorf("unknown task %q", mutation.TargetID)
	case "task.describe":
		return describeTask(payload, mutation.TargetID, mutation.Value)
	case "task.add":
		return addTask(payload, mutation.Task)
	case "evidence.add":
		if mutation.Evidence == nil {
			return errors.New("evidence.add requires an evidence record")
		}
		for _, current := range payload.Evidence {
			if current.ID == mutation.Evidence.ID {
				return fmt.Errorf("evidence %s already exists", current.ID)
			}
		}
		payload.Evidence = append(payload.Evidence, *mutation.Evidence)
		return Validate(*payload)
	case "evidence.reference":
		reference := strings.TrimSpace(mutation.Value)
		if reference == "" {
			return errors.New("evidence.reference requires a non-empty reference")
		}
		for i := range payload.Evidence {
			if payload.Evidence[i].ID == mutation.TargetID {
				payload.Evidence[i].Reference = reference
				return Validate(*payload)
			}
		}
		return fmt.Errorf("unknown evidence %q", mutation.TargetID)
	case "evidence.prune":
		return pruneRemoteAccessEvidence(payload)
	case "acceptance.state":
		for i := range payload.Acceptance {
			criterion := &payload.Acceptance[i]
			if criterion.ID != mutation.TargetID {
				continue
			}
			if !validCriterionState(mutation.State) {
				return fmt.Errorf("invalid acceptance state %q", mutation.State)
			}
			criterion.State = mutation.State
			if mutation.State == CriterionNotApplicable {
				criterion.Rationale = strings.TrimSpace(mutation.Value)
			}
			if mutation.State == CriterionPassed {
				criterion.EvidenceIDs = append([]string(nil), strings.Fields(mutation.Value)...)
			}
			return Validate(*payload)
		}
		return fmt.Errorf("unknown acceptance criterion %q", mutation.TargetID)
	case "acceptance.checks":
		if len(mutation.Checks) == 0 {
			return errors.New("acceptance.checks requires at least one check ID")
		}
		for i := range payload.Acceptance {
			criterion := &payload.Acceptance[i]
			if criterion.ID != mutation.TargetID {
				continue
			}
			if len(criterion.Checks) != 0 {
				return fmt.Errorf("acceptance criterion %s already has configured checks", criterion.ID)
			}
			criterion.Checks = slices.Clone(mutation.Checks)
			return Validate(*payload)
		}
		return fmt.Errorf("unknown acceptance criterion %q", mutation.TargetID)
	case "task.dependencies":
		for i := range payload.Tasks {
			if payload.Tasks[i].ID != mutation.TargetID {
				continue
			}
			payload.Tasks[i].DependsOn = append([]string(nil), mutation.DependsOn...)
			return Validate(*payload)
		}
		return fmt.Errorf("unknown task %q", mutation.TargetID)
	case "checkpoint.set", "checkpoint.advance":
		if mutation.Checkpoint == nil {
			return fmt.Errorf("%s requires a checkpoint", mutation.Kind)
		}
		if mutation.Kind == "checkpoint.advance" {
			if !isCommitID(mutation.Checkpoint.Commit) || payload.Checkpoint.Commit == mutation.Checkpoint.Commit {
				return errors.New("checkpoint.advance requires a different, valid commit ID")
			}
			for i := range payload.Acceptance {
				if payload.Acceptance[i].State == CriterionPassed {
					payload.Acceptance[i].State = CriterionStale
				}
			}
		}
		payload.Checkpoint = *mutation.Checkpoint
		return Validate(*payload)
	case "format.compact":
		if payload.SchemaVersion >= compactFormatVersion {
			return errors.New("plan already uses compact JSON")
		}
		payload.SchemaVersion = compactFormatVersion
		return Validate(*payload)
	case "format.compress":
		if payload.SchemaVersion >= compressedFormatVersion {
			return errors.New("plan already uses compressed JSON")
		}
		payload.SchemaVersion = compressedFormatVersion
		return Validate(*payload)
	case "operations.compact":
		compacted := false
		for i := range payload.Operations {
			if payload.Operations[i].Revision == 0 && payload.Operations[i].AppliedAt == "" {
				continue
			}
			payload.Operations[i].MetadataCompacted = true
			compacted = true
		}
		if !compacted {
			return errors.New("operation history is already compacted")
		}
		if payload.SchemaVersion < auditCompactionVersion {
			payload.SchemaVersion = auditCompactionVersion
		}
		for i := range payload.Operations {
			payload.Operations[i].Revision = 0
			payload.Operations[i].AppliedAt = ""
			payload.Operations[i].MetadataCompacted = true
		}
		return Validate(*payload)
	case "operations.rotate":
		if mutation.ReceiptEpoch == nil || *mutation.ReceiptEpoch != payload.ReceiptEpoch {
			return errors.New("operations.rotate requires the current explicit receipt epoch")
		}
		if mutation.KeepReceipts < MinRetainedReceipts || mutation.KeepReceipts > MaxRetainedReceipts {
			return fmt.Errorf("operations.rotate must retain between %d and %d receipts", MinRetainedReceipts, MaxRetainedReceipts)
		}
		if payload.ReceiptEpoch == int(^uint(0)>>1) {
			return errors.New("receipt epoch cannot advance further")
		}
		if len(payload.Operations)+1 <= mutation.KeepReceipts {
			return errors.New("operation receipt history is too small to rotate")
		}
		keepPrior := mutation.KeepReceipts - 1
		payload.Operations = append([]Operation(nil), payload.Operations[len(payload.Operations)-keepPrior:]...)
		payload.ReceiptEpoch++
		payload.SchemaVersion = receiptEpochVersion
		return Validate(*payload)
	default:
		return fmt.Errorf("unsupported plan mutation kind %q", mutation.Kind)
	}
}

// addTask appends a pending task and maps it to its criteria. A criterion that
// had passed becomes stale, because work for it is open again.
func addTask(payload *Payload, task *Task) error {
	if task == nil || task.State != "" || task.CompletionProof != "" || len(task.EvidenceIDs)+len(task.Blockers) > 0 {
		return errors.New("task.add requires a task with only an ID, title, description, dependencies and acceptance IDs")
	}
	if len(task.AcceptanceIDs) == 0 {
		return errors.New("task.add requires at least one acceptance criterion")
	}
	added := *task
	added.State = TaskPending
	payload.Tasks = append(payload.Tasks, added)
	for i := range payload.Acceptance {
		criterion := &payload.Acceptance[i]
		if !contains(added.AcceptanceIDs, criterion.ID) {
			continue
		}
		criterion.TaskIDs = append(slices.Clone(criterion.TaskIDs), added.ID)
		if criterion.State == CriterionPassed {
			criterion.State = CriterionStale
		}
	}
	return Validate(*payload)
}

// describeTask replaces the implementation detail of a task that is still open. The scope stays,
// so passed criteria stay passed.
func describeTask(payload *Payload, id, value string) error {
	description := NormalizeDescription(value)
	if description == "" {
		return errors.New("task.describe requires a description")
	}
	for i := range payload.Tasks {
		task := &payload.Tasks[i]
		if task.ID != id {
			continue
		}
		if task.State == TaskDone || task.State == TaskCancelled {
			return fmt.Errorf("task %s is %s: its description records what was planned", id, task.State)
		}
		task.Description = description
		return Validate(*payload)
	}
	return fmt.Errorf("unknown task %q", id)
}

// pruneRemoteAccessEvidence drops the records that an earlier checkpoint commit
// was reachable. Only the current checkpoint needs such a record. Records that
// a task or criterion names, and all other kinds of evidence, stay.
func pruneRemoteAccessEvidence(payload *Payload) error {
	used := map[string]bool{payload.Checkpoint.RemoteAccessEvidenceID: true}
	for _, task := range payload.Tasks {
		for _, id := range task.EvidenceIDs {
			used[id] = true
		}
	}
	for _, criterion := range payload.Acceptance {
		for _, id := range criterion.EvidenceIDs {
			used[id] = true
		}
	}
	kept := make([]Evidence, 0, len(payload.Evidence))
	for _, evidence := range payload.Evidence {
		if evidence.Kind != "remote_commit_access" || used[evidence.ID] {
			kept = append(kept, evidence)
		}
	}
	if len(kept) == len(payload.Evidence) {
		return errors.New("plan has no superseded remote access evidence")
	}
	payload.Evidence = kept
	return Validate(*payload)
}

func validateMutationReceiptEpoch(payload Payload, mutation Mutation) error {
	if mutation.ReceiptEpoch == nil {
		if payload.SchemaVersion >= receiptEpochVersion {
			return errors.New("schema v5 mutations require an explicit receipt epoch")
		}
		return nil
	}
	if *mutation.ReceiptEpoch < 0 {
		return errors.New("mutation receipt epoch cannot be negative")
	}
	if *mutation.ReceiptEpoch != payload.ReceiptEpoch {
		return fmt.Errorf("mutation receipt epoch %d does not match current epoch %d", *mutation.ReceiptEpoch, payload.ReceiptEpoch)
	}
	return nil
}

func validTaskTransition(current, next string) bool {
	if current == next {
		return true
	}
	switch current {
	case TaskPending:
		return next == TaskInProgress || next == TaskBlocked || next == TaskCancelled
	case TaskInProgress:
		return next == TaskPending || next == TaskBlocked || next == TaskDone || next == TaskCancelled
	case TaskBlocked:
		return next == TaskPending || next == TaskInProgress || next == TaskCancelled
	case TaskDone:
		return next == TaskInProgress || next == TaskCancelled
	case TaskCancelled:
		return next == TaskPending || next == TaskInProgress
	default:
		return false
	}
}
