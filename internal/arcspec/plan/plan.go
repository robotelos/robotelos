// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package plan defines and renders the versioned GitHub issue-plan payload.
package plan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	Marker = "robotelos-implementation-plan"
	// SchemaVersion is the format of a new plan. Compressed JSON has no text that
	// a GitHub client can rewrite; a cloud session puts plain links into code marks.
	SchemaVersion           = compressedFormatVersion
	legacyVersion           = 1
	auditCompactionVersion  = 2
	compactFormatVersion    = 3
	compressedFormatVersion = 4
	receiptEpochVersion     = 5
	// MaxCommentBytes keeps a 1 KiB margin below the 64 KiB GitHub comment cap.
	MaxCommentBytes = 63 * 1024

	MarkerBegin     = "<!-- robotelos-plan:managed:v1:begin -->"
	MarkerEnd       = "<!-- robotelos-plan:managed:v1:end -->"
	PayloadBegin    = "<!-- robotelos-plan:payload:begin -->"
	PayloadEnd      = "<!-- robotelos-plan:payload:end -->"
	ProjectionBegin = "<!-- robotelos-plan:projection:v1:begin -->"
	ProjectionEnd   = "<!-- robotelos-plan:projection:v1:end -->"
)

const (
	TaskPending    = "pending"
	TaskInProgress = "in_progress"
	TaskBlocked    = "blocked"
	TaskDone       = "done"
	TaskCancelled  = "cancelled"
)

const (
	CriterionNotVerified   = "not_verified"
	CriterionPassed        = "passed"
	CriterionFailed        = "failed"
	CriterionBlocked       = "blocked"
	CriterionStale         = "stale"
	CriterionNotApplicable = "not_applicable"
)

var (
	repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	sha256Pattern     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	identifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	criterionPattern  = regexp.MustCompile(`^AC-[A-Za-z0-9][A-Za-z0-9._-]{0,61}$`)
)

// Payload is the canonical state stored in a managed GitHub issue comment.
type Payload struct {
	Marker         string      `json:"marker" yaml:"marker"`
	SchemaVersion  int         `json:"schemaVersion" yaml:"schemaVersion"`
	PlanID         string      `json:"planId" yaml:"planId"`
	DraftDigest    string      `json:"draftDigest" yaml:"draftDigest"`
	Revision       int         `json:"revision" yaml:"revision"`
	Repository     string      `json:"repository" yaml:"repository"`
	IssueNumber    int         `json:"issueNumber" yaml:"issueNumber"`
	IssueDigest    string      `json:"issueDigest" yaml:"issueDigest"`
	IssueUpdatedAt string      `json:"issueUpdatedAt,omitempty" yaml:"issueUpdatedAt,omitempty"`
	CreatedAt      string      `json:"createdAt" yaml:"createdAt"`
	UpdatedAt      string      `json:"updatedAt" yaml:"updatedAt"`
	Objective      string      `json:"objective" yaml:"objective"`
	Scope          []string    `json:"scope,omitempty" yaml:"scope,omitempty"`
	NonGoals       []string    `json:"nonGoals,omitempty" yaml:"nonGoals,omitempty"`
	References     []string    `json:"references,omitempty" yaml:"references,omitempty"`
	Acceptance     []Criterion `json:"acceptanceCriteria" yaml:"acceptanceCriteria"`
	Tasks          []Task      `json:"tasks" yaml:"tasks"`
	Evidence       []Evidence  `json:"evidence,omitempty" yaml:"evidence,omitempty"`
	Operations     []Operation `json:"operations,omitempty" yaml:"operations,omitempty"`
	Blockers       []string    `json:"blockers,omitempty" yaml:"blockers,omitempty"`
	OpenDecisions  []Decision  `json:"openDecisions,omitempty" yaml:"openDecisions,omitempty"`
	Checkpoint     Checkpoint  `json:"checkpoint" yaml:"checkpoint,omitempty"`
	ReceiptEpoch   int         `json:"receiptEpoch,omitempty" yaml:"receiptEpoch,omitempty"`
}

