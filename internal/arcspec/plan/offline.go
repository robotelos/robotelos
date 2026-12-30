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
	"strings"
	"time"
)

const OfflineCacheVersion = 1

// OfflineCache stores an explicit local snapshot and queued operations. It is
// an unpublished cache, never an alternate authority for issue state.
type OfflineCache struct {
	Version            int               `json:"version"`
	Repository         string            `json:"repository"`
	IssueNumber        int               `json:"issueNumber"`
	IssueDigest        string            `json:"issueDigest"`
	CanonicalCommentID int64             `json:"canonicalCommentId,omitempty"`
	BaseRevision       int               `json:"baseRevision"`
	BaseDigest         string            `json:"baseDigest"`
	BasePayload        Payload           `json:"basePayload"`
	UpdatedAt          string            `json:"updatedAt"`
	Operations         []QueuedOperation `json:"operations,omitempty"`
}

type QueuedOperation struct {
	Mutation           Mutation `json:"mutation"`
	Digest             string   `json:"digest"`
	TargetBeforeDigest string   `json:"targetBeforeDigest"`
	QueuedAt           string   `json:"queuedAt"`
}

type ReconcileStatus struct {
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
}

type OfflineReconcileResult struct {
	Statuses []ReconcileStatus `json:"statuses"`
	Payload  Payload           `json:"payload"`
	Cache    OfflineCache      `json:"cache"`
	Complete bool              `json:"complete"`
}

// NewOfflineCache captures a validated canonical snapshot for explicit offline
// work. Callers must verify the live issue body before creating it.
func NewOfflineCache(payload Payload, now time.Time, canonicalCommentIDs ...int64) (OfflineCache, error) {
	if len(canonicalCommentIDs) > 1 || len(canonicalCommentIDs) == 1 && canonicalCommentIDs[0] < 0 {
		return OfflineCache{}, errors.New("canonical comment ID must be non-negative and supplied at most once")
	}
	if err := Validate(payload); err != nil {
		return OfflineCache{}, err
	}
	base, err := clonePayload(payload)
	if err != nil {
		return OfflineCache{}, err
	}
	digest, err := PayloadDigest(base)
	if err != nil {
		return OfflineCache{}, err
	}
	cache := OfflineCache{
		Version: OfflineCacheVersion, Repository: payload.Repository, IssueNumber: payload.IssueNumber,
		IssueDigest: base.IssueDigest, BaseRevision: base.Revision, BaseDigest: digest,
		BasePayload: base, UpdatedAt: now.UTC().Format(time.RFC3339),
	}
	if len(canonicalCommentIDs) == 1 {
		cache.CanonicalCommentID = canonicalCommentIDs[0]
	}
	return cache, nil
}

// QueueOfflineOperation applies an operation to the local snapshot and records
// its base-state precondition. The canonical GitHub comment is untouched.
func QueueOfflineOperation(cache OfflineCache, mutation Mutation, now time.Time) (OfflineCache, error) {
	if err := ValidateOfflineCache(cache); err != nil {
		return OfflineCache{}, err
	}
	if mutation.Kind == "operations.rotate" {
		return OfflineCache{}, errors.New("receipt rotation is an online-only plan operation")
	}
	if mutation.Kind == "evidence.prune" {
		return OfflineCache{}, errors.New("evidence pruning is an online-only plan operation")
	}
	working, err := clonePayload(cache.BasePayload)
	if err != nil {
		return OfflineCache{}, err
	}
	seen := make(map[string]bool, len(cache.Operations)+len(cache.BasePayload.Operations))
	for _, operation := range cache.BasePayload.Operations {
		seen[receiptKey(operation.ReceiptEpoch, operation.ID)] = true
	}
	for _, queued := range cache.Operations {
		key := receiptKey(mutationReceiptEpoch(queued.Mutation), queued.Mutation.OperationID)
		if seen[key] {
			return OfflineCache{}, fmt.Errorf("offline cache repeats operation ID %q", queued.Mutation.OperationID)
		}
		seen[key] = true
		if err := applyMutation(&working, queued.Mutation); err != nil {
			return OfflineCache{}, fmt.Errorf("replay queued operation %s: %w", queued.Mutation.OperationID, err)
		}
	}
	if seen[receiptKey(mutationReceiptEpoch(mutation), mutation.OperationID)] {
		return OfflineCache{}, fmt.Errorf("operation ID %q already exists in the offline cache", mutation.OperationID)
	}
	mutation, err = cloneMutation(mutation)
	if err != nil {
		return OfflineCache{}, err
	}
	operationDigest, err := MutationDigest(mutation)
	if err != nil {
		return OfflineCache{}, err
	}
	beforeDigest, err := targetFingerprint(working, mutation)
	if err != nil {
		return OfflineCache{}, err
	}
	if err := applyMutation(&working, mutation); err != nil {
		return OfflineCache{}, err
	}
	// Some mutations leave an invalid plan, which could never be reconciled.
	if err := Validate(working); err != nil {
		return OfflineCache{}, err
	}
	cache.Operations = append(append([]QueuedOperation(nil), cache.Operations...), QueuedOperation{
		Mutation: mutation, Digest: operationDigest, TargetBeforeDigest: beforeDigest,
		QueuedAt: now.UTC().Format(time.RFC3339),
	})
	cache.UpdatedAt = now.UTC().Format(time.RFC3339)
	if err := ValidateOfflineCache(cache); err != nil {
		return OfflineCache{}, err
	}
	return cache, nil
}

