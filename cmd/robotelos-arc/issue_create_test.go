// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/internal/arcspec"
)

type fakeIssueStore struct {
	mu          sync.Mutex
	issues      []backlogIssue
	creates     int
	links       int
	createErr   error
	linkErr     error
	lookupErr   error
	parentLinks map[string]bool
}

type scriptedGHRunner struct {
	args    [][]string
	inputs  [][]byte
	outputs [][]byte
	errors  []error
}

func (runner *scriptedGHRunner) Run(_ context.Context, args []string, input []byte) ([]byte, error) {
	runner.args = append(runner.args, append([]string(nil), args...))
	runner.inputs = append(runner.inputs, append([]byte(nil), input...))
	index := len(runner.args) - 1
	if index < len(runner.errors) && runner.errors[index] != nil {
		return nil, runner.errors[index]
	}
	if index >= len(runner.outputs) {
		return nil, fmt.Errorf("unexpected gh call %d", index)
	}
	return runner.outputs[index], nil
}

func TestIssueCreateCommandRequiresExplicitWriteAndReturnsJSON(t *testing.T) {
	root := writeSpecCommandFixture(t)
	catalog, err := os.ReadFile(filepath.Join("..", "..", "architecture", "backlog", "v1", "template-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(filepath.Join("..", "..", "architecture", "backlog", "v1", "trace-payload.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeCommandFixture(t, root, "architecture/backlog/v1/template-catalog.yaml", catalog)
	writeCommandFixture(t, root, "architecture/backlog/v1/trace-payload.schema.json", schema)
	store := &fakeIssueStore{}
	command := newIssueCreateCommandWithStore(&root, func() backlogIssueStore { return store })
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetArgs([]string{
		"--repo", "acme/repo", "--request-id", "epic-17", "--type", "epic", "--title", "Consolidate architecture",
		"--section", "outcome=One source of truth.", "--section", "scope=In: tooling. Out: runtime.",
		"--section", "acceptanceCriteria=AC-01: no hidden side effects",
		"--trace", `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}`,
	})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	var result issueCreateResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Number != 101 || !result.Created || result.URL == "" || store.creates != 1 {
		t.Fatalf("issue create result = %+v; creates=%d", result, store.creates)
	}
	lockPath := filepath.Join(root, ".cache", "robotelos-arc", "plans", "issue-requests", "acme--repo--epic-17.json.lock")
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("issue request lock was not released: %v", err)
	}
}

func TestIssueReconcileCommandIsReadOnlyAndReturnsJSON(t *testing.T) {
	store := &fakeIssueStore{issues: []backlogIssue{{ID: 55, Number: 17, Title: "Known", URL: "https://github.com/acme/repo/issues/17", Body: issueRequestMarkerPrefix + "epic-17 sha256=abcd -->"}}}
	command := newIssueReconcileCommandWithStore(func() backlogIssueStore { return store })
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetArgs([]string{"--repo", "acme/repo", "--request-id", "epic-17"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Found bool         `json:"found"`
		Issue backlogIssue `json:"issue"`
	}
	if err := json.Unmarshal(output.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Found || response.Issue.Number != 17 || store.creates != 0 || store.links != 0 {
		t.Fatalf("reconcile response = %+v; creates=%d links=%d", response, store.creates, store.links)
	}
}

func TestConcurrentIssueCreateCommandsSerializeSameWorkspaceRequest(t *testing.T) {
	root := writeSpecCommandFixture(t)
	catalog, err := os.ReadFile(filepath.Join("..", "..", "architecture", "backlog", "v1", "template-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(filepath.Join("..", "..", "architecture", "backlog", "v1", "trace-payload.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeCommandFixture(t, root, "architecture/backlog/v1/template-catalog.yaml", catalog)
	writeCommandFixture(t, root, "architecture/backlog/v1/trace-payload.schema.json", schema)
	store := &fakeIssueStore{}
	var wg sync.WaitGroup
	errorsSeen := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			command := newIssueCreateCommandWithStore(&root, func() backlogIssueStore { return store })
			command.SetArgs([]string{
				"--repo", "acme/repo", "--request-id", "epic-17", "--type", "epic", "--title", "Consolidate architecture",
				"--section", "outcome=One source of truth.", "--section", "scope=In: tooling. Out: runtime.",
				"--section", "acceptanceCriteria=AC-01: no hidden side effects",
				"--trace", `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}`,
			})
			if err := command.Execute(); err != nil {
				errorsSeen <- err
			}
		}()
	}
	wg.Wait()
	close(errorsSeen)
	for err := range errorsSeen {
		t.Error(err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.creates != 1 || len(store.issues) != 1 {
		t.Fatalf("concurrent requests created %d issues and left %d records", store.creates, len(store.issues))
	}
}

func (store *fakeIssueStore) FindByRequestID(_ context.Context, _, requestID string) ([]backlogIssue, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.lookupErr != nil {
		return nil, store.lookupErr
	}
	marker := issueRequestMarkerPrefix + requestID + " "
	var found []backlogIssue
	for _, issue := range store.issues {
		if strings.Contains(issue.Body, marker) {
			found = append(found, issue)
		}
	}
	return found, nil
}

func (store *fakeIssueStore) Create(_ context.Context, _, title, body string) (backlogIssue, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.creates++
	issue := backlogIssue{ID: int64(200 + store.creates), Number: 100 + store.creates, Title: title, Body: body, URL: "https://github.com/acme/repo/issues/101"}
	if store.createErr == nil || errors.Is(store.createErr, errCreateCommitted) {
		store.issues = append(store.issues, issue)
	}
	return issue, store.createErr
}

func (store *fakeIssueStore) EnsureParentLink(_ context.Context, _ string, _ int, childID int64) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.links++
	if store.parentLinks == nil {
		store.parentLinks = map[string]bool{}
	}
	store.parentLinks[fmt.Sprint(childID)] = true
	return store.linkErr
}

var errCreateCommitted = errors.New("response lost after server committed create")

func TestCreateBacklogIssuePersistsMarkerAndRecoversByRequestID(t *testing.T) {
	store := &fakeIssueStore{}
	input := issueCreateInput{
		Repository: "acme/repo", RequestID: "story-42", ParentIssue: 10,
		Draft: arcspec.IssueDraft{Kind: "story", Title: "Add safe retries", Body: "# Add safe retries\n"},
	}
	first, err := createBacklogIssue(context.Background(), store, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.Number != 101 || first.URL == "" || !first.Created || !first.ParentLinked || store.creates != 1 || store.links != 1 {
		t.Fatalf("first create = %+v, creates=%d links=%d", first, store.creates, store.links)
	}
	if !strings.Contains(store.issues[0].Body, "<!-- robotelos-arc:create:v1:story-42 ") {
		t.Fatalf("create request marker missing from body: %q", store.issues[0].Body)
	}
	second, err := createBacklogIssue(context.Background(), store, input)
	if err != nil {
		t.Fatal(err)
	}
	if second.Number != first.Number || second.Created || !second.Recovered || store.creates != 1 || store.links != 2 {
		t.Fatalf("retry = %+v, creates=%d links=%d", second, store.creates, store.links)
	}
}

func TestCreateBacklogIssueRefusesChangedContentForSameRequestID(t *testing.T) {
	store := &fakeIssueStore{}
	input := issueCreateInput{Repository: "acme/repo", RequestID: "feature-1", Draft: arcspec.IssueDraft{Kind: "feature", Title: "Original", Body: "# Original\n"}}
	if _, err := createBacklogIssue(context.Background(), store, input); err != nil {
		t.Fatal(err)
	}
	input.Draft.Title = "Changed"
	if _, err := createBacklogIssue(context.Background(), store, input); err == nil || !strings.Contains(err.Error(), "different content") {
		t.Fatalf("changed request error = %v", err)
	}
	if store.creates != 1 {
		t.Fatalf("changed retry created %d issues", store.creates)
	}
}

func TestCreateBacklogIssueRefusesDuplicateMarkersAndInvalidRepositories(t *testing.T) {
	input := issueCreateInput{Repository: "acme/repo", RequestID: "story-9", Draft: arcspec.IssueDraft{Kind: "story", Title: "One story", Body: "# One story\n"}}
	store := &fakeIssueStore{}
	if _, err := createBacklogIssue(context.Background(), store, input); err != nil {
		t.Fatal(err)
	}
	store.issues = append(store.issues, store.issues[0])
	if _, err := createBacklogIssue(context.Background(), store, input); err == nil || !strings.Contains(err.Error(), "matches 2 issues") {
		t.Fatalf("duplicate marker error = %v", err)
	}
	input.Repository = "../acme/repo"
	if _, err := createBacklogIssue(context.Background(), store, input); err == nil || !strings.Contains(err.Error(), "repository") {
		t.Fatalf("unsafe repository accepted: %v", err)
	}
	if store.creates != 1 {
		t.Fatalf("invalid/duplicate retry created %d issues", store.creates)
	}
}

func TestParentIssueSelectionRejectsDuplicateRepresentations(t *testing.T) {
	for _, value := range []int{17, 18} {
		if err := validateParentIssueSelection(17, &value); err == nil || !strings.Contains(err.Error(), "select one parent representation") {
			t.Errorf("native parent plus trace parent %d error = %v", value, err)
		}
	}
	traceParent := 17
	if err := validateParentIssueSelection(0, &traceParent); err != nil {
		t.Fatalf("trace fallback rejected: %v", err)
	}
	if err := validateParentIssueSelection(17, nil); err != nil {
		t.Fatalf("native parent link rejected: %v", err)
	}
}

func TestCreateBacklogIssueRecoversAmbiguousCreateAndFailsClosedWhenNotVisible(t *testing.T) {
	input := issueCreateInput{Repository: "acme/repo", RequestID: "epic-17", Draft: arcspec.IssueDraft{Kind: "epic", Title: "Consolidate tooling", Body: "# Consolidate tooling\n"}}
	store := &fakeIssueStore{createErr: errCreateCommitted}
	result, err := createBacklogIssue(context.Background(), store, input)
	if err != nil || !result.Recovered || result.Number != 101 || store.creates != 1 {
		t.Fatalf("ambiguous create recovery = %+v, %v; creates=%d", result, err, store.creates)
	}
	store = &fakeIssueStore{createErr: errors.New("network timeout")}
	if _, err := createBacklogIssue(context.Background(), store, input); err == nil || !strings.Contains(err.Error(), "outcome is unknown") {
		t.Fatalf("unresolved create error = %v", err)
	}
	if store.creates != 1 {
		t.Fatalf("ambiguous create retried %d times", store.creates)
	}
}

func TestCreateBacklogIssueReturnsCreatedIssueWhenParentLinkFails(t *testing.T) {
	store := &fakeIssueStore{linkErr: errors.New("link endpoint unavailable")}
	input := issueCreateInput{Repository: "acme/repo", RequestID: "task-5", ParentIssue: 4, Draft: arcspec.IssueDraft{Kind: "task", Title: "Verify output", Body: "# Verify output\n"}}
	first, err := createBacklogIssue(context.Background(), store, input)
	if err != nil || !first.Created || first.ParentLinked || !strings.Contains(first.LinkError, "link endpoint unavailable") || first.Number == 0 || first.URL == "" {
		t.Fatalf("link failure result = %+v, %v", first, err)
	}
	store.linkErr = nil
	second, err := createBacklogIssue(context.Background(), store, input)
	if err != nil || !second.Recovered || !second.ParentLinked || store.creates != 1 || store.links != 2 {
		t.Fatalf("link retry = %+v, %v; creates=%d links=%d", second, err, store.creates, store.links)
	}
}

func TestGHBacklogIssueStorePaginatesAndFiltersExactRequestMarker(t *testing.T) {
	marker := issueRequestMarkerPrefix + "epic-17 sha256=abcd -->"
	firstPage := make([]backlogIssue, issueSearchPageSize)
	for i := range firstPage {
		firstPage[i] = backlogIssue{ID: int64(i + 1), Number: i + 1, Body: "unrelated"}
	}
	secondPage := []backlogIssue{{ID: 101, Number: 101, Title: "Target", Body: marker, URL: "https://github.com/acme/repo/issues/101"}}
	firstJSON, _ := json.Marshal(firstPage)
	secondJSON, _ := json.Marshal(secondPage)
	runner := &scriptedGHRunner{outputs: [][]byte{firstJSON, secondJSON}}
	store := ghBacklogIssueStore{runner: runner}
	issues, err := store.FindByRequestID(context.Background(), "acme/repo", "epic-17")
	if err != nil || len(issues) != 1 || issues[0].Number != 101 {
		t.Fatalf("found issues = %+v, error = %v", issues, err)
	}
	if len(runner.args) != 2 || !strings.Contains(runner.args[0][1], "per_page=100&page=1") || !strings.Contains(runner.args[1][1], "per_page=100&page=2") {
		t.Fatalf("issue list arguments = %v", runner.args)
	}
}

func TestGHBacklogIssueStoreFailsClosedAtBoundedScanLimit(t *testing.T) {
	fullPage := make([]backlogIssue, issueSearchPageSize)
	for i := range fullPage {
		fullPage[i] = backlogIssue{ID: int64(i + 1), Number: i + 1, Body: "unrelated"}
	}
	pageJSON, err := json.Marshal(fullPage)
	if err != nil {
		t.Fatal(err)
	}
	outputs := make([][]byte, issueSearchMaxPages+1)
	for i := range outputs {
		outputs[i] = pageJSON
	}
	runner := &scriptedGHRunner{outputs: outputs}
	store := ghBacklogIssueStore{runner: runner}
	if _, err := store.FindByRequestID(context.Background(), "acme/repo", "epic-17"); err == nil || !strings.Contains(err.Error(), "more than 2500 issues") {
		t.Fatalf("bounded scan error = %v", err)
	}
	if len(runner.args) != issueSearchMaxPages+1 {
		t.Fatalf("bounded scan made %d calls, want %d", len(runner.args), issueSearchMaxPages+1)
	}
}

func TestGHBacklogIssueStoreCapsPageBytesAndParentLinkScan(t *testing.T) {
	oversized := bytes.Repeat([]byte("x"), issueSearchMaxResponseBytes+1)
	store := ghBacklogIssueStore{runner: &scriptedGHRunner{outputs: [][]byte{oversized}}}
	if _, err := store.FindByRequestID(context.Background(), "acme/repo", "epic-17"); err == nil || !strings.Contains(err.Error(), "exceeds 8388608 bytes") {
		t.Fatalf("oversized issue page error = %v", err)
	}

	fullPage := make([]backlogIssue, issueSearchPageSize)
	for i := range fullPage {
		fullPage[i] = backlogIssue{ID: int64(i + 1), Number: i + 1, Body: "unrelated"}
	}
	pageJSON, err := json.Marshal(fullPage)
	if err != nil {
		t.Fatal(err)
	}
	outputs := make([][]byte, issueSearchMaxPages)
	for i := range outputs {
		outputs[i] = pageJSON
	}
	runner := &scriptedGHRunner{outputs: outputs}
	store = ghBacklogIssueStore{runner: runner}
	if err := store.EnsureParentLink(context.Background(), "acme/repo", 4, 99999); err == nil || !strings.Contains(err.Error(), "more than 2500 sub-issues") {
		t.Fatalf("parent link scan error = %v", err)
	}
	if len(runner.args) != issueSearchMaxPages {
		t.Fatalf("parent link scan made %d calls, want %d", len(runner.args), issueSearchMaxPages)
	}
}

func TestGHBacklogIssueStoreWritesIssueAndIdempotentlyLinksParent(t *testing.T) {
	runner := &scriptedGHRunner{outputs: [][]byte{
		[]byte(`{"id":101,"number":17,"title":"Created","body":"body","html_url":"https://github.com/acme/repo/issues/17"}`),
		[]byte(`[{"id":101,"number":17}]`),
		[]byte(`[]`),
		[]byte(`{"id":202}`),
	}}
	store := ghBacklogIssueStore{runner: runner}
	issue, err := store.Create(context.Background(), "acme/repo", "Created", "body")
	if err != nil || issue.ID != 101 || issue.Number != 17 {
		t.Fatalf("created issue = %+v, error = %v", issue, err)
	}
	if err := store.EnsureParentLink(context.Background(), "acme/repo", 4, issue.ID); err != nil {
		t.Fatalf("existing parent link: %v", err)
	}
	if err := store.EnsureParentLink(context.Background(), "acme/repo", 4, 303); err != nil {
		t.Fatalf("new parent link: %v", err)
	}
	if len(runner.args) != 4 || runner.args[0][1] != "-X" || runner.args[0][2] != "POST" || !strings.Contains(runner.args[1][1], "page=1") || !strings.Contains(runner.args[2][1], "page=1") || runner.args[3][2] != "POST" {
		t.Fatalf("GitHub calls = %v", runner.args)
	}
	var createBody map[string]string
	if err := json.Unmarshal(runner.inputs[0], &createBody); err != nil || createBody["title"] != "Created" || createBody["body"] != "body" {
		t.Fatalf("create request body = %s, error = %v", runner.inputs[0], err)
	}
	var linkBody map[string]int64
	if err := json.Unmarshal(runner.inputs[3], &linkBody); err != nil || linkBody["sub_issue_id"] != 303 {
		t.Fatalf("parent link request body = %s, error = %v", runner.inputs[3], err)
	}
}
