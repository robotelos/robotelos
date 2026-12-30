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
	"strconv"
	"strings"
	"time"
)

// ErrNoPlan reports an issue without a managed plan comment and names the first step.
var ErrNoPlan = errors.New("no canonical managed plan comment found: this issue has no plan yet; preview one with `robotelos-arc plan init --repo <owner/name> --issue <number> --input draft.json --dry-run` (`plan init --help` shows the draft format)")

// Draft contains the reviewed plan mapping before it becomes persistent state.
// IssueText must be an exact, unique fragment of the current issue body.
type Draft struct {
	Objective     string      `json:"objective"`
	Scope         []string    `json:"scope,omitempty"`
	NonGoals      []string    `json:"nonGoals,omitempty"`
	References    []string    `json:"references,omitempty"`
	Blockers      []string    `json:"blockers,omitempty"`
	OpenDecisions []Decision  `json:"openDecisions,omitempty"`
	Acceptance    []Criterion `json:"acceptanceCriteria"`
	Tasks         []Task      `json:"tasks"`
	Evidence      []Evidence  `json:"evidence,omitempty"`
	Checkpoint    Checkpoint  `json:"checkpoint"`
}

// Initialization is the canonical issue comment and whether a write occurred.
type Initialization struct {
	Payload Payload
	Comment GitHubComment
	Created bool
	Preview string
	issue   GitHubIssue
	user    string
}

type PendingInitialization struct {
	Repository  string `json:"repository"`
	IssueNumber int    `json:"issueNumber"`
	PlanID      string `json:"planId"`
	DraftDigest string `json:"draftDigest"`
	IssueDigest string `json:"issueDigest"`
}

// InitializationJournal durably records an uncertain comment-create request.
// Lock must serialize init attempts for the selected issue across processes.
type InitializationJournal interface {
	Lock(context.Context, string, int) (func(), error)
	Load(context.Context, string, int) (PendingInitialization, bool, error)
	Save(context.Context, PendingInitialization) error
	Delete(context.Context, string, int) error
}

// BuildPayload binds a draft to the exact issue body and derives a stable
// identifier so an uncertain create can be reconciled without a duplicate.
func BuildPayload(issue GitHubIssue, draft Draft, now time.Time) (Payload, error) {
	if err := validateRepository(issue.Repository); err != nil {
		return Payload{}, err
	}
	if issue.Number < 1 || strings.TrimSpace(issue.Body) == "" {
		return Payload{}, errors.New("issue identity and body are required")
	}
	draftData, err := json.Marshal(draft)
	if err != nil {
		return Payload{}, fmt.Errorf("encode plan draft: %w", err)
	}
	if err := refuseCredentials(string(draftData)); err != nil {
		return Payload{}, err
	}
	for _, criterion := range draft.Acceptance {
		if criterion.State != CriterionNotVerified && criterion.State != CriterionNotApplicable {
			return Payload{}, fmt.Errorf("initialization cannot import acceptance state %q for %s; verify it after plan creation", criterion.State, criterion.ID)
		}
		if strings.TrimSpace(criterion.IssueText) == "" || !strings.Contains(issue.Body, criterion.IssueText) || strings.Count(issue.Body, criterion.IssueText) != 1 {
			return Payload{}, fmt.Errorf("acceptance criterion %s must map to one exact, unique fragment of the current issue body", criterion.ID)
		}
	}
	draftSum := sha256.Sum256(draftData)
	issueDigest := IssueBodyDigest(issue.Body)
	draftDigest := hex.EncodeToString(draftSum[:])
	planID := initializationPlanID(issue.Repository, issue.Number, issueDigest, draftDigest)
	stamp := now.UTC().Format(time.RFC3339)
	payload := Payload{
		Marker: Marker, SchemaVersion: SchemaVersion, PlanID: planID, DraftDigest: draftDigest, Revision: 1,
		Repository: issue.Repository, IssueNumber: issue.Number, IssueDigest: issueDigest, IssueUpdatedAt: issue.UpdatedAt,
		CreatedAt: stamp, UpdatedAt: stamp, Objective: draft.Objective, Scope: draft.Scope, NonGoals: draft.NonGoals,
		References: draft.References, Acceptance: draft.Acceptance, Tasks: draft.Tasks,
		Evidence: draft.Evidence, Blockers: draft.Blockers, OpenDecisions: draft.OpenDecisions, Checkpoint: draft.Checkpoint,
	}
	if err := ValidateCoverage(payload); err != nil {
		return Payload{}, err
	}
	return payload, nil
}