// PreviewOfflineReconcile classifies queued operations against the currently
// fetched canonical state. It applies only to a copy and never writes GitHub.
func PreviewOfflineReconcile(cache OfflineCache, current Payload) ([]ReconcileStatus, Payload, error) {
	if err := ValidateOfflineCache(cache); err != nil {
		return nil, Payload{}, err
	}
	if err := Validate(current); err != nil {
		return nil, Payload{}, err
	}
	if !strings.EqualFold(cache.Repository, current.Repository) || cache.IssueNumber != current.IssueNumber || cache.IssueDigest != current.IssueDigest {
		return nil, Payload{}, errors.New("offline cache and canonical plan have different issue scope")
	}
	if cache.BasePayload.PlanID != current.PlanID {
		return nil, Payload{}, errors.New("offline cache and canonical plan have different plan identity")
	}
	shadow, err := clonePayload(current)
	if err != nil {
		return nil, Payload{}, err
	}
	statuses := make([]ReconcileStatus, 0, len(cache.Operations))
	for _, queued := range cache.Operations {
		if !identifierPattern.MatchString(queued.Mutation.OperationID) {
			return nil, Payload{}, fmt.Errorf("offline cache has invalid operation ID %q", queued.Mutation.OperationID)
		}
		digest, err := MutationDigest(queued.Mutation)
		if err != nil {
			return nil, Payload{}, err
		}
		if digest != queued.Digest {
			return nil, Payload{}, fmt.Errorf("offline operation %s digest does not match its content", queued.Mutation.OperationID)
		}
		if found, err := findOperation(shadow, queued.Mutation, queued.Digest); err != nil {
			statuses = append(statuses, ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "conflict", Reason: err.Error()})
			break
		} else if found {
			statuses = append(statuses, ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "already_applied"})
			continue
		}
		before, err := targetFingerprint(shadow, queued.Mutation)
		if err != nil || before != queued.TargetBeforeDigest {
			reason := "target state changed since the offline snapshot"
			if err != nil {
				reason = err.Error()
			}
			statuses = append(statuses, ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "conflict", Reason: reason})
			break
		}
		if len(shadow.Operations) >= operationLimit(shadow.SchemaVersion) {
			statuses = append(statuses, ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "conflict", Reason: "plan operation history has reached the record limit for its schema"})
			break
		}
		if err := applyMutation(&shadow, queued.Mutation); err != nil {
			statuses = append(statuses, ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "conflict", Reason: err.Error()})
			break
		}
		shadow.Revision++
		appliedAt := shadow.UpdatedAt
		if _, err := time.Parse(time.RFC3339, appliedAt); err != nil {
			appliedAt = queued.QueuedAt
		}
		shadow.UpdatedAt = appliedAt
		shadow.Operations = append(shadow.Operations, Operation{
			ID: queued.Mutation.OperationID, Digest: queued.Digest, ReceiptEpoch: mutationReceiptEpoch(queued.Mutation),
			Revision: shadow.Revision, AppliedAt: appliedAt,
		})
		if err := Validate(shadow); err != nil {
			statuses = append(statuses, ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "conflict", Reason: "operation cannot be recorded in the current canonical plan: " + err.Error()})
			break
		}
		if _, err := Render(shadow); err != nil {
			statuses = append(statuses, ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "conflict", Reason: "operation would exceed the canonical plan comment limit"})
			break
		}
		statuses = append(statuses, ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "replayable"})
	}
	return statuses, shadow, nil
}

