// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"time"

	"github.com/spf13/cobra"
)

type issueLinkStore interface {
	readIssue(context.Context, string, int) (backlogIssue, error)
	ValidateParentIssue(context.Context, string, int) (backlogIssue, error)
	EnsureParentLink(context.Context, string, backlogIssue, backlogIssue) error
}

type issueLinkResult struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	ParentIssue int    `json:"parentIssue"`
	ParentTitle string `json:"parentTitle"`
	Status      string `json:"status"`
}

func newIssueLinkCommand(newStore func() issueLinkStore) *cobra.Command {
	var repository string
	var number, parentNumber int
	var dryRun bool
	command := &cobra.Command{
		Use:   "link",
		Short: "Make an existing issue a GitHub sub-issue of a parent",
		Long:  "Make an existing issue a native GitHub sub-issue of a parent in the same repository. A repeated call changes nothing. An issue that already has another parent stays there, and the command fails.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
			defer cancel()
			result, err := linkIssue(ctx, newStore(), normalizeBacklogRepository(repository), number, parentNumber, dryRun)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "GitHub repository in owner/name form")
	command.Flags().IntVar(&number, "issue", 0, "existing issue that becomes the sub-issue")
	command.Flags().IntVar(&parentNumber, "parent-issue", 0, "existing parent issue")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "read both issues and show the link without writing")
	return command
}

func linkIssue(ctx context.Context, store issueLinkStore, repository string, number, parentNumber int, dryRun bool) (issueLinkResult, error) {
	if !validBacklogRepository(repository) || number < 1 || parentNumber < 1 || number == parentNumber {
		return issueLinkResult{}, errors.New("--repo and two different positive numbers for --issue and --parent-issue are required")
	}
	parent, err := store.ValidateParentIssue(ctx, repository, parentNumber)
	if err != nil {
		return issueLinkResult{}, err
	}
	child, err := store.readIssue(ctx, repository, number)
	if err != nil {
		return issueLinkResult{}, err
	}
	if !matchesIssueIdentity(child, repository, number) {
		return issueLinkResult{}, errors.New("GitHub response did not identify the requested issue")
	}
	result := issueLinkResult{Number: number, Title: child.Title, URL: child.URL, ParentIssue: parentNumber, ParentTitle: parent.Title, Status: "preview"}
	if dryRun {
		return result, nil
	}
	if err := store.EnsureParentLink(ctx, repository, parent, child); err != nil {
		return issueLinkResult{}, err
	}
	result.Status = "linked"
	return result, nil
}
