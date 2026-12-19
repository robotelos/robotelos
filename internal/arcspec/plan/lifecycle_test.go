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

type fakeStore struct {
	user                string
	issue               GitHubIssue
	comments            []GitHubComment
	createErr           error
	listErr             error
	createCount         int
	commentSequence     int64
	changeIssueOnCreate bool
	changeIssueOnList   bool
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
	if store.changeIssueOnList {
		store.issue.Body += "updated during comment listing"
		store.changeIssueOnList = false
	}
	return comments, nil
}

func (store *fakeStore) CreateIssueComment(_ context.Context, _ string, _ int, body string) (GitHubComment, error) {
	store.createCount++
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
	ctx := context.Background()
	first, err := Initialize(ctx, store, "robotelos/robotelos", 794, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || !first.Created || first.Comment.ID == 0 {
		t.Fatalf("first initialization = %+v, %v", first, err)
	}
	second, err := Initialize(ctx, store, "robotelos/robotelos", 794, draftFixture(), time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC))
	if err != nil || second.Created || second.Comment.ID != first.Comment.ID || store.createCount != 1 {
		t.Fatalf("second initialization = %+v, %v; creates=%d", second, err, store.createCount)
	}
}

func TestInitializeRecoversAmbiguousCreateWithoutDuplicate(t *testing.T) {
	store := storeFixture()
	store.createErr = errors.New("connection dropped after request")
	result, err := Initialize(context.Background(), store, "robotelos/robotelos", 794, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || !result.Created || store.createCount != 1 || len(store.comments) != 1 {
		t.Fatalf("ambiguous create recovery = %+v, %v; creates=%d comments=%d", result, err, store.createCount, len(store.comments))
	}
}

func TestInitializeDetectsIssueBodyChangeDuringCreate(t *testing.T) {
	store := storeFixture()
	store.changeIssueOnCreate = true
	_, err := Initialize(context.Background(), store, "robotelos/robotelos", 794, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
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

func TestInitializeRejectsDuplicateMalformedStaleOrForeignCanonicalComment(t *testing.T) {
	t.Run("duplicate", func(t *testing.T) {
		store := storeFixture()
		_, body, err := PreviewInitialization(GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: store.issue.Body, UpdatedAt: store.issue.UpdatedAt}, draftFixture(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		store.comments = []GitHubComment{{ID: 1, Body: body, Author: store.user}, {ID: 2, Body: body, Author: store.user}}
		if _, err := Initialize(context.Background(), store, "robotelos/robotelos", 794, draftFixture(), time.Now()); err == nil || !strings.Contains(err.Error(), "multiple managed plan comments") {
			t.Fatalf("duplicate comment error = %v", err)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		store := storeFixture()
		store.comments = []GitHubComment{{ID: 1, Body: MarkerBegin, Author: store.user}}
		if _, err := Initialize(context.Background(), store, "robotelos/robotelos", 794, draftFixture(), time.Now()); err == nil || !strings.Contains(err.Error(), "malformed") {
			t.Fatalf("malformed comment error = %v", err)
		}
	})
	t.Run("stale", func(t *testing.T) {
		store := storeFixture()
		_, body, err := PreviewInitialization(GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: store.issue.Body, UpdatedAt: store.issue.UpdatedAt}, draftFixture(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		store.comments = []GitHubComment{{ID: 1, Body: body, Author: store.user}}
		store.issue.Body += "scope changed"
		if _, err := Initialize(context.Background(), store, "robotelos/robotelos", 794, draftFixture(), time.Now()); err == nil || !strings.Contains(err.Error(), "issue body changed") {
			t.Fatalf("stale plan error = %v", err)
		}
	})
	t.Run("foreign", func(t *testing.T) {
		store := storeFixture()
		_, body, err := PreviewInitialization(GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: store.issue.Body, UpdatedAt: store.issue.UpdatedAt}, draftFixture(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		store.comments = []GitHubComment{{ID: 1, Body: body, Author: "someone-else"}}
		if _, err := Initialize(context.Background(), store, "robotelos/robotelos", 794, draftFixture(), time.Now()); err == nil || !strings.Contains(err.Error(), "owned by") {
			t.Fatalf("foreign owner error = %v", err)
		}
	})
}

func TestInitializeRejectsDifferentDraftAndPreviewDoesNotMutate(t *testing.T) {
	store := storeFixture()
	issue := GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: store.issue.Body, UpdatedAt: store.issue.UpdatedAt}
	_, preview, err := PreviewInitialization(issue, draftFixture(), time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil || !strings.Contains(preview, "## Acceptance criteria") || store.createCount != 0 {
		t.Fatalf("preview = %q, err=%v", preview, err)
	}
	store.comments = []GitHubComment{{ID: 1, Body: preview, Author: store.user}}
	different := draftFixture()
	different.Objective = "Different plan"
	if _, err := Initialize(context.Background(), store, "robotelos/robotelos", 794, different, time.Now()); err == nil || !strings.Contains(err.Error(), "different content") {
		t.Fatalf("different draft error = %v", err)
	}
	if store.createCount != 0 {
		t.Fatalf("conflict performed %d writes", store.createCount)
	}
}