// ReconcileOffline applies queued work serially and saves the cache after every
// acknowledged operation. A nil persist callback is rejected so a command
// cannot silently discard unresolved local work.
func ReconcileOffline(ctx context.Context, store Store, repository string, number int, cache OfflineCache, now time.Time, persist func(OfflineCache) error) (OfflineReconcileResult, error) {
	if persist == nil {
		return OfflineReconcileResult{}, errors.New("offline reconcile requires a durable cache writer")
	}
	if err := ValidateOfflineCache(cache); err != nil {
		return OfflineReconcileResult{}, err
	}
	issue, err := store.GetIssue(ctx, repository, number)
	if err != nil {
		return OfflineReconcileResult{}, err
	}
	user, err := store.AuthenticatedUser(ctx)
	if err != nil {
		return OfflineReconcileResult{}, err
	}
	comments, err := store.ListIssueComments(ctx, repository, number)
	if err != nil {
		return OfflineReconcileResult{}, err
	}
	comment, err := findCanonicalComment(comments)
	if err != nil {
		return OfflineReconcileResult{}, err
	}
	if comment == nil {
		return OfflineReconcileResult{}, ErrNoPlan
	}
	if comment.Author != user {
		return OfflineReconcileResult{}, fmt.Errorf("managed plan comment is owned by %q, authenticated user is %q", comment.Author, user)
	}
	payload, err := ParseComment(comment.Body)
	if err != nil {
		return OfflineReconcileResult{}, err
	}
	if !strings.EqualFold(payload.Repository, repository) || payload.IssueNumber != number || payload.IssueDigest != IssueBodyDigest(issue.Body) || !strings.EqualFold(cache.Repository, repository) || cache.IssueNumber != number || cache.IssueDigest != payload.IssueDigest {
		return OfflineReconcileResult{}, errors.New("offline cache is stale or belongs to a different issue scope")
	}
	if cache.BasePayload.PlanID != payload.PlanID {
		return OfflineReconcileResult{}, errors.New("offline cache belongs to a different plan identity")
	}
	if cache.CanonicalCommentID != 0 && cache.CanonicalCommentID != comment.ID {
		return OfflineReconcileResult{}, errors.New("canonical plan comment identity changed since offline snapshot")
	}
	// Legacy caches may not contain the comment ID. Bind this reconciliation to
	// the canonical comment observed above before issuing any mutation.
	cache.CanonicalCommentID = comment.ID
	result := OfflineReconcileResult{Payload: payload, Cache: cache}
	preflight, _, err := PreviewOfflineReconcile(cache, payload)
	if err != nil {
		return OfflineReconcileResult{}, err
	}
	for _, status := range preflight {
		if status.Status != "conflict" && status.Status != "unknown" {
			continue
		}
		result.Statuses = preflight
		result.Complete = false
		return result, nil
	}
	queueOrder := make([]string, len(cache.Operations))
	statusesByOperation := make(map[string]ReconcileStatus, len(cache.Operations))
	for index, queued := range cache.Operations {
		key := receiptKey(mutationReceiptEpoch(queued.Mutation), queued.Mutation.OperationID)
		queueOrder[index] = key
		if preflight[index].Status == "already_applied" {
			statusesByOperation[key] = preflight[index]
		}
	}
	syncStatuses := func() {
		result.Statuses = result.Statuses[:0]
		for _, key := range queueOrder {
			if status, ok := statusesByOperation[key]; ok {
				result.Statuses = append(result.Statuses, status)
			}
		}
	}
	// Canonical receipts can acknowledge entries anywhere in the offline
	// queue. Remove all of them before writing the new base snapshot so no
	// intermediate cache contains a receipt in both its base and queue.
	var acknowledged []Mutation
	rebasedCache, acknowledged, err := rebaseAcknowledgedOfflineOperations(result.Cache, result.Payload, now)
	if err != nil {
		return result, err
	}
	result.Cache = rebasedCache
	if len(acknowledged) > 0 {
		for _, mutation := range acknowledged {
			key := receiptKey(mutationReceiptEpoch(mutation), mutation.OperationID)
			statusesByOperation[key] = ReconcileStatus{OperationID: mutation.OperationID, Status: "already_applied"}
		}
		if err := persist(result.Cache); err != nil {
			result.Cache = cache
			result.Complete = false
			syncStatuses()
			return result, fmt.Errorf("persist reconciled offline cache: %w", err)
		}
	}
	for len(result.Cache.Operations) > 0 {
		queued := result.Cache.Operations[0]
		operationExists, err := findOperation(result.Payload, queued.Mutation, queued.Digest)
		if err != nil {
			statusesByOperation[receiptKey(mutationReceiptEpoch(queued.Mutation), queued.Mutation.OperationID)] = ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "conflict", Reason: err.Error()}
			result.Complete = false
			break
		}
		if operationExists {
			previousCache := result.Cache
			rebasedCache, acknowledged, err := rebaseAcknowledgedOfflineOperations(result.Cache, result.Payload, now)
			if err != nil {
				syncStatuses()
				return result, err
			}
			result.Cache = rebasedCache
			for _, mutation := range acknowledged {
				statusesByOperation[receiptKey(mutationReceiptEpoch(mutation), mutation.OperationID)] = ReconcileStatus{OperationID: mutation.OperationID, Status: "already_applied"}
			}
			if err := persist(result.Cache); err != nil {
				result.Cache = previousCache
				result.Complete = false
				syncStatuses()
				return result, fmt.Errorf("persist reconciled offline cache: %w", err)
			}
			continue
		}
		before, err := targetFingerprint(result.Payload, queued.Mutation)
		if err != nil || before != queued.TargetBeforeDigest {
			reason := "target state changed since the offline snapshot"
			if err != nil {
				reason = err.Error()
			}
			statusesByOperation[receiptKey(mutationReceiptEpoch(queued.Mutation), queued.Mutation.OperationID)] = ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "conflict", Reason: reason}
			result.Complete = false
			break
		}
		baseDigest, err := PayloadDigest(result.Payload)
		if err != nil {
			syncStatuses()
			return result, err
		}
		var updated MutationResult
		updated, err = UpdateCanonicalForComment(ctx, store, repository, number, result.Payload.Revision, baseDigest, queued.Mutation, result.Cache.CanonicalCommentID, now)
		if err != nil {
			statusesByOperation[receiptKey(mutationReceiptEpoch(queued.Mutation), queued.Mutation.OperationID)] = ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: "unknown", Reason: err.Error()}
			result.Complete = false
			syncStatuses()
			return result, err
		}
		result.Payload = updated.Payload
		status := "applied"
		if updated.Recovered {
			status = "already_applied"
		}
		statusesByOperation[receiptKey(mutationReceiptEpoch(queued.Mutation), queued.Mutation.OperationID)] = ReconcileStatus{OperationID: queued.Mutation.OperationID, Status: status}
		previousCache := result.Cache
		rebasedCache, acknowledged, err := rebaseAcknowledgedOfflineOperations(result.Cache, result.Payload, now)
		if err != nil {
			result.Cache = previousCache
			for _, pending := range previousCache.Operations {
				if _, receiptErr := findOperation(result.Payload, pending.Mutation, pending.Digest); receiptErr != nil {
					statusesByOperation[receiptKey(mutationReceiptEpoch(pending.Mutation), pending.Mutation.OperationID)] = ReconcileStatus{OperationID: pending.Mutation.OperationID, Status: "conflict", Reason: receiptErr.Error()}
				}
			}
			syncStatuses()
			return result, err
		}
		result.Cache = rebasedCache
		for _, mutation := range acknowledged {
			key := receiptKey(mutationReceiptEpoch(mutation), mutation.OperationID)
			if key != receiptKey(mutationReceiptEpoch(queued.Mutation), queued.Mutation.OperationID) {
				statusesByOperation[key] = ReconcileStatus{OperationID: mutation.OperationID, Status: "already_applied"}
			}
		}
		if err := persist(result.Cache); err != nil {
			result.Cache = previousCache
			result.Complete = false
			syncStatuses()
			return result, fmt.Errorf("plan persisted online but local offline cache update failed: %w", err)
		}
	}
	result.Complete = len(result.Cache.Operations) == 0
	syncStatuses()
	return result, nil
}