type Criterion struct {
	ID          string   `json:"id" yaml:"id"`
	Text        string   `json:"text" yaml:"text"`
	IssueText   string   `json:"issueText" yaml:"issueText"`
	State       string   `json:"state" yaml:"state"`
	TaskIDs     []string `json:"taskIds" yaml:"taskIds"`
	Checks      []string `json:"checks,omitempty" yaml:"checks,omitempty"`
	EvidenceIDs []string `json:"evidenceIds,omitempty" yaml:"evidenceIds,omitempty"`
	Rationale   string   `json:"rationale,omitempty" yaml:"rationale,omitempty"`
}

type Task struct {
	ID              string   `json:"id" yaml:"id"`
	Title           string   `json:"title" yaml:"title"`
	Description     string   `json:"description,omitempty" yaml:"description,omitempty"`
	State           string   `json:"state" yaml:"state"`
	DependsOn       []string `json:"dependsOn,omitempty" yaml:"dependsOn,omitempty"`
	AcceptanceIDs   []string `json:"acceptanceIds" yaml:"acceptanceIds"`
	Blockers        []string `json:"blockers,omitempty" yaml:"blockers,omitempty"`
	EvidenceIDs     []string `json:"evidenceIds,omitempty" yaml:"evidenceIds,omitempty"`
	CompletionProof string   `json:"completionProof,omitempty" yaml:"completionProof,omitempty"`
}

type Evidence struct {
	ID            string   `json:"id" yaml:"id"`
	Kind          string   `json:"kind" yaml:"kind"`
	Reference     string   `json:"reference" yaml:"reference"`
	Result        string   `json:"result" yaml:"result"`
	CheckID       string   `json:"checkId,omitempty" yaml:"checkId,omitempty"`
	AcceptanceIDs []string `json:"acceptanceIds,omitempty" yaml:"acceptanceIds,omitempty"`
	CodeRevision  string   `json:"codeRevision,omitempty" yaml:"codeRevision,omitempty"`
	ObservedAt    string   `json:"observedAt" yaml:"observedAt"`
}

type Operation struct {
	ID                string `json:"id" yaml:"id"`
	Digest            string `json:"digest" yaml:"digest"`
	ReceiptEpoch      int    `json:"receiptEpoch,omitempty" yaml:"receiptEpoch,omitempty"`
	Revision          int    `json:"revision,omitempty" yaml:"revision,omitempty"`
	AppliedAt         string `json:"appliedAt,omitempty" yaml:"appliedAt,omitempty"`
	MetadataCompacted bool   `json:"metadataCompacted,omitempty" yaml:"metadataCompacted,omitempty"`
}

type Decision struct {
	ID         string   `json:"id" yaml:"id"`
	Text       string   `json:"text" yaml:"text"`
	State      string   `json:"state" yaml:"state"`
	References []string `json:"references,omitempty" yaml:"references,omitempty"`
}

// Checkpoint deliberately distinguishes a recorded local ref from a ref known
// to be accessible on an authorized remote.
type Checkpoint struct {
	Branch                   string `json:"branch,omitempty" yaml:"branch,omitempty"`
	Commit                   string `json:"commit,omitempty" yaml:"commit,omitempty"`
	PullRequest              string `json:"pullRequest,omitempty" yaml:"pullRequest,omitempty"`
	CommitRemotelyAccessible bool   `json:"commitRemotelyAccessible" yaml:"commitRemotelyAccessible"`
	RemoteAccessEvidenceID   string `json:"remoteAccessEvidenceId,omitempty" yaml:"remoteAccessEvidenceId,omitempty"`
	ObservedAt               string `json:"observedAt,omitempty" yaml:"observedAt,omitempty"`
}

// IssueBodyDigest returns the SHA-256 digest of the scope in a GitHub issue
// body. The generated status block and check marks report progress, so they do
// not count as scope. Every other byte does.
func IssueBodyDigest(body string) string {
	digest := sha256.Sum256([]byte(issueScope(body)))
	return hex.EncodeToString(digest[:])
}

