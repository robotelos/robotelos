// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var planIssuePattern = regexp.MustCompile(`^(?:([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#|#)?([1-9]\d*)$`)

// acceptIssueArgument lets every plan command below parent name its issue as owner/name#number instead of
// --repo and --issue. Commands in readOnly may omit the repository; it then comes from the origin remote.
// A write always needs the repository, so that it cannot reach another one by accident.
func acceptIssueArgument(parent *cobra.Command, rootDir *string, readOnly map[string]bool) {
	for _, command := range parent.Commands() {
		acceptIssueArgument(command, rootDir, readOnly)
		if command.Flags().Lookup("repo") == nil || command.Flags().Lookup("issue") == nil {
			continue
		}
		reads := readOnly[command.Name()]
		command.Use += " [owner/name#number]"
		command.Args = cobra.MaximumNArgs(1)
		command.PreRunE = func(cmd *cobra.Command, args []string) error {
			return resolvePlanIssue(cmd, args, func(ctx context.Context) (string, error) {
				if !reads {
					return "", errors.New("a command that writes needs the repository: use owner/name#number, or --repo and --issue")
				}
				return originRepository(ctx, *rootDir)
			})
		}
	}
}

func resolvePlanIssue(cmd *cobra.Command, args []string, defaultRepository func(context.Context) (string, error)) error {
	flags := cmd.Flags()
	if len(args) == 1 {
		match := planIssuePattern.FindStringSubmatch(args[0])
		if match == nil {
			return fmt.Errorf("issue %q must have the form owner/name#number or number", args[0])
		}
		if flags.Changed("issue") || (match[1] != "" && flags.Changed("repo")) {
			return errors.New("name the issue once: either as an argument or with --repo and --issue")
		}
		if match[1] != "" {
			if err := flags.Set("repo", match[1]); err != nil {
				return fmt.Errorf("set repository: %w", err)
			}
		}
		if err := flags.Set("issue", match[2]); err != nil {
			return fmt.Errorf("set issue number: %w", err)
		}
	}
	number, err := strconv.Atoi(flags.Lookup("issue").Value.String())
	if err != nil || number < 1 {
		return errors.New("an issue is required: use owner/name#number, or --repo and --issue")
	}
	if strings.TrimSpace(flags.Lookup("repo").Value.String()) != "" {
		return nil
	}
	repository, err := defaultRepository(cmd.Context())
	if err != nil {
		return err
	}
	if err := flags.Set("repo", repository); err != nil {
		return fmt.Errorf("set repository: %w", err)
	}
	return nil
}

func originRepository(ctx context.Context, rootDir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "git", "-C", rootDir, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", errors.New("the repository is unknown because the checkout has no origin remote: use owner/name#number, or --repo and --issue")
	}
	repository, ok := githubRepository(strings.TrimSpace(string(output)))
	if !ok {
		// The remote can hold a credential, so the message does not repeat it.
		return "", errors.New("the origin remote is not a github.com repository: use owner/name#number, or --repo and --issue")
	}
	return repository, nil
}

var githubRemotePattern = regexp.MustCompile(`^(?:https://(?:[^/@]*@)?github\.com/|ssh://git@github\.com/|git@github\.com:)([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

func githubRepository(remote string) (string, bool) {
	match := githubRemotePattern.FindStringSubmatch(remote)
	if match == nil {
		return "", false
	}
	return match[1], true
}
