// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	user                   string
	issue                  GitHubIssue
	comments               []GitHubComment
	createErr              error
	listErr                error
	createCount            int
	commentSequence        int64
	changeIssueOnCreate    bool
	changeIssueOnList      bool
	hiddenReadsAfterCreate int
	dropCreate             bool
}

type memoryInitializationJournal struct {
	intents map[string]PendingInitialization
}

func (journal *memoryInitializationJournal) Lock(context.Context, string, int) (func(), error) {
	return func() {}, nil
}

func (journal *memoryInitializationJournal) Load(_ context.Context, repository string, issueNumber int) (PendingInitialization, bool, error) {
	if journal.intents == nil {
		return PendingInitialization{}, false, nil
	}
	intent, exists := journal.intents[repository+"#"+strconv.Itoa(issueNumber)]
	return intent, exists, nil
}

func (journal *memoryInitializationJournal) Save(_ context.Context, intent PendingInitialization) error {
	if journal.intents == nil {
		journal.intents = make(map[string]PendingInitialization)
	}
	journal.intents[intent.Repository+"#"+strconv.Itoa(intent.IssueNumber)] = intent
	return nil
}

func (journal *memoryInitializationJournal) Delete(_ context.Context, repository string, issueNumber int) error {
	delete(journal.intents, repository+"#"+strconv.Itoa(issueNumber))
	return nil
}

func (store *fakeStore) AuthenticatedUser(context.Context) (string, error) {
	return store.user, nil
}

func (store *fakeStore) GetIssue(_ context.Context, repository string, number int) (GitHubIssue, error) {
	issue := store.issue
	issue.Repository, issue.Number = repository, number
	return issue, nil
}

func (store *fakeStore) ListIssueComments(context.Context, string, int) ([]GitHubComment, error) {
	if store.listErr != nil {
		return nil, store.listErr
	}
	comments := append([]GitHubComment(nil), store.comments...)
	if store.createCount > 0 && store.hiddenReadsAfterCreate > 0 {
		store.hiddenReadsAfterCreate--
		return nil, nil
	}
	if store.changeIssueOnList {
		store.issue.Body += "updated during comment listing"
		store.changeIssueOnList = false
	}
	return comments, nil
}

func (store *fakeStore) CreateIssueComment(_ context.Context, _ string, _ int, body string) (GitHubComment, error) {
	store.createCount++
	if store.dropCreate {
		return GitHubComment{}, errors.New("connection failed before comment was created")
	}
	store.commentSequence++
	comment := GitHubComment{ID: store.commentSequence, Body: body, Author: store.user, URL: "https://github.com/robotelos/robotelos/issues/794#issuecomment-1"}
	store.comments = append(store.comments, comment)
	if store.changeIssueOnCreate {
		store.issue.Body += "updated while posting"
	}
	return comment, store.createErr
}

func (*fakeStore) EditIssueComment(context.Context, string, int64, string) (GitHubComment, error) {
	return GitHubComment{}, errors.New("not implemented")
}

func draftFixture() Draft {
	return Draft{
		Objective:  "Consolidate the architecture repository.",
		Acceptance: []Criterion{{ID: "AC-01", Text: "Preserve the complete source.", IssueText: "Preserve every source ID and relationship.", State: CriterionNotVerified, TaskIDs: []string{"T-001"}}},
		Tasks:      []Task{{ID: "T-001", Title: "Import the source", State: TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
}

func storeFixture() *fakeStore {
	return &fakeStore{user: "RobWin", issue: GitHubIssue{Title: "Consolidate the architecture", Body: "Acceptance:\n- Preserve every source ID and relationship.\n", UpdatedAt: "2026-12-19T12:00:00Z"}}
}

func TestBuildPayloadRequiresUniqueIssueBoundAcceptanceText(t *testing.T) {
	issue := storeFixture().issue
	issue.Repository, issue.Number = "robotelos/robotelos", 794
	issue.Body += "- Preserve every source ID and relationship.\n"
	if _, err := BuildPayload(issue, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)); err == nil || !strings.Contains(err.Error(), "exact, unique fragment") {
		t.Fatalf("duplicate acceptance text error = %v", err)
	}
}

func TestBuildPayloadDoesNotTrustImportedPassedAcceptanceState(t *testing.T) {
	issue := storeFixture().issue
	issue.Repository, issue.Number = "robotelos/robotelos", 794
	draft := draftFixture()
	draft.Acceptance[0].State = CriterionPassed
	if _, err := BuildPayload(issue, draft, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)); err == nil || !strings.Contains(err.Error(), "cannot import acceptance state") {
		t.Fatalf("imported passed state error = %v", err)
	}
}

func TestInitializeCreatesThenReturnsSameCanonicalCommentIdempotently(t *testing.T) {
	store := storeFixture()
	journal := &memoryInitializationJournal{}
	ctx := context.Background()
	first, err := Initialize(ctx, store, journal, "robotelos/robotelos", 794, draftFixture(), false, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || !first.Created || first.Comment.ID == 0 {
		t.Fatalf("first initialization = %+v, %v", first, err)
	}
	second, err := Initialize(ctx, store, journal, "robotelos/robotelos", 794, draftFixture(), false, time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC))
	if err != nil || second.Created || second.Comment.ID != first.Comment.ID || store.createCount != 1 {
		t.Fatalf("second initialization = %+v, %v; creates=%d", second, err, store.createCount)
	}
}

func TestInitializeRecoversAmbiguousCreateWithoutDuplicate(t *testing.T) {
	store := storeFixture()
	journal := &memoryInitializationJournal{}
	store.createErr = errors.New("connection dropped after request")
	result, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), false, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || !result.Created || store.createCount != 1 || len(store.comments) != 1 {
		t.Fatalf("ambiguous create recovery = %+v, %v; creates=%d comments=%d", result, err, store.createCount, len(store.comments))
	}
}

