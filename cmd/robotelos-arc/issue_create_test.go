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
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/internal/arcspec"
)

type fakeIssueStore struct {
	mu           sync.Mutex
	issues       []backlogIssue
	creates      int
	links        int
	createErr    error
	linkErr      error
	lookupErr    error
	parentErr    error
	parentChecks int
	parentLinks  map[string]bool
}

type memoryIssueRequestLedger struct {
	mu      sync.Mutex
	receipt issueRequestReceipt
	exists  bool
}

func (ledger *memoryIssueRequestLedger) Load() (issueRequestReceipt, bool, error) {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	return ledger.receipt, ledger.exists, nil
}

func (ledger *memoryIssueRequestLedger) Save(receipt issueRequestReceipt) error {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	ledger.receipt = receipt
	ledger.exists = true
	return nil
}

func (ledger *memoryIssueRequestLedger) Delete() error {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	ledger.exists = false
	return nil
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
	lockPath := filepath.Join(root, ".cache", "robotelos-arc", "plans", "issue-requests", issueRequestFileName("acme/repo", "epic-17")+".lock")
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("issue request lock was not released: %v", err)
	}
}

func TestIssueCreatePreviewsAndWritesFeatureAndStoryTemplates(t *testing.T) {
	root := writeSpecCommandFixture(t)
	for _, name := range []string{"template-catalog.yaml", "trace-payload.schema.json"} {
		path := filepath.Join("architecture", "backlog", "v1", name)
		data, err := os.ReadFile(filepath.Join("..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		writeCommandFixture(t, root, path, data)
	}
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/FR-002-story.md",
		[]byte("---\nid: FR-002\ntype: functional-requirement\ntitle: Story\nstatus: draft\nstereotype: agile\nlevel: story\ngoal: ['[[GOAL-001]]']\n---\n"))
	for _, test := range []struct {
		kind  string
		parts []string
	}{
		{kind: "feature", parts: []string{"--section", "outcome=Clear intent.", "--section", "scope=One behavior."}},
		{kind: "story", parts: []string{
			"--section", "userStory=As a user I want tracked intent.",
			"--trace", `{"schemaVersion":1,"kind":"story","trace":{"functionalRequirements":["FR-002"]}}`,
		}},
	} {
		t.Run(test.kind, func(t *testing.T) {
			store := &fakeIssueStore{}
			args := append([]string{
				"--repo", "acme/repo", "--request-id", test.kind + "-template", "--type", test.kind,
				"--title", "Tracked intent", "--section", "acceptanceCriteria=AC-01: links are visible",
			}, test.parts...)
			var output bytes.Buffer
			preview := newIssueCreateCommandWithStore(&root, func() backlogIssueStore { return store })
			preview.SetOut(&output)
			preview.SetArgs(append(append([]string(nil), args...), "--dry-run"))
			if err := preview.Execute(); err != nil {
				t.Fatal(err)
			}
			var dry issueCreatePreview
			if err := json.Unmarshal(output.Bytes(), &dry); err != nil || !dry.DryRun || store.creates != 0 {
				t.Fatalf("invalid preview %+v, %v, creates %d", dry, err, store.creates)
			}
			output.Reset()
			create := newIssueCreateCommandWithStore(&root, func() backlogIssueStore { return store })
			create.SetOut(&output)
			create.SetArgs(args)
			if err := create.Execute(); err != nil {
				t.Fatal(err)
			}
			var result issueCreateResult
			if err := json.Unmarshal(output.Bytes(), &result); err != nil || result.Kind != test.kind || result.Number != 101 ||
				store.creates != 1 || store.issues[0].Body != dry.Body {
				t.Fatalf("creation did not match preview: result %+v, %v", result, err)
			}
		})
	}
}

func TestIssueCreateReturnsChildJSONWithUnverifiedParentError(t *testing.T) {
	root := writeSpecCommandFixture(t)
	for _, name := range []string{"template-catalog.yaml", "trace-payload.schema.json"} {
		path := filepath.Join("architecture", "backlog", "v1", name)
		data, err := os.ReadFile(filepath.Join("..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		writeCommandFixture(t, root, path, data)
	}
	store := &fakeIssueStore{linkErr: errors.New("parent link was not verified")}
	command := newIssueCreateCommandWithStore(&root, func() backlogIssueStore { return store })
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&bytes.Buffer{})
	command.SetArgs([]string{
		"--repo", "acme/repo", "--request-id", "epic-link-retry", "--type", "epic", "--title", "Consolidate architecture",
		"--parent-issue", "4", "--section", "outcome=One source of truth.", "--section", "scope=In: tooling. Out: runtime.",
		"--section", "acceptanceCriteria=AC-01: no hidden side effects",
		"--trace", `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}`,
	})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "retry the same request ID") {
		t.Fatalf("issue create error = %v", err)
	}
	var result issueCreateResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil || result.ParentLinked || result.Number != 101 || result.URL == "" || result.LinkError == "" {
		t.Fatalf("issue create partial result = %+v, %v", result, err)
	}
}

func TestIssueCreateDryRunShowsExactBodyAndParentWithoutWrites(t *testing.T) {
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
		"--repo", "ACME/Repo", "--request-id", "epic-preview-1", "--type", "epic", "--title", "Consolidate architecture", "--dry-run",
		"--section", "outcome=One source of truth.", "--section", "scope=In: tooling. Out: runtime.",
		"--section", "acceptanceCriteria=AC-01: no hidden side effects",
		"--trace", `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"parentIssue":9}}`,
	})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		DryRun      bool   `json:"dryRun"`
		Repository  string `json:"repository"`
		RequestID   string `json:"requestId"`
		Title       string `json:"title"`
		ParentIssue int    `json:"parentIssue"`
		Body        string `json:"body"`
	}
	if err := json.Unmarshal(output.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.DryRun || preview.Repository != "acme/repo" || preview.RequestID != "epic-preview-1" || preview.ParentIssue != 9 || !strings.Contains(preview.Body, issueRequestMarkerPrefix+"epic-preview-1 sha256=") {
		t.Fatalf("create preview = %+v", preview)
	}
	if strings.Contains(preview.Body, `"parentIssue"`) || store.creates != 0 || store.parentChecks != 0 {
		t.Fatalf("preview had duplicate parent metadata or GitHub calls: body=%s creates=%d parentChecks=%d", preview.Body, store.creates, store.parentChecks)
	}
	if _, err := os.Stat(filepath.Join(root, ".cache")); !os.IsNotExist(err) {
		t.Fatalf("dry run created local state: %v", err)
	}
}

