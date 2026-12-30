// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

type fakeIssueBodyUpdateStore struct {
	issue       backlogIssue
	managedPlan bool
	changesOn   int
	reads       int
	patches     int
	patchErr    error
	dropPatch   bool
}

func (store *fakeIssueBodyUpdateStore) readIssue(context.Context, string, int) (backlogIssue, error) {
	store.reads++
	if store.reads == store.changesOn {
		store.issue.Body = "concurrent edit"
	}
	return store.issue, nil
}

func (store *fakeIssueBodyUpdateStore) hasManagedPlan(context.Context, string, int, int) (bool, error) {
	return store.managedPlan, nil
}

func (store *fakeIssueBodyUpdateStore) patchIssueBody(_ context.Context, _ string, _ int, body string) error {
	store.patches++
	if !store.dropPatch {
		store.issue.Body = body
	}
	return store.patchErr
}

func TestIssueBodyUpdateIsGuardedAndPreservesRetryIdentity(t *testing.T) {
	marker := issueRequestMarkerPrefix + "epic-17 sha256=" + strings.Repeat("a", 64) + " -->"
	priorBody := "Previous description.\n\n" + marker + "\n"
	expected := "Proposed description.\n\n" + marker
	for _, test := range []struct {
		name      string
		dryRun    bool
		managed   bool
		changeOn  int
		patchErr  error
		drop      bool
		wantError string
		status    string
		patches   int
	}{
		{name: "preview", dryRun: true, managed: true, status: "preview"},
		{name: "bound plan", managed: true, wantError: "managed plan"},
		{name: "concurrent edit", changeOn: 2, wantError: "changed before update"},
		{name: "lost response", patchErr: errors.New("connection closed"), status: "recovered", patches: 1},
		{name: "not verified", drop: true, wantError: "not verified", patches: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeIssueBodyUpdateStore{
				issue:       backlogIssue{ID: 194, Number: 7, Title: "Existing title", Body: priorBody, Comments: new(0), URL: "https://github.com/acme/repo/issues/7"},
				managedPlan: test.managed, changesOn: test.changeOn, patchErr: test.patchErr, dropPatch: test.drop,
			}
			preview, err := updateIssueBody(context.Background(), store, bodyUpdateRequest{
				repository: "acme/repo", number: 7, expectedDigest: plan.IssueBodyDigest(priorBody), proposedDigest: plan.IssueBodyDigest(expected), dryRun: test.dryRun,
				checkReceipt: func(backlogIssue, string, string) error { return nil },
			}, func(title string) (string, error) {
				if title != "Existing title" {
					t.Fatalf("unexpected source title %q", title)
				}
				return "Proposed description.\n", nil
			})
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("update error = %v, want %q", err, test.wantError)
				}
			} else if err != nil || preview.Status != test.status || preview.Body != expected || preview.ManagedPlan == nil || *preview.ManagedPlan != test.managed {
				t.Fatalf("unexpected result %+v, %v", preview, err)
			}
			if store.patches != test.patches {
				t.Fatalf("PATCH count = %d, want %d", store.patches, test.patches)
			}
		})
	}
}

