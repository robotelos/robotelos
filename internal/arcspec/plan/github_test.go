// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBoundedBufferRejectsOutputBeforeUnboundedAccumulation(t *testing.T) {
	var output boundedBuffer
	output.limit = 4
	if n, err := output.Write([]byte("123")); err != nil || n != 3 {
		t.Fatalf("first write = %d, %v", n, err)
	}
	if n, err := output.Write([]byte("456")); n != 1 || err == nil || !strings.Contains(err.Error(), "exceeds 4 bytes") {
		t.Fatalf("overflow write = %d, %v", n, err)
	}
	if output.buffer.String() != "1234" {
		t.Fatalf("bounded output retained %q", output.buffer.String())
	}
	var stderr boundedBuffer
	stderr.limit = 1
	_, err := stderr.Write([]byte("ab"))
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("stderr overflow was not rejected: %v", err)
	}
}

func TestExecGHRunnerEnforcesPerCallOutputLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX test executable")
	}
	binDir := t.TempDir()
	program := filepath.Join(binDir, "gh")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nprintf 123456789\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	output, err := (execGHRunner{}).RunBounded(context.Background(), []string{"api"}, nil, 4)
	if err == nil || len(output) != 0 || !strings.Contains(err.Error(), "exceeds 4 bytes") {
		t.Fatalf("bounded GitHub command = %q, %v", output, err)
	}
}

type queuedGHRunner struct {
	responses [][]byte
	errors    []error
	args      [][]string
	inputs    [][]byte
}

func (runner *queuedGHRunner) Run(_ context.Context, args []string, input []byte) ([]byte, error) {
	runner.args = append(runner.args, append([]string(nil), args...))
	runner.inputs = append(runner.inputs, append([]byte(nil), input...))
	index := len(runner.args) - 1
	if index < len(runner.errors) && runner.errors[index] != nil {
		return nil, runner.errors[index]
	}
	if index >= len(runner.responses) {
		return nil, context.Canceled
	}
	return runner.responses[index], nil
}

func TestGHStoreReadsIssueCommentsAndAuthenticatedUser(t *testing.T) {
	runner := &queuedGHRunner{responses: [][]byte{
		[]byte(`{"login":"reviewer"}`),
		[]byte(`{"number":794,"title":"Epic","body":"scope","html_url":"https://github.com/robotelos/robotelos/issues/794","state":"open","updated_at":"2026-12-19T12:00:00Z"}`),
		[]byte(`[{"id":91,"body":"managed","html_url":"https://github.com/robotelos/robotelos/issues/794#issuecomment-91","user":{"login":"reviewer"}}] [{"id":92,"body":"human","html_url":"https://github.com/robotelos/robotelos/issues/794#issuecomment-92","user":{"login":"another"}}]`),
	}}
	store := GHStore{Runner: runner}
	user, err := store.AuthenticatedUser(context.Background())
	if err != nil || user != "reviewer" {
		t.Fatalf("authenticated user = %q, %v", user, err)
	}
	issue, err := store.GetIssue(context.Background(), "robotelos/robotelos", 794)
	if err != nil || issue.Repository != "robotelos/robotelos" || issue.Body != "scope" || issue.State != "OPEN" || issue.URL == "" || issue.UpdatedAt == "" {
		t.Fatalf("issue = %+v, %v", issue, err)
	}
	if got := strings.Join(runner.args[1], " "); got != "api repos/robotelos/robotelos/issues/794" {
		t.Fatalf("issue was not read through the REST API: %s", got)
	}
	comments, err := store.ListIssueComments(context.Background(), "robotelos/robotelos", 794)
	if err != nil || len(comments) != 2 || comments[0].Author != "reviewer" {
		t.Fatalf("comments = %+v, %v", comments, err)
	}
	if !strings.Contains(strings.Join(runner.args[2], " "), "--paginate") || strings.Contains(strings.Join(runner.args[2], " "), "--slurp") {
		t.Fatalf("comment list did not request pagination: %v", runner.args[2])
	}
}

func TestGHStoreWritesOnlyExplicitCommentPayload(t *testing.T) {
	runner := &queuedGHRunner{responses: [][]byte{[]byte(`{"id":99,"body":"safe","html_url":"https://github.com/robotelos/robotelos/issues/794#issuecomment-99","user":{"login":"reviewer"}}`)}}
	store := GHStore{Runner: runner}
	comment, err := store.CreateIssueComment(context.Background(), "robotelos/robotelos", 794, "safe")
	if err != nil || comment.ID != 99 || comment.Body != "safe" {
		t.Fatalf("created comment = %+v, %v", comment, err)
	}
	if strings.Contains(strings.Join(runner.args[0], " "), "shell") || runner.args[0][0] != "api" || runner.args[0][1] != "-X" || runner.args[0][2] != "POST" {
		t.Fatalf("unexpected gh API command: %v", runner.args[0])
	}
	var payload map[string]string
	if err := json.Unmarshal(runner.inputs[0], &payload); err != nil || payload["body"] != "safe" {
		t.Fatalf("comment request input = %q, %v", runner.inputs[0], err)
	}
}

func TestGHStoreRejectsUnsafeRepositoryAndIssueMismatch(t *testing.T) {
	store := GHStore{Runner: &queuedGHRunner{}}
	for _, repository := range []string{"owner/../other", "../repo", "owner/.."} {
		if _, err := store.GetIssue(context.Background(), repository, 1); err == nil {
			t.Fatalf("unsafe repository path %q was accepted", repository)
		}
	}
	if _, err := store.ListIssueComments(context.Background(), "owner/repo", 0); err == nil {
		t.Fatal("nonpositive issue number was accepted")
	}
	runner := &queuedGHRunner{responses: [][]byte{[]byte(`{"number":2,"body":""}`)}}
	store = GHStore{Runner: runner}
	if _, err := store.GetIssue(context.Background(), "owner/repo", 1); err == nil || !strings.Contains(err.Error(), "returned issue 2") {
		t.Fatalf("issue mismatch error = %v", err)
	}
}

func TestDecodeCommentIgnoresOnlyTheCloudAttributionAfterTheManagedMarker(t *testing.T) {
	managed := MarkerBegin + "\nplan\n" + MarkerEnd + "\n"
	attribution := "\n\n---\n_Generated by [Claude Code](https://claude.ai/code)_"
	for name, test := range map[string]struct{ body, want string }{
		"unchanged":                   {managed, managed},
		"attribution":                 {managed + attribution, managed},
		"attribution with newline":    {managed + attribution + "\n", managed},
		"human text":                  {managed + "\nPlease look.\n", managed + "\nPlease look.\n"},
		"human text and attribution":  {managed + "\nPlease look.\n" + attribution, managed + "\nPlease look.\n" + attribution},
		"attribution in a human post": {"Hello" + attribution, "Hello" + attribution},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(map[string]any{"id": 1, "body": test.body})
			if err != nil {
				t.Fatal(err)
			}
			comment, err := decodeComment(data)
			if err != nil || comment.Body != test.want {
				t.Fatalf("body = %q, %v; want %q", comment.Body, err, test.want)
			}
		})
	}
}