func rebaseAcknowledgedOfflineOperations(cache OfflineCache, payload Payload, now time.Time) (OfflineCache, []Mutation, error) {
	remaining := make([]QueuedOperation, 0, len(cache.Operations))
	acknowledged := make([]Mutation, 0)
	for _, queued := range cache.Operations {
		found, err := findOperation(payload, queued.Mutation, queued.Digest)
		if err != nil {
			return OfflineCache{}, nil, fmt.Errorf("reconcile offline operation %s: %w", queued.Mutation.OperationID, err)
		}
		if found {
			acknowledged = append(acknowledged, queued.Mutation)
		} else {
			remaining = append(remaining, queued)
		}
	}
	if len(acknowledged) == 0 {
		return cache, nil, nil
	}
	cache.Operations = remaining
	copyPayload, err := clonePayload(payload)
	if err != nil {
		return OfflineCache{}, nil, err
	}
	cache.BasePayload = copyPayload
	cache.BaseRevision = copyPayload.Revision
	cache.IssueDigest = copyPayload.IssueDigest
	cache.BaseDigest, err = PayloadDigest(copyPayload)
	if err != nil {
		return OfflineCache{}, nil, err
	}
	cache.UpdatedAt = now.UTC().Format(time.RFC3339)
	return cache, acknowledged, nil
}

