// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

type fakeTitleStore struct {
	issue     backlogIssue
	reads     int
	patches   int
	changeAt  int
	lostReply bool
}

func (store *fakeTitleStore) readIssue(context.Context, string, int) (backlogIssue, error) {
	store.reads++
	if store.reads == store.changeAt {
		store.issue.Title = "Human edit"
	}
	return store.issue, nil
}

func (store *fakeTitleStore) patchIssueTitle(_ context.Context, _ string, _ int, title string) error {
	store.patches++
	store.issue.Title = title
	if store.lostReply {
		return errors.New("response lost")
	}
	return nil
}

func TestIssueTitleUpdatePreviewAndRetry(t *testing.T) {
	store := &fakeTitleStore{issue: backlogIssue{ID: 2, Number: 7, URL: "https://github.com/acme/repo/issues/7", Title: "Old title", Body: "Keep this body."}}
	root := t.TempDir()
	run := func(flags ...string) (string, error) {
		cmd := newIssueUpdateCommandWithStore(&root, func() issueTitleStore { return store })
		cmd.SetArgs(append([]string{"--repo", "acme/repo", "--issue", "7", "--title", "New title"}, flags...))
		var output bytes.Buffer
		cmd.SetOut(&output)
		err := cmd.Execute()
		return output.String(), err
	}
	if output, err := run("--dry-run"); err != nil || store.patches != 0 || !strings.Contains(output, "Old title") || !strings.Contains(output, "New title") {
		t.Fatalf("preview wrote the issue or failed: %v", err)
	}
	if _, err := run("--expect-title", "Wrong title"); err == nil || store.patches != 0 {
		t.Fatalf("stale title was accepted: %v", err)
	}
	store.lostReply = true
	if _, err := run("--expect-title", "Old title"); err != nil || store.patches != 1 || store.issue.Body != "Keep this body." {
		t.Fatalf("ambiguous response did not reconcile: %v, %#v", err, store)
	}
	if _, err := run("--expect-title", "Old title"); err != nil || store.patches != 1 {
		t.Fatalf("retry modified an already updated issue: %v", err)
	}
}

func TestIssueTitleUpdateDetectsConcurrentEditBeforePatch(t *testing.T) {
	store := &fakeTitleStore{
		issue:    backlogIssue{ID: 2, Number: 7, URL: "https://github.com/acme/repo/issues/7", Title: "Old title"},
		changeAt: 2,
	}
	_, err := updateIssueTitle(t.Context(), store, titleUpdateRequest{repository: "acme/repo", number: 7, title: "New title", expected: "Old title"})
	if err == nil || !strings.Contains(err.Error(), "changed before update") || store.patches != 0 {
		t.Fatalf("observed concurrent edit was overwritten: %v", err)
	}
}

func TestIssueTitleUpdatePreservesPendingCreationRecovery(t *testing.T) {
	marker := issueRequestMarkerPrefix + "epic-17 sha256=" + strings.Repeat("a", 64) + " -->"
	store := &fakeTitleStore{issue: backlogIssue{
		ID: 2, Number: 7, URL: "https://github.com/acme/repo/issues/7", Title: "Old title", Body: "Description.\n\n" + marker,
	}}
	request := titleUpdateRequest{root: t.TempDir(), repository: "acme/repo", number: 7, title: "New title", expected: "Old title"}
	result, err := updateIssueTitle(t.Context(), store, titleUpdateRequest{
		root: request.root, repository: request.repository, number: request.number, title: request.title, dryRun: true,
	})
	if err != nil || !strings.Contains(result.WriteBlocker, "retry the original create request") {
		t.Fatalf("preview did not show pending create recovery: %+v, %v", result, err)
	}
	if _, err := updateIssueTitle(t.Context(), store, request); err == nil || !strings.Contains(err.Error(), "retry the original create request") || store.patches != 0 {
		t.Fatalf("title update interrupted pending create recovery: %v, %#v", err, store)
	}
}

func TestIssueTitleUpdateGHTransportPatchesOnlyTitle(t *testing.T) {
	before := []byte(`{"id":2,"number":7,"title":"Old title","body":"Original source","html_url":"https://github.com/acme/repo/issues/7"}`)
	after := []byte(`{"id":2,"number":7,"title":"New title","body":"Edited by a human","html_url":"https://github.com/acme/repo/issues/7"}`)
	runner := &scriptedGHRunner{outputs: [][]byte{before, before, nil, after}}
	result, err := updateIssueTitle(t.Context(), ghBacklogIssueStore{runner: runner},
		titleUpdateRequest{repository: "acme/repo", number: 7, title: "New title", expected: "Old title"})
	if err != nil || result.Status != "updated" || len(runner.args) != 4 {
		t.Fatalf("update result=%+v calls=%v err=%v", result, runner.args, err)
	}
	if !slices.Equal(runner.args[2], []string{"api", "--hostname", "github.com", "-X", "PATCH", "repos/acme/repo/issues/7", "--input", "-"}) {
		t.Fatalf("unexpected PATCH arguments: %v", runner.args[2])
	}
	for _, read := range []int{0, 1, 3} {
		if !slices.Equal(runner.args[read], []string{"api", "--hostname", "github.com", "repos/acme/repo/issues/7"}) {
			t.Fatalf("unexpected read or hostname: %v", runner.args[read])
		}
	}
	var fields map[string]string
	if err := json.Unmarshal(runner.inputs[2], &fields); err != nil || len(fields) != 1 || fields["title"] != "New title" {
		t.Fatalf("PATCH included unintended fields: %s (%v)", runner.inputs[2], err)
	}
}

func TestIssueTitleUpdateRejectsInvalidUTF8BeforeReading(t *testing.T) {
	store := &fakeTitleStore{}
	_, err := updateIssueTitle(t.Context(), store,
		titleUpdateRequest{repository: "acme/repo", number: 7, title: "\xff", expected: "Old title"})
	if err == nil || store.reads != 0 || store.patches != 0 {
		t.Fatalf("invalid UTF-8 made a remote request: reads=%d patches=%d err=%v", store.reads, store.patches, err)
	}
}

func TestIssueTitleUpdateRejectsPullRequest(t *testing.T) {
	pull := []byte(`{"id":2,"number":7,"title":"Old title","html_url":"https://github.com/acme/repo/pull/7","pull_request":{"url":"https://api.github.com/repos/acme/repo/pulls/7"}}`)
	runner := &scriptedGHRunner{outputs: [][]byte{pull}}
	_, err := updateIssueTitle(t.Context(), ghBacklogIssueStore{runner: runner},
		titleUpdateRequest{repository: "acme/repo", number: 7, title: "New title", expected: "Old title"})
	if err == nil || len(runner.args) != 1 {
		t.Fatalf("pull request was treated as an issue: calls=%v err=%v", runner.args, err)
	}
}