func TestInitializeBlocksDuplicateAfterDelayedCommentVisibilityAndRecoversLater(t *testing.T) {
	store := storeFixture()
	journal := &memoryInitializationJournal{}
	store.hiddenReadsAfterCreate = 2
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if _, err := Initialize(ctx, store, journal, "robotelos/robotelos", 794, draftFixture(), false, now); err == nil || !strings.Contains(err.Error(), "no canonical plan comment") {
		t.Fatalf("first delayed read should expose an ambiguous create: %v", err)
	}
	if _, err := Initialize(ctx, store, journal, "Robotelos/Robotelos", 794, draftFixture(), false, now.Add(time.Minute)); err == nil || !strings.Contains(err.Error(), "create is unresolved") {
		t.Fatalf("retry should require resolving the durable pending intent: %v", err)
	}
	if store.createCount != 1 || len(store.comments) != 1 {
		t.Fatalf("delayed visibility created a duplicate comment: creates=%d comments=%d", store.createCount, len(store.comments))
	}
	result, err := Initialize(ctx, store, journal, "robotelos/robotelos", 794, draftFixture(), false, now.Add(2*time.Minute))
	if err != nil || result.Created || result.Comment.ID != store.comments[0].ID || store.createCount != 1 {
		t.Fatalf("later visible comment was not recovered idempotently: result=%+v err=%v creates=%d", result, err, store.createCount)
	}
	if _, exists, err := journal.Load(ctx, "robotelos/robotelos", 794); err != nil || exists {
		t.Fatalf("resolved pending intent was not cleared: exists=%t err=%v", exists, err)
	}
}

func TestInitializeRequiresExplicitConfirmationToRetryAnAbsentPendingCreate(t *testing.T) {
	store := storeFixture()
	journal := &memoryInitializationJournal{}
	store.dropCreate = true
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if _, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), false, now); err == nil || !strings.Contains(err.Error(), "no matching comment") {
		t.Fatalf("failed first create did not preserve an unresolved intent: %v", err)
	}
	store.dropCreate = false
	if _, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), false, now.Add(time.Minute)); err == nil || !strings.Contains(err.Error(), "create is unresolved") {
		t.Fatalf("retry without explicit absence confirmation was accepted: %v", err)
	}
	result, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), true, now.Add(2*time.Minute))
	if err != nil || !result.Created || store.createCount != 2 || len(store.comments) != 1 {
		t.Fatalf("explicit retry after confirming absence failed: result=%+v err=%v creates=%d comments=%d", result, err, store.createCount, len(store.comments))
	}
}

func TestInitializeDetectsIssueBodyChangeDuringCreate(t *testing.T) {
	store := storeFixture()
	journal := &memoryInitializationJournal{}
	store.changeIssueOnCreate = true
	_, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), false, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "issue body changed during plan initialization") {
		t.Fatalf("mid-create issue change error = %v", err)
	}
	if store.createCount != 1 || len(store.comments) != 1 {
		t.Fatalf("issue change created duplicate or retried: creates=%d comments=%d", store.createCount, len(store.comments))
	}
}

