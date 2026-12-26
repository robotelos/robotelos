// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

func offlineCommandFixture(t *testing.T) (*commandPlanStore, plan.Payload) {
	t.Helper()
	issue := plan.GitHubIssue{Repository: "robotelos/robotelos", Number: 794, Body: "Preserve all source records.", UpdatedAt: "2026-12-19T12:00:00Z"}
	draft := plan.Draft{
		Objective:  "Import the source",
		Acceptance: []plan.Criterion{{ID: "AC-01", Text: "Preserve IDs", IssueText: "Preserve all source records.", State: plan.CriterionNotVerified, TaskIDs: []string{"T-01"}}},
		Tasks:      []plan.Task{{ID: "T-01", Title: "Import", State: plan.TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
	payload, err := plan.BuildPayload(issue, draft, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	body, err := plan.Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &commandPlanStore{issue: issue, comments: []plan.GitHubComment{{ID: 47, Body: body, Author: "RobWin", URL: "https://github.com/robotelos/robotelos/issues/794#issuecomment-47"}}}, payload
}

func TestPlanSnapshotCreatesIgnoredLocalCacheWithoutRemoteMutation(t *testing.T) {
	root := t.TempDir()
	store, payload := offlineCommandFixture(t)
	clock := func() time.Time { return time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC) }
	command := newPlanSnapshotCommandWithStore(&root, func() plan.Store { return store }, clock)
	command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794"})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	path, err := plan.DefaultOfflineCachePath(root, payload.Repository, payload.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := plan.ReadOfflineCache(root, path)
	if err != nil {
		t.Fatal(err)
	}
	if cache.BaseRevision != payload.Revision || cache.CanonicalCommentID != store.comments[0].ID || store.createCount != 0 || store.editCount != 0 || !strings.Contains(output.String(), "GitHub plan was not changed") {
		t.Fatalf("snapshot cache=%+v writes create=%d edit=%d output=%q", cache, store.createCount, store.editCount, output.String())
	}
}

func TestPlanReconcilePreviewRejectsReplacementCanonicalComment(t *testing.T) {
	root := t.TempDir()
	store, payload := offlineCommandFixture(t)
	cache, err := plan.NewOfflineCache(payload, time.Now(), store.comments[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	cache, err = plan.QueueOfflineOperation(cache, plan.Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-01", State: plan.TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cachePath, err := plan.DefaultOfflineCachePath(root, payload.Repository, payload.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	store.comments[0].ID++
	command := newPlanReconcileCommandWithStore(&root, func() plan.Store { return store }, time.Now)
	command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794", "--cache", cachePath})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "comment identity changed") || store.editCount != 0 {
		t.Fatalf("preview accepted a replacement canonical comment: edits=%d err=%v", store.editCount, err)
	}
}

func TestPlanSnapshotRefusesToReplaceExistingOfflineWork(t *testing.T) {
	root := t.TempDir()
	store, payload := offlineCommandFixture(t)
	cache, err := plan.NewOfflineCache(payload, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cache, err = plan.QueueOfflineOperation(cache, plan.Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-01", State: plan.TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	path, err := plan.DefaultOfflineCachePath(root, payload.Repository, payload.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteOfflineCache(root, path, cache); err != nil {
		t.Fatal(err)
	}
	command := newPlanSnapshotCommandWithStore(&root, func() plan.Store { return store }, time.Now)
	command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794"})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "will not overwrite local work") {
		t.Fatalf("snapshot overwrite error = %v", err)
	}
	after, err := plan.ReadOfflineCache(root, path)
	if err != nil || len(after.Operations) != 1 || store.createCount != 0 || store.editCount != 0 {
		t.Fatalf("snapshot lost offline work: cache=%+v err=%v writes=%d/%d", after, err, store.createCount, store.editCount)
	}
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("snapshot left cache lock behind: %v", err)
	}
}

func TestPlanOfflineApplyQueuesLocallyAndDryRunReconcileDoesNotWrite(t *testing.T) {
	root := t.TempDir()
	store, payload := offlineCommandFixture(t)
	cache, err := plan.NewOfflineCache(payload, time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cachePath, err := plan.DefaultOfflineCachePath(root, payload.Repository, payload.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	operation := `{"operationId":"offline-start","kind":"task.state","targetId":"T-01","state":"in_progress"}`
	queue := newPlanOfflineApplyCommand(&root)
	queue.SetArgs([]string{"--cache", cachePath, "--input", "-"})
	queue.SetIn(strings.NewReader(operation))
	if err := queue.Execute(); err != nil {
		t.Fatal(err)
	}
	queued, err := plan.ReadOfflineCache(root, cachePath)
	if err != nil || len(queued.Operations) != 1 {
		t.Fatalf("queued cache = %+v, %v", queued, err)
	}

	command := newPlanReconcileCommandWithStore(&root, func() plan.Store { return store }, time.Now)
	command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794", "--cache", cachePath})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if store.editCount != 0 || !strings.Contains(output.String(), `"status": "replayable"`) || !strings.Contains(output.String(), `"applyRequested": false`) {
		t.Fatalf("dry-run wrote remotely or omitted preview: edits=%d output=%s", store.editCount, output.String())
	}
}

func TestPlanReconcileApplyRequestIsNotReportedAsAnAppliedWriteOnConflict(t *testing.T) {
	root := t.TempDir()
	store, payload := offlineCommandFixture(t)
	cache, err := plan.NewOfflineCache(payload, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cache, err = plan.QueueOfflineOperation(cache, plan.Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-01", State: plan.TaskInProgress}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cachePath, err := plan.DefaultOfflineCachePath(root, payload.Repository, payload.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	changed := payload
	changed.Tasks = append([]plan.Task(nil), payload.Tasks...)
	changed.Tasks[0].State = plan.TaskBlocked
	changed.Tasks[0].Blockers = []string{"another writer changed this task"}
	changed.Revision++
	changed.UpdatedAt = "2026-12-19T13:02:00Z"
	body, err := plan.Render(changed)
	if err != nil {
		t.Fatal(err)
	}
	store.comments[0].Body = body
	command := newPlanReconcileCommandWithStore(&root, func() plan.Store { return store }, time.Now)
	command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794", "--cache", cachePath, "--apply"})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if store.editCount != 0 || !strings.Contains(output.String(), `"applyRequested": true`) || !strings.Contains(output.String(), `"complete": false`) || !strings.Contains(output.String(), `"status": "conflict"`) || strings.Contains(output.String(), `"applied": true`) {
		t.Fatalf("no-write conflict was misreported as an applied mutation: edits=%d output=%s", store.editCount, output.String())
	}
}

type blockingPlanReader struct {
	entered chan struct{}
	release chan struct{}
	data    []byte
	done    bool
	offset  int
}

func (r *blockingPlanReader) Read(buffer []byte) (int, error) {
	if !r.done {
		close(r.entered)
		<-r.release
		r.done = true
	}
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(buffer, r.data[r.offset:])
	r.offset += n
	return n, nil
}

func TestPlanOfflineApplyReadsInputBeforeTakingCacheLock(t *testing.T) {
	root := t.TempDir()
	_, payload := offlineCommandFixture(t)
	cache, err := plan.NewOfflineCache(payload, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cachePath, err := plan.DefaultOfflineCachePath(root, payload.Repository, payload.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	reader := &blockingPlanReader{entered: make(chan struct{}), release: make(chan struct{}), data: []byte(`{"operationId":"offline-start","kind":"task.state","targetId":"T-01","state":"in_progress"}`)}
	command := newPlanOfflineApplyCommand(&root)
	command.SetArgs([]string{"--cache", cachePath, "--input", "-"})
	command.SetIn(reader)
	finished := make(chan error, 1)
	go func() { finished <- command.Execute() }()
	<-reader.entered
	release, err := plan.LockOfflineCache(root, cachePath)
	if err != nil {
		close(reader.release)
		t.Fatalf("stdin wait held cache lock: %v", err)
	}
	release()
	close(reader.release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}

func TestPlanReconcileAppliesSafeOperationAndPersistsCacheAfterReadback(t *testing.T) {
	root := t.TempDir()
	store, payload := offlineCommandFixture(t)
	cache, err := plan.NewOfflineCache(payload, time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cache, err = plan.QueueOfflineOperation(cache, plan.Mutation{OperationID: "offline-start", Kind: "task.state", TargetID: "T-01", State: plan.TaskInProgress}, time.Date(2026, 12, 19, 13, 1, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	cachePath, err := plan.DefaultOfflineCachePath(root, payload.Repository, payload.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.WriteOfflineCache(root, cachePath, cache); err != nil {
		t.Fatal(err)
	}
	command := newPlanReconcileCommandWithStore(&root, func() plan.Store { return store }, time.Now)
	command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794", "--cache", cachePath, "--apply"})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	updated, err := plan.ParseComment(store.comments[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	local, err := plan.ReadOfflineCache(root, cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 || updated.Tasks[0].State != plan.TaskInProgress || len(local.Operations) != 0 || local.BaseDigest == cache.BaseDigest || store.editCount != 1 {
		t.Fatalf("online=%+v local=%+v edits=%d output=%s", updated, local, store.editCount, output.String())
	}
	if !strings.Contains(output.String(), `"status": "applied"`) || !strings.Contains(output.String(), `"complete": true`) {
		t.Fatalf("apply output = %s", output.String())
	}
}

func TestPlanNextReportsReadyTaskAndOpenAcceptanceAsJSONWithoutWrites(t *testing.T) {
	store, payload := offlineCommandFixture(t)
	store.comments[0].Author = "another-writer"
	command := newPlanNextCommandWithStore(func() plan.Store { return store })
	command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794", "--json"})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"readyTasks"`) || !strings.Contains(output.String(), `"id": "T-01"`) || !strings.Contains(output.String(), `"remainingAcceptance": [`) || store.editCount != 0 || store.createCount != 0 {
		t.Fatalf("next output omitted ready work or mutated GitHub: writes=%d/%d output=%s", store.createCount, store.editCount, output.String())
	}
}

func TestPlanNextRequireReadyUsesCompletedWorkAndCurrentEvidence(t *testing.T) {
	store, payload := offlineCommandFixture(t)
	run := func(wantReady bool) {
		t.Helper()
		body, err := plan.Render(payload)
		if err != nil {
			t.Fatal(err)
		}
		store.comments[0].Body = body
		command := newPlanNextCommandWithStore(func() plan.Store { return store })
		command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794", "--json", "--require-ready"})
		var output bytes.Buffer
		command.SetOut(&output)
		err = command.Execute()
		if (err == nil) != wantReady {
			t.Fatalf("want readiness %t, got error %v", wantReady, err)
		}
		var result struct{ Ready bool }
		if err := json.Unmarshal(output.Bytes(), &result); err != nil || result.Ready != wantReady {
			t.Fatalf("unexpected readiness output: %s (%v)", output.String(), err)
		}
	}
	run(false)
	payload.Tasks[0].State, payload.Tasks[0].CompletionProof = plan.TaskDone, "Fixture verified"
	run(false)
	commit := strings.Repeat("a", 40)
	timestamp := "2026-12-19T12:00:00Z"
	payload.Checkpoint = plan.Checkpoint{Commit: commit, ObservedAt: timestamp}
	payload.Acceptance[0].Checks = []string{"verify-import"}
	payload.Acceptance[0].State = plan.CriterionPassed
	payload.Acceptance[0].EvidenceIDs = []string{"E-01"}
	payload.Evidence = []plan.Evidence{{ID: "E-01", Kind: "test", Reference: "fixture test result", Result: "passed", CheckID: "verify-import", CodeRevision: commit, AcceptanceIDs: []string{"AC-01"}, ObservedAt: timestamp}}
	run(true)
	payload.Tasks[0].State = plan.TaskInProgress
	run(false)
	if store.createCount != 0 || store.editCount != 0 {
		t.Fatal("readiness changed the canonical comment")
	}
}

func TestPlanNextSurfacesUncoveredAcceptanceThatPlanValidateRejects(t *testing.T) {
	store, payload := offlineCommandFixture(t)
	payload.Acceptance[0].TaskIDs = nil
	payload.Tasks[0].AcceptanceIDs = nil
	body, err := plan.Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	store.comments[0].Body = body
	command := newPlanNextCommandWithStore(func() plan.Store { return store })
	command.SetArgs([]string{"--repo", payload.Repository, "--issue", "794", "--json"})
	var output bytes.Buffer
	command.SetOut(&output)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"uncoveredAcceptance": [
    "AC-01"`) {
		t.Fatalf("next did not surface uncovered criterion: %s", output.String())
	}
	validate := newPlanShowCommandWithStore(true, func() plan.Store { return store })
	validate.SetArgs([]string{"--repo", payload.Repository, "--issue", "794"})
	if err := validate.Execute(); err == nil || !strings.Contains(err.Error(), "uncovered acceptance criterion AC-01") {
		t.Fatalf("validate should reject incomplete mapping: %v", err)
	}
}
