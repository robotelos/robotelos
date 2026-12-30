// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func planTargetCommand(t *testing.T, name, origin string) (*cobra.Command, *string, *int) {
	t.Helper()
	root := t.TempDir()
	if origin != "" {
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", origin}} {
			if output, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, output)
			}
		}
	}
	var repository string
	var issue int
	parent := &cobra.Command{Use: "plan", SilenceUsage: true, SilenceErrors: true}
	child := &cobra.Command{Use: name, RunE: func(*cobra.Command, []string) error { return nil }}
	child.Flags().StringVar(&repository, "repo", "", "")
	child.Flags().IntVar(&issue, "issue", 0, "")
	parent.AddCommand(child)
	acceptIssueArgument(parent, &root, map[string]bool{"show": true})
	return parent, &repository, &issue
}

func TestPlanCommandsAcceptTheIssueAsArgument(t *testing.T) {
	const origin = "https://github.com/robotelos/robotelos.git"
	for _, test := range []struct {
		name, origin string
		args         []string
		wantError    string
	}{
		{"full reference", "", []string{"show", "robotelos/robotelos#990"}, ""},
		{"flags", "", []string{"show", "--repo", "robotelos/robotelos", "--issue", "990"}, ""},
		{"number read from origin", origin, []string{"show", "990"}, ""},
		{"hash number read from origin", origin, []string{"show", "#990"}, ""},
		{"flag number read from origin", origin, []string{"show", "--issue", "990"}, ""},
		{"number with repo flag", "", []string{"task", "990", "--repo", "robotelos/robotelos"}, ""},
		{"write with full reference", "", []string{"task", "robotelos/robotelos#990"}, ""},
		{"write without repository", origin, []string{"task", "990"}, "writes needs the repository"},
		{"no origin", "", []string{"show", "990"}, "no origin remote"},
		{"foreign origin", "https://user:secret@example.org/a/b", []string{"show", "990"}, "not a github.com repository"},
		{"named twice", "", []string{"show", "robotelos/robotelos#990", "--issue", "1"}, "name the issue once"},
		{"not an issue", "", []string{"show", "latest"}, "must have the form"},
		{"no issue", origin, []string{"show"}, "an issue is required"},
	} {
		t.Run(test.name, func(t *testing.T) {
			command, repository, issue := planTargetCommand(t, test.args[0], test.origin)
			command.SetArgs(test.args)
			err := command.Execute()
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) || strings.Contains(err.Error(), "secret") {
					t.Fatalf("error = %v, want %q", err, test.wantError)
				}
				return
			}
			if err != nil || *repository != "robotelos/robotelos" || *issue != 990 {
				t.Fatalf("target = %s#%d, err = %v", *repository, *issue, err)
			}
		})
	}
}

func TestGithubRepositoryReadsTheUsualRemoteForms(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/robotelos/robotelos":           "robotelos/robotelos",
		"https://token@github.com/robotelos/robotelos.git": "robotelos/robotelos",
		"git@github.com:robotelos/robotelos.git":           "robotelos/robotelos",
		"ssh://git@github.com/robotelos/robotelos.git":     "robotelos/robotelos",
		"https://github.com.example.org/a/b":               "",
		"https://example.org/github.com/a/b":               "",
	} {
		if got, _ := githubRepository(remote); got != want {
			t.Errorf("%s: got %q, want %q", remote, got, want)
		}
	}
}