// PayloadDigest returns the stable digest used for optimistic plan revisions.
func PayloadDigest(payload Payload) (string, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode plan payload: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func Validate(payload Payload) error {
	if payload.Marker != Marker || payload.SchemaVersion < legacyVersion || payload.SchemaVersion > receiptEpochVersion {
		return errors.New("unsupported plan marker or schema version")
	}
	if payload.SchemaVersion >= receiptEpochVersion && payload.ReceiptEpoch == 0 || payload.ReceiptEpoch < 0 || payload.SchemaVersion < receiptEpochVersion && payload.ReceiptEpoch != 0 {
		return errors.New("plan receipt epoch is invalid for its schema version")
	}
	if !sha256Pattern.MatchString(payload.PlanID) || !sha256Pattern.MatchString(payload.IssueDigest) || !sha256Pattern.MatchString(payload.DraftDigest) {
		return errors.New("plan ID, draft digest, and issue digest must be lowercase SHA-256 values")
	}
	if payload.Revision < 1 {
		return errors.New("plan revision must be positive")
	}
	if err := validateRepository(payload.Repository); err != nil {
		return err
	}
	if payload.IssueNumber < 1 {
		return errors.New("repository-qualified issue identity is invalid")
	}
	if strings.TrimSpace(payload.Objective) == "" {
		return errors.New("plan objective is required")
	}
	criteria := make(map[string]Criterion, len(payload.Acceptance))
	for _, criterion := range payload.Acceptance {
		if !criterionPattern.MatchString(criterion.ID) {
			return fmt.Errorf("invalid acceptance criterion ID %q: use the form AC-001", criterion.ID)
		}
		if _, exists := criteria[criterion.ID]; exists {
			return fmt.Errorf("duplicate acceptance criterion %s", criterion.ID)
		}
		if strings.TrimSpace(criterion.Text) == "" {
			return fmt.Errorf("acceptance criterion %s has no text", criterion.ID)
		}
		if !validCriterionState(criterion.State) {
			return fmt.Errorf("acceptance criterion %s has invalid state %q", criterion.ID, criterion.State)
		}
		if criterion.State == CriterionNotApplicable && strings.TrimSpace(criterion.Rationale) == "" {
			return fmt.Errorf("not-applicable criterion %s needs an explicit rationale", criterion.ID)
		}
		if criterion.State == CriterionPassed && len(criterion.EvidenceIDs) == 0 {
			return fmt.Errorf("passed acceptance criterion %s requires verified evidence", criterion.ID)
		}
		seenChecks := make(map[string]bool, len(criterion.Checks))
		for _, check := range criterion.Checks {
			if strings.TrimSpace(check) == "" {
				return fmt.Errorf("acceptance criterion %s has an empty check ID", criterion.ID)
			}
			if check != strings.TrimSpace(check) {
				return fmt.Errorf("acceptance criterion %s check ID %q has surrounding whitespace", criterion.ID, check)
			}
			if seenChecks[check] {
				return fmt.Errorf("acceptance criterion %s has duplicate check ID %q", criterion.ID, check)
			}
			seenChecks[check] = true
		}
		criteria[criterion.ID] = criterion
	}
	if len(criteria) == 0 {
		return errors.New("plan has no acceptance criteria")
	}
	tasks := make(map[string]Task, len(payload.Tasks))
	for _, task := range payload.Tasks {
		if !identifierPattern.MatchString(task.ID) || strings.HasPrefix(task.ID, "AC-") {
			return fmt.Errorf("invalid task ID %q: use the form T-001", task.ID)
		}
		if _, exists := tasks[task.ID]; exists {
			return fmt.Errorf("duplicate task ID %s", task.ID)
		}
		if strings.TrimSpace(task.Title) == "" {
			return fmt.Errorf("task %s has no title", task.ID)
		}
		if err := validateDescription(task.Description); err != nil {
			return fmt.Errorf("task %s: %w", task.ID, err)
		}
		if !validTaskState(task.State) {
			return fmt.Errorf("task %s has invalid state %q", task.ID, task.State)
		}
		if task.State == TaskBlocked && len(task.Blockers) == 0 {
			return fmt.Errorf("blocked task %s needs a blocker description", task.ID)
		}
		if task.State == TaskCancelled && len(task.Blockers) == 0 {
			return fmt.Errorf("cancelled task %s needs a reason", task.ID)
		}
		if task.State == TaskDone && len(task.EvidenceIDs) == 0 && strings.TrimSpace(task.CompletionProof) == "" {
			return fmt.Errorf("done task %s requires evidence or completion proof", task.ID)
		}
		tasks[task.ID] = task
	}
	if len(tasks) == 0 {
		return errors.New("plan has no tasks")
	}
	evidenceByID := make(map[string]Evidence, len(payload.Evidence))
	for _, item := range payload.Evidence {
		if !identifierPattern.MatchString(item.ID) {
			return fmt.Errorf("invalid evidence ID %q", item.ID)
		}
		if _, exists := evidenceByID[item.ID]; exists {
			return fmt.Errorf("duplicate evidence ID %s", item.ID)
		}
		if strings.TrimSpace(item.Kind) == "" || strings.TrimSpace(item.Reference) == "" || strings.TrimSpace(item.Result) == "" {
			return fmt.Errorf("evidence %s needs kind, reference, and result", item.ID)
		}
		if _, err := time.Parse(time.RFC3339, item.ObservedAt); err != nil {
			return fmt.Errorf("evidence %s has invalid observedAt timestamp", item.ID)
		}
		for _, acceptanceID := range item.AcceptanceIDs {
			if _, exists := criteria[acceptanceID]; !exists {
				return fmt.Errorf("evidence %s references unknown acceptance criterion %s", item.ID, acceptanceID)
			}
		}
		evidenceByID[item.ID] = item
	}
	if limit := operationLimit(payload.SchemaVersion); len(payload.Operations) > limit {
		return fmt.Errorf("plan operation history exceeds the %d-record limit", limit)
	}
	seenOperations := make(map[string]bool, len(payload.Operations))
	for _, operation := range payload.Operations {
		operationKey := receiptKey(operation.ReceiptEpoch, operation.ID)
		if !identifierPattern.MatchString(operation.ID) || seenOperations[operationKey] {
			return fmt.Errorf("invalid or duplicate operation ID %q", operation.ID)
		}
		if operation.ReceiptEpoch < 0 || operation.ReceiptEpoch > payload.ReceiptEpoch || payload.SchemaVersion < receiptEpochVersion && operation.ReceiptEpoch != 0 {
			return fmt.Errorf("operation %s has an invalid receipt epoch", operation.ID)
		}
		if !sha256Pattern.MatchString(operation.Digest) {
			return fmt.Errorf("operation %s has invalid digest or revision", operation.ID)
		}
		if operation.MetadataCompacted {
			if payload.SchemaVersion < auditCompactionVersion || operation.Revision != 0 || operation.AppliedAt != "" {
				return fmt.Errorf("operation %s has invalid compacted metadata", operation.ID)
			}
			// Explicitly compacted operation records retain the identity/digest
			// needed for idempotent retry detection while dropping audit metadata.
		} else {
			if operation.Revision < 2 || operation.Revision > payload.Revision || operation.AppliedAt == "" {
				return fmt.Errorf("operation %s has invalid digest or revision", operation.ID)
			}
			if _, err := time.Parse(time.RFC3339, operation.AppliedAt); err != nil {
				return fmt.Errorf("operation %s has invalid appliedAt timestamp", operation.ID)
			}
		}
		seenOperations[operationKey] = true
	}
	for _, decision := range payload.OpenDecisions {
		if !identifierPattern.MatchString(decision.ID) || strings.TrimSpace(decision.Text) == "" {
			return errors.New("open decision needs a valid ID and nonempty text")
		}
		switch decision.State {
		case "open", "decided", "deferred":
		default:
			return fmt.Errorf("open decision %s has invalid state %q", decision.ID, decision.State)
		}
	}
	taskMappings := make(map[string]map[string]bool, len(criteria))
	for id := range criteria {
		taskMappings[id] = make(map[string]bool)
	}
	for _, task := range payload.Tasks {
		for _, dependency := range task.DependsOn {
			dependencyTask, exists := tasks[dependency]
			if !exists {
				return fmt.Errorf("task %s depends on unknown task %s", task.ID, dependency)
			}
			// Work may build on a task that is still under way, for example on a pull request that waits
			// for its merge. That task may get blocked afterwards, so blocked counts as started here.
			if task.State == TaskInProgress && (dependencyTask.State == TaskPending || dependencyTask.State == TaskCancelled) {
				return fmt.Errorf("task %s cannot be active before dependency %s is started", task.ID, dependency)
			}
			if task.State == TaskDone && dependencyTask.State != TaskDone {
				return fmt.Errorf("task %s cannot be done before dependency %s is done", task.ID, dependency)
			}
		}
		for _, acceptanceID := range task.AcceptanceIDs {
			if _, exists := criteria[acceptanceID]; !exists {
				return fmt.Errorf("task %s maps unknown acceptance criterion %s", task.ID, acceptanceID)
			}
			if taskMappings[acceptanceID][task.ID] {
				return fmt.Errorf("task %s duplicates acceptance mapping %s", task.ID, acceptanceID)
			}
			taskMappings[acceptanceID][task.ID] = true
		}
	}
	for id, criterion := range criteria {
		for _, taskID := range criterion.TaskIDs {
			if _, exists := tasks[taskID]; !exists {
				return fmt.Errorf("acceptance criterion %s maps unknown task %s", id, taskID)
			}
			if !taskMappings[id][taskID] {
				return fmt.Errorf("task/acceptance mappings disagree for %s and %s", taskID, id)
			}
		}
		if len(taskMappings[id]) != len(criterion.TaskIDs) {
			return fmt.Errorf("task/acceptance mappings disagree for criterion %s", id)
		}
	}
	for _, task := range payload.Tasks {
		for _, evidenceID := range task.EvidenceIDs {
			if _, exists := evidenceByID[evidenceID]; !exists {
				return fmt.Errorf("task %s references unknown evidence %s", task.ID, evidenceID)
			}
		}
	}
	for _, criterion := range payload.Acceptance {
		passedChecks := make(map[string]bool)
		for _, evidenceID := range criterion.EvidenceIDs {
			item, exists := evidenceByID[evidenceID]
			if !exists {
				return fmt.Errorf("acceptance criterion %s references unknown evidence %s", criterion.ID, evidenceID)
			}
			if criterion.State == CriterionPassed && (item.Result != "passed" || !contains(item.AcceptanceIDs, criterion.ID) || item.CheckID == "" || !contains(criterion.Checks, item.CheckID) || payload.Checkpoint.Commit == "" || item.CodeRevision != payload.Checkpoint.Commit) {
				return fmt.Errorf("passed acceptance criterion %s requires current passing check evidence for that criterion and code revision", criterion.ID)
			}
			if item.Result == "passed" && contains(item.AcceptanceIDs, criterion.ID) && contains(criterion.Checks, item.CheckID) && isCommitID(payload.Checkpoint.Commit) && item.CodeRevision == payload.Checkpoint.Commit {
				passedChecks[item.CheckID] = true
			}
		}
		if criterion.State == CriterionPassed {
			for _, check := range criterion.Checks {
				if !passedChecks[check] {
					return fmt.Errorf("passed acceptance criterion %s is missing current passing evidence for check %s", criterion.ID, check)
				}
			}
		}
	}
	if payload.Checkpoint.CommitRemotelyAccessible {
		item, exists := evidenceByID[payload.Checkpoint.RemoteAccessEvidenceID]
		if !isCommitID(payload.Checkpoint.Commit) || !exists || item.Kind != "remote_commit_access" || item.Result != "verified" || item.CodeRevision != payload.Checkpoint.Commit {
			return errors.New("remotely accessible commit claim requires remote access evidence for the same commit")
		}
	} else if payload.Checkpoint.RemoteAccessEvidenceID != "" {
		return errors.New("remote access evidence cannot be set while commit is not marked remotely accessible")
	}
	if payload.Checkpoint.Commit != "" && !isCommitID(payload.Checkpoint.Commit) {
		return errors.New("checkpoint commit must be a lowercase Git object ID")
	}
	if payload.Checkpoint.Branch != "" || payload.Checkpoint.Commit != "" || payload.Checkpoint.PullRequest != "" {
		if _, err := time.Parse(time.RFC3339, payload.Checkpoint.ObservedAt); err != nil {
			return errors.New("code checkpoint has a missing or invalid observedAt timestamp: with a branch, commit or pull request it needs one such as 2026-12-29T12:00:00Z")
		}
	}
	return validateTaskDependencies(tasks)
}

// ValidateCoverage checks the plan's completeness in addition to its
// structural integrity. Read-only recovery commands can use Validate to show
// uncovered criteria; initialization and explicit validation use this stricter
// check before claiming a complete task map.
func ValidateCoverage(payload Payload) error {
	if err := Validate(payload); err != nil {
		return err
	}
	for _, criterion := range payload.Acceptance {
		if len(criterion.TaskIDs) == 0 {
			return fmt.Errorf("uncovered acceptance criterion %s", criterion.ID)
		}
	}
	return nil
}

func contains(values []string, value string) bool {
	return slices.Contains(values, value)
}

func isCommitID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func receiptKey(epoch int, id string) string {
	return fmt.Sprintf("%d\x00%s", epoch, id)
}

func validTaskState(state string) bool {
	switch state {
	case TaskPending, TaskInProgress, TaskBlocked, TaskDone, TaskCancelled:
		return true
	default:
		return false
	}
}

func validCriterionState(state string) bool {
	switch state {
	case CriterionNotVerified, CriterionPassed, CriterionFailed, CriterionBlocked, CriterionStale, CriterionNotApplicable:
		return true
	default:
		return false
	}
}

func validateTaskDependencies(tasks map[string]Task) error {
	ids := make([]string, 0, len(tasks))
	for id := range tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	marks := make(map[string]uint8, len(tasks))
	stack := make([]string, 0, len(tasks))
	var visit func(string) error
	visit = func(id string) error {
		if marks[id] == 2 {
			return nil
		}
		if marks[id] == 1 {
			return fmt.Errorf("task dependency cycle: %s", strings.Join(append(stack, id), " -> "))
		}
		marks[id] = 1
		stack = append(stack, id)
		dependencies := append([]string(nil), tasks[id].DependsOn...)
		sort.Strings(dependencies)
		for _, dependency := range dependencies {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		marks[id] = 2
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

// Render creates one complete managed comment with a machine payload and a
// human-readable projection. Parsing rejects edits to either region.
func Render(payload Payload) (string, error) {
	if err := Validate(payload); err != nil {
		return "", err
	}
	var encoded []byte
	var err error
	if payload.SchemaVersion < compactFormatVersion {
		encoded, err = json.MarshalIndent(payload, "", "  ")
	} else {
		encoded, err = json.Marshal(payload)
	}
	if err != nil {
		return "", fmt.Errorf("encode plan payload: %w", err)
	}
	fence := jsonPayloadFence
	if payload.SchemaVersion >= compressedFormatVersion {
		fence = compressedPayloadFence
		encoded, err = compressPlanJSON(encoded)
		if err != nil {
			return "", err
		}
	}
	body := renderEnvelope(payload, fence, encoded)
	if len(body) > MaxCommentBytes {
		return "", fmt.Errorf("managed plan comment is %d bytes; maximum is %d", len(body), MaxCommentBytes)
	}
	return body, nil
}

func renderEnvelope(payload Payload, fence string, encoded []byte) string {
	var body bytes.Buffer
	body.WriteString(MarkerBegin + "\n")
	body.WriteString(PayloadBegin + "\n" + fence)
	body.Write(encoded)
	body.WriteString("\n```\n" + PayloadEnd + "\n")
	body.WriteString(ProjectionBegin + "\n")
	body.WriteString(renderProjection(payload))
	body.WriteString(ProjectionEnd + "\n" + MarkerEnd + "\n")
	return body.String()
}

func ParseComment(body string) (Payload, error) {
	for _, marker := range []string{MarkerBegin, MarkerEnd, PayloadBegin, PayloadEnd, ProjectionBegin, ProjectionEnd} {
		if strings.Count(body, marker) != 1 {
			return Payload{}, fmt.Errorf("managed comment has duplicate or missing marker %s", marker)
		}
	}
	if len(body) > MaxCommentBytes {
		return Payload{}, errors.New("managed plan comment exceeds the supported size limit")
	}
	if !strings.HasPrefix(body, MarkerBegin+"\n") || !strings.HasSuffix(body, MarkerEnd+"\n") {
		return Payload{}, errors.New("managed plan comment contains text outside its marker")
	}
	_, afterStart, found := strings.Cut(body, PayloadBegin+"\n")
	wire, _, ended := strings.Cut(afterStart, "\n```\n"+PayloadEnd)
	if !found || !ended {
		return Payload{}, errors.New("managed plan payload is malformed")
	}
	fence := jsonPayloadFence
	value, jsonFormat := strings.CutPrefix(wire, fence)
	if !jsonFormat {
		fence = compressedPayloadFence
		value, found = strings.CutPrefix(wire, fence)
		if !found {
			return Payload{}, errors.New("managed plan payload format is unsupported")
		}
	}
	data := []byte(value)
	if !jsonFormat {
		var err error
		data, err = decompressPlanJSON(value)
		if err != nil {
			return Payload{}, err
		}
	}
	var payload Payload
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return Payload{}, fmt.Errorf("decode managed plan payload: %w", err)
	}
	if err := Validate(payload); err != nil {
		return Payload{}, fmt.Errorf("invalid managed plan payload: %w", err)
	}
	if (payload.SchemaVersion >= compressedFormatVersion) == jsonFormat {
		return Payload{}, errors.New("managed plan payload format does not match its schema")
	}
	expected, err := canonicalCommentForComparison(payload, jsonFormat, value, data)
	if err != nil {
		return Payload{}, err
	}
	if expected != body {
		return Payload{}, errors.New("managed projection was edited or is inconsistent with its payload")
	}
	return payload, nil
}

func canonicalCommentForComparison(payload Payload, jsonFormat bool, value string, data []byte) (string, error) {
	if jsonFormat {
		return Render(payload)
	}
	canonical, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode canonical plan JSON: %w", err)
	}
	if !bytes.Equal(canonical, data) {
		return "", errors.New("compressed plan payload is not canonical JSON")
	}
	// Verify the envelope and checklist without depending on the exact gzip
	// output produced by the Go release that wrote the comment.
	return renderEnvelope(payload, compressedPayloadFence, []byte(value)), nil
}

func renderProjection(payload Payload) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# Implementation plan for %s#%d\n\n", payload.Repository, payload.IssueNumber)
	fmt.Fprintf(&out, "**Plan revision:** %d  \n**Issue body digest:** `%s`\n\n", payload.Revision, payload.IssueDigest)
	out.WriteString("## Objective\n\n")
	out.WriteString(markdownText(payload.Objective) + "\n\n")
	if len(payload.Scope) > 0 {
		out.WriteString("## Scope\n\n")
		writeList(&out, payload.Scope)
	}
	if len(payload.NonGoals) > 0 {
		out.WriteString("## Non-goals\n\n")
		writeList(&out, payload.NonGoals)
	}
	out.WriteString("## Acceptance criteria\n\n")
	for _, criterion := range payload.Acceptance {
		fmt.Fprintf(&out, "- [%s] **%s** — %s\n", stateCheckbox(criterion.State), criterion.ID, markdownText(criterion.Text))
	}
	out.WriteString("\n## Tasks\n\n")
	for _, task := range payload.Tasks {
		fmt.Fprintf(&out, "- [%s] **%s** — %s", stateCheckbox(task.State), task.ID, markdownText(task.Title))
		if len(task.DependsOn) > 0 {
			fmt.Fprintf(&out, " (depends on %s)", strings.Join(task.DependsOn, ", "))
		}
		if len(task.AcceptanceIDs) > 0 {
			fmt.Fprintf(&out, "; AC: %s", strings.Join(task.AcceptanceIDs, ", "))
		}
		out.WriteByte('\n')
		writeDescription(&out, task.Description)
		for _, blocker := range task.Blockers {
			fmt.Fprintf(&out, "  - Blocked: %s\n", markdownText(blocker))
		}
		for _, evidence := range task.EvidenceIDs {
			fmt.Fprintf(&out, "  - Evidence: `%s`\n", markdownText(evidence))
		}
	}
	if len(payload.Evidence) > 0 {
		out.WriteString("\n## Evidence\n\n")
		for _, evidence := range payload.Evidence {
			fmt.Fprintf(&out, "- **%s** (%s, %s): `%s`", evidence.ID, markdownText(evidence.Kind), markdownText(evidence.Result), markdownText(evidence.Reference))
			if evidence.CodeRevision != "" {
				fmt.Fprintf(&out, " at `%s`", markdownText(evidence.CodeRevision))
			}
			out.WriteByte('\n')
		}
	}
	if len(payload.Blockers) > 0 {
		out.WriteString("\n## Blockers\n\n")
		writeList(&out, payload.Blockers)
	}
	if len(payload.OpenDecisions) > 0 {
		out.WriteString("\n## Open decisions\n\n")
		for _, decision := range payload.OpenDecisions {
			fmt.Fprintf(&out, "- **%s (%s):** %s\n", markdownText(decision.ID), markdownText(decision.State), markdownText(decision.Text))
		}
	}
	if payload.Checkpoint.Commit != "" || payload.Checkpoint.Branch != "" || payload.Checkpoint.PullRequest != "" {
		out.WriteString("\n## Code checkpoint\n\n")
		if payload.Checkpoint.Branch != "" {
			fmt.Fprintf(&out, "- Branch: `%s`\n", markdownText(payload.Checkpoint.Branch))
		}
		if payload.Checkpoint.Commit != "" {
			access := "not verified remotely"
			if payload.Checkpoint.CommitRemotelyAccessible {
				access = "remotely accessible"
			}
			fmt.Fprintf(&out, "- Commit: `%s` (%s)\n", markdownText(payload.Checkpoint.Commit), access)
		}
		if payload.Checkpoint.PullRequest != "" {
			fmt.Fprintf(&out, "- PR: %s\n", markdownText(payload.Checkpoint.PullRequest))
		}
	}
	return out.String()
}

func writeList(out *strings.Builder, values []string) {
	for _, value := range values {
		fmt.Fprintf(out, "- %s\n", markdownText(value))
	}
	out.WriteByte('\n')
}

func markdownText(value string) string {
	// Project values into a single inline text node. Newlines in payload text
	// must not inject checklist items or headings into the rendered projection.
	value = strings.Join(strings.Fields(value), " ")
	return strings.NewReplacer("\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "(", "\\(", ")", "\\)", "|", "\\|", "<", "&lt;", ">", "&gt;").Replace(value)
}

func stateCheckbox(state string) string {
	if state == TaskDone || state == CriterionPassed {
		return "x"
	}
	return " "
}