func initializationPlanID(repository string, issueNumber int, issueDigest, draftDigest string) string {
	identity := repository + "#" + strconv.Itoa(issueNumber) + "\x00" + issueDigest + "\x00" + draftDigest
	sum := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(sum[:])
}

// PreviewInitialization builds the exact comment body without writing it.
func PreviewInitialization(issue GitHubIssue, draft Draft, now time.Time) (Payload, string, error) {
	payload, err := BuildPayload(issue, draft, now)
	if err != nil {
		return Payload{}, "", err
	}
	body, err := Render(payload)
	if err != nil {
		return Payload{}, "", err
	}
	return payload, body, nil
}

// Initialize creates one managed comment, safely reconciles ambiguous writes,
// and verifies the canonical comment with a read-after-write.
func Initialize(ctx context.Context, store Store, journal InitializationJournal, repository string, number int, draft Draft, confirmNoComment bool, now time.Time) (Initialization, error) {
	if journal == nil {
		return Initialization{}, errors.New("plan initialization requires a durable pending-intent journal")
	}
	if err := validateRepository(repository); err != nil {
		return Initialization{}, err
	}
	repository = strings.ToLower(strings.TrimSpace(repository))
	release, err := journal.Lock(ctx, repository, number)
	if err != nil {
		return Initialization{}, err
	}
	defer release()
	prepared, err := PrepareInitialization(ctx, store, repository, number, draft, now)
	if err != nil {
		return Initialization{}, err
	}
	if prepared.Comment.ID != 0 {
		if err := journal.Delete(ctx, repository, number); err != nil {
			return Initialization{}, fmt.Errorf("clear resolved plan initialization intent: %w", err)
		}
		return prepared, nil
	}
	_, exists, err := journal.Load(ctx, repository, number)
	if err != nil {
		return Initialization{}, fmt.Errorf("read pending plan initialization intent: %w", err)
	}
	if exists && !confirmNoComment {
		return Initialization{}, errors.New("a previous plan comment create is unresolved; verify GitHub comments and rerun with --confirm-no-comment only after confirming no comment exists")
	}
	if exists {
		if err := journal.Delete(ctx, repository, number); err != nil {
			return Initialization{}, fmt.Errorf("resolve pending plan initialization intent: %w", err)
		}
	}
	intent := PendingInitialization{Repository: repository, IssueNumber: number, PlanID: prepared.Payload.PlanID, DraftDigest: prepared.Payload.DraftDigest, IssueDigest: prepared.Payload.IssueDigest}
	if err := journal.Save(ctx, intent); err != nil {
		return Initialization{}, fmt.Errorf("persist pending plan initialization intent before comment create: %w", err)
	}
	created, createErr := store.CreateIssueComment(ctx, repository, number, prepared.Preview)
	// An error from POST is ambiguous: GitHub may have committed the comment
	// before the connection failed. Re-read before returning or retrying.
	comments, readErr := store.ListIssueComments(ctx, repository, number)
	if readErr != nil {
		if createErr != nil {
			return Initialization{}, fmt.Errorf("create outcome is unknown and comment reconciliation failed: %w", readErr)
		}
		return Initialization{}, fmt.Errorf("comment may have been created but read-after-write failed: %w", readErr)
	}
	existing, findErr := findCanonicalComment(comments)
	if findErr != nil {
		return Initialization{}, findErr
	}
	if existing == nil {
		if createErr != nil {
			return Initialization{}, fmt.Errorf("create managed plan comment; no matching comment found after reconciliation: %w", createErr)
		}
		return Initialization{}, errors.New("GitHub created no canonical plan comment")
	}
	if existing.Body != prepared.Preview {
		return Initialization{}, errors.New("created plan comment does not match the reviewed preview")
	}
	result, err := verifyExisting(prepared.issue, *existing, prepared.user, prepared.Payload)
	if err != nil {
		return Initialization{}, err
	}
	currentIssue, err := store.GetIssue(ctx, repository, number)
	if err != nil {
		return Initialization{}, fmt.Errorf("comment may exist but issue-body recheck failed: %w", err)
	}
	if IssueBodyDigest(currentIssue.Body) != prepared.Payload.IssueDigest {
		return Initialization{}, errors.New("issue body changed during plan initialization; the created plan comment is stale and must be reconciled")
	}
	if createErr != nil && result.Comment.Author == prepared.user {
		result.Created = true
	} else if created.ID == result.Comment.ID {
		result.Created = true
	}
	if err := journal.Delete(ctx, repository, number); err != nil {
		return Initialization{}, fmt.Errorf("plan comment was verified but pending intent could not be cleared: %w", err)
	}
	return result, nil
}