func TestIssueCreateValidatesOriginalTraceBeforeParentNormalization(t *testing.T) {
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
	for _, trace := range []string{
		`{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"parentIssue":9,"typo":true}}`,
		`{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"parentIssue":9,"parentIssue":10}}`,
		`{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"parentIssue":"9"}}`,
	} {
		command := newIssueCreateCommandWithStore(&root, func() backlogIssueStore { return &fakeIssueStore{} })
		command.SetArgs([]string{
			"--repo", "acme/repo", "--request-id", "trace-validation", "--type", "epic", "--title", "Validate original trace", "--dry-run",
			"--section", "outcome=One source of truth.", "--section", "scope=In: tooling. Out: runtime.",
			"--section", "acceptanceCriteria=AC-01: no hidden side effects", "--trace", trace,
		})
		if err := command.Execute(); err == nil {
			t.Errorf("invalid original trace accepted after parent normalization: %s", trace)
		}
	}
}

func TestIssueReconcileCommandIsReadOnlyAndReturnsJSON(t *testing.T) {
	root := t.TempDir()
	store := &fakeIssueStore{issues: []backlogIssue{{ID: 55, Number: 17, Title: "Known", URL: "https://github.com/acme/repo/issues/17", Body: issueRequestMarkerPrefix + "epic-17 sha256=" + strings.Repeat("a", 64) + " -->"}}}
	command := newIssueReconcileCommandWithStore(&root, func() backlogIssueStore { return store })
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetArgs([]string{"--repo", "acme/repo", "--request-id", "epic-17"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Found        bool         `json:"found"`
		ReceiptState string       `json:"receiptState"`
		Issue        backlogIssue `json:"issue"`
	}
	if err := json.Unmarshal(output.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Found || response.ReceiptState != "unrecorded" || response.Issue.Number != 17 || store.creates != 0 || store.links != 0 {
		t.Fatalf("reconcile response = %+v; creates=%d links=%d", response, store.creates, store.links)
	}
}

func TestIssueResetRequestRequiresReviewedRemoteAbsenceAndPendingReceipt(t *testing.T) {
	root := t.TempDir()
	ledger, err := newFileIssueRequestLedger(root, "acme/repo", "story-reset")
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.Save(issueRequestReceipt{SchemaVersion: 1, Repository: "acme/repo", RequestID: "story-reset", RequestDigest: strings.Repeat("a", 64), State: issueRequestPending}); err != nil {
		t.Fatal(err)
	}
	store := &fakeIssueStore{}
	command := newIssueResetRequestCommandWithStore(&root, func() backlogIssueStore { return store })
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetArgs([]string{"--repo", "ACME/Repo", "--request-id", "story-reset"})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "rerun with --confirm-no-issue") {
		t.Fatalf("unconfirmed reset = %v", err)
	}
	if _, exists, err := ledger.Load(); err != nil || !exists {
		t.Fatalf("receipt removed before confirmation: exists=%v err=%v", exists, err)
	}

	command = newIssueResetRequestCommandWithStore(&root, func() backlogIssueStore { return store })
	command.SetArgs([]string{"--repo", "acme/repo", "--request-id", "story-reset", "--confirm-no-issue"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := ledger.Load(); err != nil || exists {
		t.Fatalf("confirmed pending receipt remains: exists=%v err=%v", exists, err)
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
	for range 2 {
		wg.Go(func() {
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
		})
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
	var found []backlogIssue
	for _, issue := range store.issues {
		if issue.PullRequest != nil {
			continue
		}
		_, matches, err := findIssueRequestMarker(issue.Body, requestID)
		if err != nil {
			return nil, err
		}
		if matches {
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

func (store *fakeIssueStore) EnsureParentLink(_ context.Context, _ string, _, child backlogIssue) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.links++
	if store.parentLinks == nil {
		store.parentLinks = map[string]bool{}
	}
	store.parentLinks[strconv.FormatInt(child.ID, 10)] = true
	return store.linkErr
}

func (store *fakeIssueStore) ValidateParentIssue(_ context.Context, _ string, parentNumber int) (backlogIssue, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.parentChecks++
	if parentNumber < 1 {
		return backlogIssue{}, errors.New("invalid parent")
	}
	return backlogIssue{Number: parentNumber}, store.parentErr
}

var errCreateCommitted = errors.New("response lost after server committed create")

func TestCreateBacklogIssuePersistsMarkerAndRecoversByRequestID(t *testing.T) {
	store := &fakeIssueStore{}
	ledger := &memoryIssueRequestLedger{}
	input := issueCreateInput{
		Repository: "acme/repo", RequestID: "story-42", ParentIssue: 10,
		Draft: arcspec.IssueDraft{Kind: "story", Title: "Add safe retries", Body: "# Add safe retries\n"},
	}
	first, err := createBacklogIssue(context.Background(), store, input, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if first.Number != 101 || first.URL == "" || !first.Created || !first.ParentLinked || store.creates != 1 || store.links != 1 {
		t.Fatalf("first create = %+v, creates=%d links=%d", first, store.creates, store.links)
	}
	if !strings.Contains(store.issues[0].Body, "<!-- robotelos-arc:create:v1:story-42 ") {
		t.Fatalf("create request marker missing from body: %q", store.issues[0].Body)
	}
	second, err := createBacklogIssue(context.Background(), store, input, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if second.Number != first.Number || second.Created || !second.Recovered || store.creates != 1 || store.links != 2 {
		t.Fatalf("retry = %+v, creates=%d links=%d", second, store.creates, store.links)
	}
}

func TestCreateBacklogIssueRefusesChangedContentForSameRequestID(t *testing.T) {
	store := &fakeIssueStore{}
	ledger := &memoryIssueRequestLedger{}
	input := issueCreateInput{Repository: "acme/repo", RequestID: "feature-1", Draft: arcspec.IssueDraft{Kind: "feature", Title: "Original", Body: "# Original\n"}}
	if _, err := createBacklogIssue(context.Background(), store, input, ledger); err != nil {
		t.Fatal(err)
	}
	input.Draft.Title = "Changed"
	if _, err := createBacklogIssue(context.Background(), store, input, ledger); err == nil || !strings.Contains(err.Error(), "different content") {
		t.Fatalf("changed request error = %v", err)
	}
	if store.creates != 1 {
		t.Fatalf("changed retry created %d issues", store.creates)
	}
}

func TestCreateBacklogIssueRefusesDuplicateMarkersAndInvalidRepositories(t *testing.T) {
	input := issueCreateInput{Repository: "acme/repo", RequestID: "story-9", Draft: arcspec.IssueDraft{Kind: "story", Title: "One story", Body: "# One story\n"}}
	store := &fakeIssueStore{}
	ledger := &memoryIssueRequestLedger{}
	if _, err := createBacklogIssue(context.Background(), store, input, ledger); err != nil {
		t.Fatal(err)
	}
	store.issues = append(store.issues, store.issues[0])
	if _, err := createBacklogIssue(context.Background(), store, input, ledger); err == nil || !strings.Contains(err.Error(), "matches 2 issues") {
		t.Fatalf("duplicate marker error = %v", err)
	}
	input.Repository = "../acme/repo"
	if _, err := createBacklogIssue(context.Background(), store, input, ledger); err == nil || !strings.Contains(err.Error(), "repository") {
		t.Fatalf("unsafe repository accepted: %v", err)
	}
	if store.creates != 1 {
		t.Fatalf("invalid/duplicate retry created %d issues", store.creates)
	}
}

func TestParentIssueTraceNormalizesToNativeRelation(t *testing.T) {
	parent := 17
	payload := arcspec.IssueTracePayload{SchemaVersion: 1, Kind: "epic", Trace: arcspec.IssueTraceFields{ParentIssue: &parent}}
	normalized, number, err := normalizeCreateTraceParent(0, payload)
	if err != nil || number != parent || normalized.Trace.ParentIssue != nil {
		t.Fatalf("normalized trace parent = %+v, number=%d, error=%v", normalized, number, err)
	}
	if _, _, err := normalizeCreateTraceParent(17, payload); err == nil || !strings.Contains(err.Error(), "select one parent") {
		t.Fatalf("duplicate parent representations error = %v", err)
	}
}

func TestCreateBacklogIssueRecoversAmbiguousCreateAndFailsClosedWhenNotVisible(t *testing.T) {
	input := issueCreateInput{Repository: "acme/repo", RequestID: "epic-17", Draft: arcspec.IssueDraft{Kind: "epic", Title: "Consolidate tooling", Body: "# Consolidate tooling\n"}}
	store := &fakeIssueStore{createErr: errCreateCommitted}
	ledger := &memoryIssueRequestLedger{}
	result, err := createBacklogIssue(context.Background(), store, input, ledger)
	if err != nil || !result.Recovered || result.Number != 101 || store.creates != 1 {
		t.Fatalf("ambiguous create recovery = %+v, %v; creates=%d", result, err, store.creates)
	}
}

func TestCreateBacklogIssueDoesNotRepeatPostAfterPendingReceiptAcrossInvocations(t *testing.T) {
	input := issueCreateInput{Repository: "ACME/Repo", RequestID: "story-88", Draft: arcspec.IssueDraft{Kind: "story", Title: "Persist request intent", Body: "# Persist request intent\n"}}
	store := &fakeIssueStore{createErr: errors.New("connection dropped")}
	ledger := &memoryIssueRequestLedger{}
	if _, err := createBacklogIssue(context.Background(), store, input, ledger); err == nil || !strings.Contains(err.Error(), "outcome is unknown") {
		t.Fatalf("first uncertain create error = %v", err)
	}
	if store.creates != 1 || !ledger.exists || ledger.receipt.State != issueRequestPending {
		t.Fatalf("pending receipt = %+v, exists=%v, creates=%d", ledger.receipt, ledger.exists, store.creates)
	}
	store.createErr = nil
	if _, err := createBacklogIssue(context.Background(), store, input, ledger); err == nil || !strings.Contains(err.Error(), "pending request receipt") {
		t.Fatalf("retry without visible issue = %v", err)
	}
	if store.creates != 1 {
		t.Fatalf("pending retry posted again; creates=%d", store.creates)
	}

	body := strings.TrimRight(input.Draft.Body, "\n") + "\n\n" + issueRequestMarker(input)
	store.mu.Lock()
	store.issues = append(store.issues, backlogIssue{ID: 901, Number: 88, Title: input.Draft.Title, Body: body, URL: "https://github.com/acme/repo/issues/88"})
	store.mu.Unlock()
	result, err := createBacklogIssue(context.Background(), store, input, ledger)
	if err != nil || !result.Recovered || result.Number != 88 || store.creates != 1 {
		t.Fatalf("visible pending issue recovery = %+v, %v; creates=%d", result, err, store.creates)
	}
	if ledger.receipt.Repository != "acme/repo" {
		t.Fatalf("repository identity was not normalized in receipt: %+v", ledger.receipt)
	}
}

func TestCreateBacklogIssuePendingIntentSurvivesProcessStyleLedgerReopen(t *testing.T) {
	root := t.TempDir()
	input := issueCreateInput{Repository: "acme/repo", RequestID: "story-durable", Draft: arcspec.IssueDraft{Kind: "story", Title: "Persist across restarts", Body: "# Persist across restarts\n"}}
	firstLedger, err := newFileIssueRequestLedger(root, input.Repository, input.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeIssueStore{createErr: errors.New("connection interrupted")}
	if _, err := createBacklogIssue(context.Background(), store, input, firstLedger); err == nil {
		t.Fatal("interrupted create did not report unknown outcome")
	}
	secondLedger, err := newFileIssueRequestLedger(root, input.Repository, input.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	store.createErr = nil
	if _, err := createBacklogIssue(context.Background(), store, input, secondLedger); err == nil || !strings.Contains(err.Error(), "pending request receipt") {
		t.Fatalf("reopened receipt allowed another create: %v", err)
	}
	if store.creates != 1 {
		t.Fatalf("reopened receipt allowed %d create calls", store.creates)
	}
}

func TestCreateBacklogIssueValidatesParentBeforeCreate(t *testing.T) {
	store := &fakeIssueStore{parentErr: errors.New("parent unavailable")}
	input := issueCreateInput{Repository: "acme/repo", RequestID: "task-1", ParentIssue: 18, Draft: arcspec.IssueDraft{Kind: "task", Title: "Child", Body: "# Child\n"}}
	ledger := &memoryIssueRequestLedger{}
	if _, err := createBacklogIssue(context.Background(), store, input, ledger); err == nil || !strings.Contains(err.Error(), "parent unavailable") {
		t.Fatalf("invalid parent error = %v", err)
	}
	if store.creates != 0 || ledger.exists {
		t.Fatalf("invalid parent caused side effects: creates=%d receipt=%v", store.creates, ledger.exists)
	}
}

func TestCreateBacklogIssueReturnsCreatedIssueWhenParentLinkFails(t *testing.T) {
	store := &fakeIssueStore{linkErr: errors.New("link endpoint unavailable")}
	ledger := &memoryIssueRequestLedger{}
	input := issueCreateInput{Repository: "acme/repo", RequestID: "task-5", ParentIssue: 4, Draft: arcspec.IssueDraft{Kind: "task", Title: "Verify output", Body: "# Verify output\n"}}
	first, err := createBacklogIssue(context.Background(), store, input, ledger)
	if err != nil || !first.Created || first.ParentLinked || !strings.Contains(first.LinkError, "link endpoint unavailable") || first.Number == 0 || first.URL == "" {
		t.Fatalf("link failure result = %+v, %v", first, err)
	}
	if ledger.receipt.State != issueRequestCreated || ledger.receipt.IssueID < 1 || ledger.receipt.IssueNumber != first.Number {
		t.Fatalf("known issue identity was not persisted before parent linking: %+v", ledger.receipt)
	}
	store.linkErr = nil
	second, err := createBacklogIssue(context.Background(), store, input, ledger)
	if err != nil || !second.Recovered || !second.ParentLinked || store.creates != 1 || store.links != 2 {
		t.Fatalf("link retry = %+v, %v; creates=%d links=%d", second, err, store.creates, store.links)
	}
}

func TestGHBacklogIssueStorePaginatesAndFiltersExactRequestMarker(t *testing.T) {
	marker := issueRequestMarkerPrefix + "epic-17 sha256=" + strings.Repeat("a", 64) + " -->"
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

func TestGHBacklogIssueStoreRequiresExactReservedMarkerAndIgnoresPullRequests(t *testing.T) {
	input := issueCreateInput{Repository: "acme/repo", RequestID: "story-88", Draft: arcspec.IssueDraft{Kind: "story", Title: "Persist request intent", Body: "# Persist request intent\n"}}
	marker := issueRequestMarker(input)
	issueJSON, err := json.Marshal([]backlogIssue{{ID: 1, Number: 1, Title: "Quoted", Body: "Example marker: " + marker}})
	if err != nil {
		t.Fatal(err)
	}
	store := ghBacklogIssueStore{runner: &scriptedGHRunner{outputs: [][]byte{issueJSON}}}
	if _, err := store.FindByRequestID(context.Background(), "acme/repo", input.RequestID); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("quoted marker error = %v", err)
	}

	pullRequestJSON, err := json.Marshal([]backlogIssue{{ID: 2, Number: 2, Title: "PR", Body: marker, PullRequest: &struct {
		URL string `json:"url"`
	}{URL: "https://github.com/acme/repo/pull/2"}}})
	if err != nil {
		t.Fatal(err)
	}
	store = ghBacklogIssueStore{runner: &scriptedGHRunner{outputs: [][]byte{pullRequestJSON}}}
	matches, err := store.FindByRequestID(context.Background(), "acme/repo", input.RequestID)
	if err != nil || len(matches) != 0 {
		t.Fatalf("pull request marker matches = %+v, error=%v", matches, err)
	}
}

func TestIssueRequestMarkerIDsUseExactTokenBoundaries(t *testing.T) {
	validLongID := issueRequestMarkerPrefix + "story-12 sha256=" + strings.Repeat("a", 64) + " -->"
	if _, found, err := findIssueRequestMarker(validLongID, "story-1"); err != nil || found {
		t.Fatalf("prefix request ID matched longer ID: found=%v err=%v", found, err)
	}
	if _, found, err := findIssueRequestMarker(validLongID, "story-12"); err != nil || !found {
		t.Fatalf("exact request ID did not match: found=%v err=%v", found, err)
	}
	malformedExactID := issueRequestMarkerPrefix + "story-1 sha256=abcd -->"
	if _, _, err := findIssueRequestMarker(malformedExactID, "story-1"); err == nil {
		t.Fatal("malformed exact request marker was ignored")
	}
}

func TestGHBacklogIssueStoreRejectsNullPageResponse(t *testing.T) {
	store := ghBacklogIssueStore{runner: &scriptedGHRunner{outputs: [][]byte{[]byte("null")}}}
	if _, err := store.FindByRequestID(context.Background(), "acme/repo", "epic-17"); err == nil || !strings.Contains(err.Error(), "must be a JSON array") {
		t.Fatalf("null page error = %v", err)
	}
}

const testParentIssueJSON = `{"id":44,"number":4,"html_url":"https://github.com/acme/repo/issues/4"}`

func testParentLinkIssues() (parent, child backlogIssue) {
	return backlogIssue{ID: 44, Number: 4, URL: "https://github.com/acme/repo/issues/4"},
		backlogIssue{ID: 303, Number: 18, URL: "https://github.com/acme/repo/issues/18"}
}

func TestGHBacklogValidateParentRequiresCanonicalIdentityAndArray(t *testing.T) {
	for _, test := range []struct {
		name      string
		responses [][]byte
	}{
		{name: "wrong repository", responses: [][]byte{[]byte(strings.Replace(testParentIssueJSON, "acme/repo", "other/repo", 1))}},
		{name: "malformed native listing", responses: [][]byte{[]byte(testParentIssueJSON), []byte("null")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &scriptedGHRunner{outputs: test.responses}
			store := ghBacklogIssueStore{runner: runner}
			if _, err := store.ValidateParentIssue(context.Background(), "acme/repo", 4); err == nil {
				t.Fatal("invalid parent probe accepted")
			}
			if len(runner.args) != len(test.responses) {
				t.Fatalf("unexpected calls: %v", runner.args)
			}
		})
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
	parent, child := testParentLinkIssues()
	if err := store.EnsureParentLink(context.Background(), "acme/repo", parent, child); err == nil || !strings.Contains(err.Error(), "more than 2500 sub-issues") {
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
		[]byte(testParentIssueJSON),
		[]byte(`[]`),
		[]byte(`{"id":303}`),
		[]byte(testParentIssueJSON),
	}}
	store := ghBacklogIssueStore{runner: runner}
	issue, err := store.Create(context.Background(), "acme/repo", "Created", "body")
	if err != nil || issue.ID != 101 || issue.Number != 17 {
		t.Fatalf("created issue = %+v, error = %v", issue, err)
	}
	parent, child := testParentLinkIssues()
	if err := store.EnsureParentLink(context.Background(), "acme/repo", parent, issue); err != nil {
		t.Fatalf("existing parent link: %v", err)
	}
	if err := store.EnsureParentLink(context.Background(), "acme/repo", parent, child); err != nil {
		t.Fatalf("new parent link: %v", err)
	}
	if len(runner.args) != 6 || runner.args[0][1] != "-X" || runner.args[0][2] != "POST" || !strings.Contains(runner.args[1][1], "page=1") || !strings.Contains(runner.args[2][1], "/issues/17/parent") || !strings.Contains(runner.args[3][1], "page=1") || runner.args[4][2] != "POST" {
		t.Fatalf("GitHub calls = %v", runner.args)
	}
	var createBody map[string]string
	if err := json.Unmarshal(runner.inputs[0], &createBody); err != nil || createBody["title"] != "Created" || createBody["body"] != "body" {
		t.Fatalf("create request body = %s, error = %v", runner.inputs[0], err)
	}
	var linkBody map[string]int64
	if err := json.Unmarshal(runner.inputs[4], &linkBody); err != nil || linkBody["sub_issue_id"] != 303 {
		t.Fatalf("parent link request body = %s, error = %v", runner.inputs[4], err)
	}
}

func TestGHBacklogParentLinkVerifiesAmbiguousAndUnconfirmedWrites(t *testing.T) {
	for _, test := range []struct {
		name      string
		postError error
		readback  string
		wantError bool
	}{
		{name: "lost response after commit", postError: errors.New("connection closed"), readback: testParentIssueJSON},
		{name: "success without link", readback: strings.Replace(testParentIssueJSON, `"id":44`, `"id":45`, 1), wantError: true},
		{name: "error without link", postError: errors.New("connection closed"), readback: `null`, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &scriptedGHRunner{
				outputs: [][]byte{[]byte(`[]`), []byte(`{"id":303}`), []byte(test.readback)},
				errors:  []error{nil, test.postError},
			}
			store := ghBacklogIssueStore{runner: runner}
			parent, child := testParentLinkIssues()
			err := store.EnsureParentLink(context.Background(), "acme/repo", parent, child)
			if (err != nil) != test.wantError || test.wantError && !strings.Contains(err.Error(), "parent link was not verified") {
				t.Fatalf("parent link error = %v, want error %t", err, test.wantError)
			}
			if len(runner.args) != 3 || runner.args[1][2] != "POST" || !strings.Contains(runner.args[2][1], "/issues/18/parent") {
				t.Fatalf("expected read, one POST, and readback: %v", runner.args)
			}
		})
	}
}

func TestGHBacklogExistingChildRequiresMatchingParentIdentity(t *testing.T) {
	runner := &scriptedGHRunner{outputs: [][]byte{
		[]byte(`[{"id":303,"number":18}]`),
		[]byte(strings.Replace(testParentIssueJSON, `"id":44`, `"id":45`, 1)),
	}}
	store := ghBacklogIssueStore{runner: runner}
	parent, child := testParentLinkIssues()
	if err := store.EnsureParentLink(context.Background(), "acme/repo", parent, child); err == nil || !strings.Contains(err.Error(), "parent link was not verified") {
		t.Fatalf("mismatched parent verification = %v", err)
	}
	if len(runner.args) != 2 || !strings.Contains(runner.args[1][1], "/issues/18/parent") {
		t.Fatalf("existing link should only perform reads: %v", runner.args)
	}
}

func TestGHBacklogIssueStoreIgnoresTheCloudAttribution(t *testing.T) {
	const footer = `\n\n---\n_Generated by [Claude Code](https://claude.ai/code)_`
	issue := `{"id":101,"number":17,"title":"Created","body":"body` + footer + `","html_url":"https://github.com/acme/repo/issues/17"}`
	store := ghBacklogIssueStore{runner: &scriptedGHRunner{outputs: [][]byte{[]byte(issue), []byte(issue), []byte("[" + issue + "]")}}}
	created, err := store.Create(context.Background(), "acme/repo", "Created", "body")
	if err != nil || created.Body != "body" {
		t.Errorf("created body %q, %v", created.Body, err)
	}
	read, err := store.readIssue(context.Background(), "acme/repo", 17)
	if err != nil || read.Body != "body" {
		t.Errorf("read body %q, %v", read.Body, err)
	}
	listed, err := store.ListIssuePage(context.Background(), "acme/repo", 1)
	if err != nil || len(listed) != 1 || listed[0].Body != "body" {
		t.Errorf("listed issues %+v, %v", listed, err)
	}
}
