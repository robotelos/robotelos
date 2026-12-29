// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

type issueTitleStore interface {
	readIssue(context.Context, string, int) (backlogIssue, error)
	patchIssueTitle(context.Context, string, int, string) error
}

type titleUpdateRequest struct {
	root       string
	repository string
	number     int
	title      string
	expected   string
	dryRun     bool
}

type titleUpdateResult struct {
	URL          string `json:"url"`
	Number       int    `json:"number"`
	BeforeTitle  string `json:"beforeTitle"`
	Title        string `json:"title"`
	Status       string `json:"status"`
	WriteBlocker string `json:"writeBlocker,omitempty"`
}

func newIssueUpdateCommandWithStore(rootDir *string, newStore func() issueTitleStore) *cobra.Command {
	var request titleUpdateRequest
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Preview or update a GitHub issue title with an expected prior value",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			request.root = *rootDir
			ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
			defer cancel()
			result, err := updateIssueTitle(ctx, newStore(), request)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&request.repository, "repo", "", "GitHub repository in owner/name form")
	cmd.Flags().IntVar(&request.number, "issue", 0, "existing GitHub issue number")
	cmd.Flags().StringVar(&request.title, "title", "", "new title")
	cmd.Flags().StringVar(&request.expected, "expect-title", "", "exact prior title required for a write")
	cmd.Flags().BoolVar(&request.dryRun, "dry-run", false, "show the current and proposed title without writing")
	return cmd
}

func updateIssueTitle(ctx context.Context, store issueTitleStore, request titleUpdateRequest) (titleUpdateResult, error) {
	request.title = strings.TrimSpace(request.title)
	if !validBacklogRepository(request.repository) || request.number < 1 {
		return titleUpdateResult{}, errors.New("--repo and a positive --issue are required")
	}
	if !utf8.ValidString(request.title) || request.title == "" || utf8.RuneCountInString(request.title) > 256 || strings.IndexFunc(request.title, unicode.IsControl) >= 0 {
		return titleUpdateResult{}, errors.New("--title requires 1 to 256 valid UTF-8 characters without control characters")
	}
	if !request.dryRun && request.expected == "" {
		return titleUpdateResult{}, errors.New("--expect-title is required for a write")
	}
	before, err := readUpdateTarget(ctx, store, request)
	if err != nil {
		return titleUpdateResult{}, err
	}
	result := titleUpdateResult{URL: before.URL, Number: before.Number, BeforeTitle: before.Title, Title: request.title}
	if !request.dryRun && before.Title == request.title {
		result.Status = "unchanged"
		return result, nil
	}
	if !request.dryRun && before.Title != request.expected {
		return titleUpdateResult{}, errors.New("current issue title differs from --expect-title; preview again")
	}
	beforeMarker, err := existingIssueCreationMarker(before.Body)
	if err != nil {
		return titleUpdateResult{}, err
	}
	if beforeMarker != "" {
		identity := issueRequestMarkerLinePattern.FindStringSubmatch(beforeMarker)
		if receiptErr := checkCompletedIssueCreation(request.root, request.repository, before, identity[1], identity[2]); receiptErr != nil {
			result.WriteBlocker = receiptErr.Error()
		}
	}
	if request.dryRun {
		result.Status = "preview"
		return result, nil
	}
	if result.WriteBlocker != "" {
		return titleUpdateResult{}, errors.New(result.WriteBlocker)
	}
	latest, err := readUpdateTarget(ctx, store, request)
	if err != nil {
		return titleUpdateResult{}, err
	}
	latestMarker, err := existingIssueCreationMarker(latest.Body)
	if err != nil {
		return titleUpdateResult{}, err
	}
	if latest.ID != before.ID || latest.Title != before.Title || latestMarker != beforeMarker {
		return titleUpdateResult{}, errors.New("issue identity, title or create marker changed before update; preview again")
	}
	patchErr := store.patchIssueTitle(ctx, request.repository, request.number, request.title)
	after, readErr := readUpdateTarget(ctx, store, request)
	if readErr != nil || after.ID != before.ID || after.Title != request.title {
		return titleUpdateResult{}, errors.Join(errors.New("title update was not verified; preview the current issue before retrying"), patchErr, readErr)
	}
	result.Status = "updated"
	if patchErr != nil {
		result.Status = "recovered"
	}
	return result, nil
}

func readUpdateTarget(ctx context.Context, store issueTitleStore, request titleUpdateRequest) (backlogIssue, error) {
	issue, err := store.readIssue(ctx, request.repository, request.number)
	if err != nil {
		return backlogIssue{}, err
	}
	if !matchesIssueIdentity(issue, request.repository, request.number) {
		return backlogIssue{}, errors.New("GitHub response did not identify the requested issue")
	}
	return issue, nil
}

func matchesIssueIdentity(issue backlogIssue, repository string, number int) bool {
	expectedURL := "https://github.com/" + repository + "/issues/" + strconv.Itoa(number)
	return number > 0 && issue.ID > 0 && issue.Number == number &&
		issue.PullRequest == nil && strings.EqualFold(issue.URL, expectedURL)
}

func (store ghBacklogIssueStore) readIssue(ctx context.Context, repository string, number int) (backlogIssue, error) {
	data, err := store.runBounded(ctx, []string{"api", "--hostname", "github.com", issueEndpoint(repository, number)}, nil, issueSearchMaxResponseBytes)
	if err != nil {
		return backlogIssue{}, fmt.Errorf("read GitHub issue: %w", err)
	}
	var issue backlogIssue
	if err := json.Unmarshal(data, &issue); err != nil {
		return backlogIssue{}, fmt.Errorf("decode GitHub issue response: %w", err)
	}
	issue.Body = plan.TrimIssueAttribution(issue.Body)
	return issue, nil
}

func (store ghBacklogIssueStore) patchIssueTitle(ctx context.Context, repository string, number int, title string) error {
	input, err := json.Marshal(map[string]string{"title": title})
	if err != nil {
		return fmt.Errorf("encode GitHub issue title: %w", err)
	}
	_, err = store.runBounded(ctx, []string{"api", "--hostname", "github.com", "-X", "PATCH", issueEndpoint(repository, number), "--input", "-"}, input, issueSearchMaxResponseBytes)
	if err != nil {
		return fmt.Errorf("patch GitHub issue title: %w", err)
	}
	return nil
}

func issueEndpoint(repository string, number int) string {
	return "repos/" + repository + "/issues/" + strconv.Itoa(number)
}
