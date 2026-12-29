// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"strings"
	"testing"
)

const (
	linkParentJSON = `{"id":1,"number":7,"title":"Epic","html_url":"https://github.com/acme/repo/issues/7"}`
	linkChildJSON  = `{"id":2,"number":8,"title":"Feature","html_url":"https://github.com/acme/repo/issues/8"}`
)

func runIssueLink(t *testing.T, outputs []string, args ...string) (*scriptedGHRunner, string, error) {
	t.Helper()
	runner := &scriptedGHRunner{}
	for _, output := range outputs {
		runner.outputs = append(runner.outputs, []byte(output))
	}
	command := newIssueLinkCommand(func() issueLinkStore { return ghBacklogIssueStore{runner: runner} })
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&output)
	command.SetArgs(append([]string{"--repo", "acme/repo"}, args...))
	err := command.Execute()
	return runner, output.String(), err
}

func postedLinks(runner *scriptedGHRunner) int {
	posts := 0
	for _, args := range runner.args {
		if strings.Contains(strings.Join(args, " "), "-X POST") {
			posts++
		}
	}
	return posts
}

func TestIssueLinkWritesOnceAndVerifiesTheParent(t *testing.T) {
	tests := []struct {
		name    string
		outputs []string
		args    []string
		status  string
		wantErr string
		posts   int
	}{
		{"new link", []string{linkParentJSON, `[]`, linkChildJSON, `[]`, `{}`, linkParentJSON}, nil, "linked", "", 1},
		{"existing link", []string{linkParentJSON, `[]`, linkChildJSON, `[` + linkChildJSON + `]`, linkParentJSON}, nil, "linked", "", 0},
		{"preview", []string{linkParentJSON, `[]`, linkChildJSON}, []string{"--dry-run"}, "preview", "", 0},
		{"another parent", []string{
			linkParentJSON, `[]`, linkChildJSON, `[]`, `{}`,
			`{"id":3,"number":9,"html_url":"https://github.com/acme/repo/issues/9"}`,
		}, nil, "", "parent link was not verified", 1},
		{"pull request", []string{
			linkParentJSON, `[]`,
			`{"id":2,"number":8,"html_url":"https://github.com/acme/repo/pull/8","pull_request":{"url":"x"}}`,
		}, nil, "", "did not identify", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runner, output, err := runIssueLink(t, test.outputs, append([]string{"--issue", "8", "--parent-issue", "7"}, test.args...)...)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want %q", err, test.wantErr)
				}
			} else if err != nil || !strings.Contains(output, `"status": "`+test.status+`"`) {
				t.Fatalf("output = %s, error = %v", output, err)
			}
			if got := postedLinks(runner); got != test.posts {
				t.Errorf("POST requests = %d, want %d", got, test.posts)
			}
		})
	}
}

func TestIssueLinkRejectsInvalidNumbersWithoutARequest(t *testing.T) {
	for _, args := range [][]string{{"--issue", "8"}, {"--parent-issue", "7"}, {"--issue", "7", "--parent-issue", "7"}} {
		runner, _, err := runIssueLink(t, nil, args...)
		if err == nil || len(runner.args) != 0 {
			t.Errorf("%v: error = %v, requests = %v", args, err, runner.args)
		}
	}
}