func TestIssueUpdateBodyCommandRendersTemplateFromStdinWithoutWrite(t *testing.T) {
	root := writeSpecCommandFixture(t)
	for _, name := range []string{"template-catalog.yaml", "trace-payload.schema.json"} {
		path := filepath.Join("architecture", "backlog", "v1", name)
		data, err := os.ReadFile(filepath.Join("..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		writeCommandFixture(t, root, path, data)
	}
	store := &fakeIssueBodyUpdateStore{issue: backlogIssue{
		ID: 194, Number: 7, Title: "Existing title", Body: "Before.", Comments: new(0), URL: "https://github.com/acme/repo/issues/7",
	}}
	command := newIssueUpdateBodyCommand(&root, func() issueBodyUpdateStore { return store })
	command.SetIn(strings.NewReader(`{
		"kind": "epic",
		"sections": {"outcome": "One authority.", "scope": "Development tooling.", "acceptanceCriteria": "AC-01: no hidden side effects"},
		"trace": {"schemaVersion": 1, "kind": "epic", "trace": {"goals": ["GOAL-001"]}}
	}`))
	command.SetArgs([]string{"--repo", "acme/repo", "--issue", "7", "--draft-file", "-", "--dry-run"})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	var result bodyUpdateResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "preview" || result.PriorDigest != plan.IssueBodyDigest("Before.") ||
		!strings.Contains(result.Body, "One authority.") || !strings.Contains(result.Body, "GOAL-001") || store.patches != 0 {
		t.Fatalf("unexpected preview %+v, PATCH calls %d", result, store.patches)
	}
}

func TestIssueBodyCommentsFailClosedOnMalformedPageAndDetectManagedMarkers(t *testing.T) {
	for _, test := range []struct {
		name      string
		response  string
		protected bool
		wantError bool
	}{
		{name: "invalid json shape", response: "null", wantError: true},
		{name: "invalid comment", response: `[{"id":12}]`, wantError: true},
		{name: "managed marker", response: `[{"id":12,"body":"<!-- robotelos-plan:payload:old -->"}]`, protected: true},
		{name: "ordinary comment", response: `[{"id":12,"body":"regular comment"}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &scriptedGHRunner{outputs: [][]byte{[]byte(test.response)}}
			store := ghBacklogIssueStore{runner: runner}
			protected, err := store.hasManagedPlan(context.Background(), "acme/repo", 7, 1)
			if (err != nil) != test.wantError || protected != test.protected {
				t.Fatalf("protected = %t, err = %v", protected, err)
			}
			if len(runner.args) != 1 || strings.Join(runner.args[0], " ") != "api --hostname github.com repos/acme/repo/issues/7/comments?per_page=100&page=1" {
				t.Fatalf("unexpected GitHub CLI calls: %v", runner.args)
			}
		})
	}
}

func TestIssueBodyUpdateRejectsDifferentPreviewAndIncompleteCreation(t *testing.T) {
	marker := issueRequestMarkerPrefix + "epic-17 sha256=" + strings.Repeat("a", 64) + " -->"
	issue := backlogIssue{ID: 194, Number: 7, Title: "Title changed since preview", Body: "Before.\n\n" + marker, Comments: new(0), URL: "https://github.com/acme/repo/issues/7"}
	store := &fakeIssueBodyUpdateStore{issue: issue}
	request := bodyUpdateRequest{
		repository: "acme/repo", number: 7, expectedDigest: plan.IssueBodyDigest(issue.Body),
		proposedDigest: plan.IssueBodyDigest(issueCreateBody("# Old title", marker)),
	}
	render := func(title string) (string, error) { return "# " + title, nil }
	if _, err := updateIssueBody(context.Background(), store, request, render); err == nil || !strings.Contains(err.Error(), "--expect-proposed-digest") {
		t.Fatalf("changed preview should stop before writing: %v", err)
	}
	request.proposedDigest = plan.IssueBodyDigest(issueCreateBody("# "+issue.Title, marker))
	root := t.TempDir()
	request.checkReceipt = func(issue backlogIssue, id, digest string) error {
		return checkCompletedIssueCreation(root, "acme/repo", issue, id, digest)
	}
	if _, err := updateIssueBody(context.Background(), store, request, render); err == nil || !strings.Contains(err.Error(), "retry the original create request") {
		t.Fatalf("missing receipt should block issue update: %v", err)
	}
	ledger, err := newFileIssueRequestLedger(root, "acme/repo", "epic-17")
	if err != nil {
		t.Fatal(err)
	}
	receipt := issueRequestReceipt{
		SchemaVersion: 1, Repository: "acme/repo", RequestID: "epic-17", RequestDigest: strings.Repeat("a", 64),
		State: issueRequestCreated, IssueID: issue.ID, IssueNumber: issue.Number, IssueURL: issue.URL,
	}
	if err := ledger.Save(receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := updateIssueBody(context.Background(), store, request, render); err == nil || !strings.Contains(err.Error(), "retry the original create request") {
		t.Fatalf("pending parent link should block issue update: %v", err)
	}
	if store.patches != 0 {
		t.Fatalf("guarded writes leaked %d PATCH calls", store.patches)
	}
	receipt.State, receipt.ParentLinked = issueRequestComplete, true
	if err := ledger.Save(receipt); err != nil {
		t.Fatal(err)
	}
	result, err := updateIssueBody(context.Background(), store, request, render)
	if err != nil || result.Status != "updated" || store.patches != 1 {
		t.Fatalf("verified update result %+v, %v, PATCH calls %d", result, err, store.patches)
	}
	result, err = updateIssueBody(context.Background(), store, request, render)
	if err != nil || result.Status != "unchanged" || result.ManagedPlan != nil || store.patches != 1 {
		t.Fatalf("idempotent retry result %+v, %v, PATCH calls %d", result, err, store.patches)
	}
}

func TestIssueBodyCommentScanRejectsMissingPageEntries(t *testing.T) {
	comments := make([]plan.GitHubComment, issueSearchPageSize)
	for index := range comments {
		comments[index] = plan.GitHubComment{ID: int64(index + 1), Body: "Ordinary comment."}
	}
	firstPage, err := json.Marshal(comments)
	if err != nil {
		t.Fatal(err)
	}
	runner := &scriptedGHRunner{outputs: [][]byte{firstPage, []byte(`[]`)}}
	store := ghBacklogIssueStore{runner: runner}
	protected, err := store.hasManagedPlan(context.Background(), "acme/repo", 7, issueSearchPageSize+1)
	if protected || err == nil || !strings.Contains(err.Error(), "count changed during scan") || len(runner.args) != 2 {
		t.Fatalf("short scan passed: protected %t, %v, calls %v", protected, err, runner.args)
	}
}

func TestExactBodyDigestSeesACheckMark(t *testing.T) {
	if exactBodyDigest("- [ ] a") == exactBodyDigest("- [x] a") {
		t.Fatal("an update would undo a check mark that was set after the preview")
	}
}