// PrepareInitialization performs all reads and validation for init, returning
// an exact preview while guaranteeing that it makes no remote writes.
func PrepareInitialization(ctx context.Context, store Store, repository string, number int, draft Draft, now time.Time) (Initialization, error) {
	if err := validateRepository(repository); err != nil {
		return Initialization{}, err
	}
	repository = strings.ToLower(strings.TrimSpace(repository))
	issue, err := store.GetIssue(ctx, repository, number)
	if err != nil {
		return Initialization{}, err
	}
	user, err := store.AuthenticatedUser(ctx)
	if err != nil {
		return Initialization{}, err
	}
	payload, body, err := PreviewInitialization(issue, draft, now)
	if err != nil {
		return Initialization{}, err
	}
	comments, err := store.ListIssueComments(ctx, repository, number)
	if err != nil {
		return Initialization{}, err
	}
	existing, err := findCanonicalComment(comments)
	if err != nil {
		return Initialization{}, err
	}
	latestIssue, err := store.GetIssue(ctx, repository, number)
	if err != nil {
		return Initialization{}, fmt.Errorf("read issue again to validate plan preview: %w", err)
	}
	if IssueBodyDigest(latestIssue.Body) != payload.IssueDigest {
		return Initialization{}, errors.New("issue body changed while reading canonical plan; preview is stale")
	}
	issue = latestIssue
	if existing != nil {
		result, err := verifyExisting(issue, *existing, user, payload)
		if err != nil {
			return Initialization{}, err
		}
		result.issue, result.user = latestIssue, user
		return result, nil
	}
	return Initialization{Payload: payload, Preview: body, issue: issue, user: user}, nil
}

func verifyExisting(issue GitHubIssue, comment GitHubComment, user string, desired Payload) (Initialization, error) {
	actual, err := ParseComment(comment.Body)
	if err != nil {
		return Initialization{}, fmt.Errorf("managed plan comment is malformed: %w", err)
	}
	if comment.Author != user {
		return Initialization{}, fmt.Errorf("managed plan comment is owned by %q, authenticated user is %q", comment.Author, user)
	}
	if !strings.EqualFold(actual.Repository, issue.Repository) || actual.IssueNumber != issue.Number {
		return Initialization{}, errors.New("managed plan comment is bound to a different issue")
	}
	if actual.IssueDigest != IssueBodyDigest(issue.Body) {
		return Initialization{}, errors.New("managed plan is stale because the issue body changed")
	}
	legacyPlanID := initializationPlanID(actual.Repository, actual.IssueNumber, actual.IssueDigest, actual.DraftDigest)
	if actual.PlanID != desired.PlanID && actual.PlanID != legacyPlanID || actual.DraftDigest != desired.DraftDigest {
		return Initialization{}, errors.New("a managed plan already exists with different content; explicit plan update is required")
	}
	return Initialization{Payload: actual, Comment: comment, Preview: comment.Body}, nil
}

func findCanonicalComment(comments []GitHubComment) (*GitHubComment, error) {
	var result *GitHubComment
	for index := range comments {
		body := comments[index].Body
		if !strings.Contains(body, MarkerBegin) && !strings.Contains(body, MarkerEnd) && !strings.Contains(body, "<!-- robotelos-plan:payload:") {
			continue
		}
		if result != nil {
			return nil, errors.New("multiple managed plan comments found; refusing to choose a canonical revision")
		}
		result = &comments[index]
	}
	return result, nil
}

// FindCanonical returns the unique managed comment, rejecting malformed or
// duplicate managed markers. Human comments are ignored.
func FindCanonical(comments []GitHubComment) (*GitHubComment, error) {
	return findCanonicalComment(comments)
}