func ValidateOfflineCache(cache OfflineCache) error {
	if cache.Version != OfflineCacheVersion {
		return fmt.Errorf("unsupported offline cache version %d", cache.Version)
	}
	if cache.CanonicalCommentID < 0 {
		return errors.New("offline cache has an invalid canonical comment identity")
	}
	if !strings.EqualFold(cache.Repository, cache.BasePayload.Repository) || cache.IssueNumber != cache.BasePayload.IssueNumber || cache.IssueDigest != cache.BasePayload.IssueDigest || cache.BaseRevision != cache.BasePayload.Revision {
		return errors.New("offline cache identity does not match its base payload")
	}
	if err := Validate(cache.BasePayload); err != nil {
		return fmt.Errorf("invalid offline base payload: %w", err)
	}
	digest, err := PayloadDigest(cache.BasePayload)
	if err != nil {
		return err
	}
	if cache.BaseDigest != digest {
		return errors.New("offline cache base digest does not match its payload")
	}
	if _, err := time.Parse(time.RFC3339, cache.UpdatedAt); err != nil {
		return errors.New("offline cache has invalid updatedAt timestamp")
	}
	baseOperationCount := len(cache.BasePayload.Operations)
	queuedOperationCount := len(cache.Operations)
	limit := operationLimit(cache.BasePayload.SchemaVersion)
	if baseOperationCount > limit || queuedOperationCount > limit-baseOperationCount {
		return errors.New("offline cache exceeds the supported operation history")
	}
	working, err := clonePayload(cache.BasePayload)
	if err != nil {
		return err
	}
	seenOperations := make(map[string]bool, MaxRecordedOperations)
	for _, operation := range cache.BasePayload.Operations {
		seenOperations[receiptKey(operation.ReceiptEpoch, operation.ID)] = true
	}
	for _, operation := range cache.Operations {
		key := receiptKey(mutationReceiptEpoch(operation.Mutation), operation.Mutation.OperationID)
		if seenOperations[key] {
			return fmt.Errorf("offline cache repeats operation ID %q", operation.Mutation.OperationID)
		}
		seenOperations[key] = true
		if _, err := time.Parse(time.RFC3339, operation.QueuedAt); err != nil {
			return fmt.Errorf("offline operation %s has invalid queuedAt timestamp", operation.Mutation.OperationID)
		}
		if !sha256Pattern.MatchString(operation.TargetBeforeDigest) {
			return fmt.Errorf("offline operation %s has invalid target precondition", operation.Mutation.OperationID)
		}
		if !identifierPattern.MatchString(operation.Mutation.OperationID) {
			return fmt.Errorf("offline operation ID %q is invalid", operation.Mutation.OperationID)
		}
		digest, err := MutationDigest(operation.Mutation)
		if err != nil || digest != operation.Digest {
			return fmt.Errorf("offline operation %s digest does not match its content", operation.Mutation.OperationID)
		}
		before, err := targetFingerprint(working, operation.Mutation)
		if err != nil || before != operation.TargetBeforeDigest {
			return fmt.Errorf("offline operation %s target precondition does not match the cached base state", operation.Mutation.OperationID)
		}
		if err := applyMutation(&working, operation.Mutation); err != nil {
			return fmt.Errorf("offline operation %s is invalid against its cached base: %w", operation.Mutation.OperationID, err)
		}
	}
	return nil
}