func TestPrepareInitializationDetectsIssueBodyChangeWhileListingExistingPlan(t *testing.T) {
	store := storeFixture()
	issue := store.issue
	issue.Repository, issue.Number = "robotelos/robotelos", 794
	_, body, err := PreviewInitialization(issue, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	store.comments = []GitHubComment{{ID: 11, Body: body, Author: store.user}}
	store.changeIssueOnList = true
	if _, err := PrepareInitialization(context.Background(), store, "robotelos/robotelos", 794, draftFixture(), time.Now()); err == nil || !strings.Contains(err.Error(), "preview is stale") {
		t.Fatalf("existing-comment body race error = %v", err)
	}
}

func TestPrepareInitializationNormalizesRepoAndAcceptsLegacyMixedCasePlanID(t *testing.T) {
	store := storeFixture()
	issue := store.issue
	issue.Repository, issue.Number = "ROBOTelos/Robotelos", 794
	legacy, err := BuildPayload(issue, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	legacyBody, err := Render(legacy)
	if err != nil {
		t.Fatal(err)
	}
	store.comments = []GitHubComment{{ID: 11, Body: legacyBody, Author: store.user}}
	first, err := PrepareInitialization(context.Background(), store, "ROBOTelos/Robotelos", 794, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || first.Payload.PlanID != legacy.PlanID || first.Comment.ID != 11 {
		t.Fatalf("mixed-case legacy plan was not recognized: result=%+v err=%v", first, err)
	}
	lower, err := PrepareInitialization(context.Background(), store, "robotelos/robotelos", 794, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || lower.Payload.PlanID != legacy.PlanID {
		t.Fatalf("lower-case init did not resolve the same legacy plan: result=%+v err=%v", lower, err)
	}
	canonicalPreview, err := BuildPayload(GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: issue.Body}, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || canonicalPreview.PlanID == legacy.PlanID {
		t.Fatalf("test expected a distinct normalized plan ID for legacy comparison: payload=%+v err=%v", canonicalPreview, err)
	}
}

func TestInitializeRejectsDuplicateMalformedStaleOrForeignCanonicalComment(t *testing.T) {
	t.Run("duplicate", func(t *testing.T) {
		store := storeFixture()
		journal := &memoryInitializationJournal{}
		_, body, err := PreviewInitialization(GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: store.issue.Body, UpdatedAt: store.issue.UpdatedAt}, draftFixture(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		store.comments = []GitHubComment{{ID: 1, Body: body, Author: store.user}, {ID: 2, Body: body, Author: store.user}}
		if _, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), false, time.Now()); err == nil || !strings.Contains(err.Error(), "multiple managed plan comments") {
			t.Fatalf("duplicate comment error = %v", err)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		store := storeFixture()
		journal := &memoryInitializationJournal{}
		store.comments = []GitHubComment{{ID: 1, Body: MarkerBegin, Author: store.user}}
		if _, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), false, time.Now()); err == nil || !strings.Contains(err.Error(), "malformed") {
			t.Fatalf("malformed comment error = %v", err)
		}
	})
	t.Run("stale", func(t *testing.T) {
		store := storeFixture()
		journal := &memoryInitializationJournal{}
		_, body, err := PreviewInitialization(GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: store.issue.Body, UpdatedAt: store.issue.UpdatedAt}, draftFixture(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		store.comments = []GitHubComment{{ID: 1, Body: body, Author: store.user}}
		store.issue.Body += "scope changed"
		if _, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), false, time.Now()); err == nil || !strings.Contains(err.Error(), "issue body changed") {
			t.Fatalf("stale plan error = %v", err)
		}
	})
	t.Run("foreign", func(t *testing.T) {
		store := storeFixture()
		journal := &memoryInitializationJournal{}
		_, body, err := PreviewInitialization(GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: store.issue.Body, UpdatedAt: store.issue.UpdatedAt}, draftFixture(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		store.comments = []GitHubComment{{ID: 1, Body: body, Author: "someone-else"}}
		if _, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, draftFixture(), false, time.Now()); err == nil || !strings.Contains(err.Error(), "owned by") {
			t.Fatalf("foreign owner error = %v", err)
		}
	})
}

func TestInitializeRejectsDifferentDraftAndPreviewDoesNotMutate(t *testing.T) {
	store := storeFixture()
	journal := &memoryInitializationJournal{}
	issue := GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: store.issue.Body, UpdatedAt: store.issue.UpdatedAt}
	_, preview, err := PreviewInitialization(issue, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || !strings.Contains(preview, "## Acceptance criteria") || store.createCount != 0 {
		t.Fatalf("preview = %q, err=%v", preview, err)
	}
	store.comments = []GitHubComment{{ID: 1, Body: preview, Author: store.user}}
	different := draftFixture()
	different.Objective = "Different plan"
	if _, err := Initialize(context.Background(), store, journal, "robotelos/robotelos", 794, different, false, time.Now()); err == nil || !strings.Contains(err.Error(), "different content") {
		t.Fatalf("different draft error = %v", err)
	}
	if store.createCount != 0 {
		t.Fatalf("conflict performed %d writes", store.createCount)
	}
}

// A cloud session once put a link inside the JSON of a new plan into code
// marks, which broke the plan.
func TestNewPlanKeepsLinksOutOfTheStoredData(t *testing.T) {
	draft := draftFixture()
	draft.References = []string{"https://github.com/acme/repo/pull/7"}
	issue := storeFixture().issue
	issue.Repository, issue.Number = "acme/repo", 42
	_, body, err := PreviewInitialization(issue, draft, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	stored, _, _ := strings.Cut(body, PayloadEnd)
	if strings.Contains(stored, "https://") {
		t.Fatalf("stored plan data holds a plain link: %s", stored)
	}
	parsed, err := ParseComment(body)
	if err != nil || len(parsed.References) != 1 || parsed.References[0] != draft.References[0] {
		t.Fatalf("references = %v, error = %v", parsed.References, err)
	}
}