func targetFingerprint(payload Payload, mutation Mutation) (string, error) {
	var target any
	switch mutation.Kind {
	case "task.state", "task.dependencies":
		for _, task := range payload.Tasks {
			if task.ID != mutation.TargetID {
				continue
			}
			dependencies := make([]struct{ ID, State string }, 0, len(task.DependsOn))
			for _, dependencyID := range task.DependsOn {
				for _, dependency := range payload.Tasks {
					if dependency.ID == dependencyID {
						dependencies = append(dependencies, struct{ ID, State string }{ID: dependency.ID, State: dependency.State})
					}
				}
			}
			target = struct {
				State           string
				Blockers        []string
				CompletionProof string
				EvidenceIDs     []string
				DependsOn       []string
				Dependencies    any
			}{task.State, task.Blockers, task.CompletionProof, task.EvidenceIDs, task.DependsOn, dependencies}
			break
		}
	case "task.describe":
		for _, task := range payload.Tasks {
			if task.ID == mutation.TargetID {
				target = struct{ State, Description string }{task.State, task.Description}
				break
			}
		}
	case "acceptance.state":
		for _, criterion := range payload.Acceptance {
			if criterion.ID == mutation.TargetID {
				target = struct {
					State       string
					Rationale   string
					EvidenceIDs []string
				}{criterion.State, criterion.Rationale, criterion.EvidenceIDs}
				break
			}
		}
	case "checkpoint.set":
		target = payload.Checkpoint
	case "evidence.add":
		if mutation.Evidence == nil {
			return "", errors.New("evidence.add requires an evidence record")
		}
		var found bool
		for _, item := range payload.Evidence {
			if item.ID == mutation.Evidence.ID {
				target = item
				found = true
				break
			}
		}
		if !found {
			target = struct {
				Exists bool
				ID     string
			}{Exists: false, ID: mutation.Evidence.ID}
		}
	case "evidence.reference":
		for _, item := range payload.Evidence {
			if item.ID == mutation.TargetID {
				target = item
				break
			}
		}
	default:
		return "", fmt.Errorf("unsupported offline mutation kind %q", mutation.Kind)
	}
	if target == nil {
		return "", fmt.Errorf("offline operation target %q was not found", mutation.TargetID)
	}
	encoded, err := json.Marshal(target)
	if err != nil {
		return "", fmt.Errorf("encode operation target: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func clonePayload(payload Payload) (Payload, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return Payload{}, fmt.Errorf("encode plan for copy: %w", err)
	}
	var cloned Payload
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return Payload{}, fmt.Errorf("decode plan copy: %w", err)
	}
	return cloned, nil
}

func cloneMutation(mutation Mutation) (Mutation, error) {
	encoded, err := json.Marshal(mutation)
	if err != nil {
		return Mutation{}, fmt.Errorf("encode operation for copy: %w", err)
	}
	var cloned Mutation
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return Mutation{}, fmt.Errorf("decode operation copy: %w", err)
	}
	return cloned, nil
}

func findOperation(payload Payload, mutation Mutation, digest string) (bool, error) {
	for _, operation := range payload.Operations {
		if operation.ID != mutation.OperationID || operation.ReceiptEpoch != mutationReceiptEpoch(mutation) {
			continue
		}
		if operation.Digest != digest {
			return false, fmt.Errorf("operation ID %q already exists with different content", mutation.OperationID)
		}
		return true, nil
	}
	return false, nil
}
