// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/robotelos/robotelos/internal/arcspec"
	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

const issueRequestMarkerPrefix = "<!-- robotelos-arc:create:v1:"
const issueSearchPageSize = 100
const issueSearchMaxPages = 25
const issueSearchMaxResponseBytes = 8 << 20

var issueRequestIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
var backlogRepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,38})/[A-Za-z0-9](?:[A-Za-z0-9_.-]{0,99})$`)

type backlogIssue struct {
	ID     int64  `json:"id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	URL    string `json:"html_url"`
	State  string `json:"state,omitempty"`
}

type backlogIssueStore interface {
	FindByRequestID(context.Context, string, string) ([]backlogIssue, error)
	Create(context.Context, string, string, string) (backlogIssue, error)
	EnsureParentLink(context.Context, string, int, int64) error
}

type issueCreateInput struct {
	Repository  string
	RequestID   string
	ParentIssue int
	Draft       arcspec.IssueDraft
}

type issueCreateResult struct {
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	Number       int    `json:"number"`
	URL          string `json:"url"`
	RequestID    string `json:"requestId"`
	Created      bool   `json:"created"`
	Recovered    bool   `json:"recovered"`
	ParentIssue  int    `json:"parentIssue,omitempty"`
	ParentLinked bool   `json:"parentLinked"`
	LinkError    string `json:"linkError,omitempty"`
}

// createBacklogIssue performs an explicit, request-ID-bound issue create. A
// retry first searches the entire repository for the embedded marker. If the
// create response is ambiguous and no marker is visible, it fails closed and
// does not issue another create request.
func createBacklogIssue(ctx context.Context, store backlogIssueStore, input issueCreateInput) (issueCreateResult, error) {
	if store == nil {
		return issueCreateResult{}, fmt.Errorf("GitHub issue store is required")
	}
	if !validBacklogRepository(input.Repository) {
		return issueCreateResult{}, fmt.Errorf("repository must use owner/name form")
	}
	if !issueRequestIDPattern.MatchString(input.RequestID) {
		return issueCreateResult{}, fmt.Errorf("request ID must contain 1-63 lowercase letters, digits, dots, underscores or hyphens")
	}
	if strings.TrimSpace(input.Draft.Title) == "" || input.Draft.Body == "" {
		return issueCreateResult{}, fmt.Errorf("validated issue title and body are required")
	}
	if input.ParentIssue < 0 {
		return issueCreateResult{}, fmt.Errorf("parent issue must be positive when supplied")
	}
	marker := issueRequestMarker(input)
	body := strings.TrimRight(input.Draft.Body, "\n") + "\n\n" + marker
	existing, err := store.FindByRequestID(ctx, input.Repository, input.RequestID)
	if err != nil {
		return issueCreateResult{}, fmt.Errorf("look up issue request %q before create: %w", input.RequestID, err)
	}
	if len(existing) > 1 {
		return issueCreateResult{}, fmt.Errorf("request ID %q matches %d issues; refusing to choose or create another", input.RequestID, len(existing))
	}
	created, recovered := false, false
	var issue backlogIssue
	if len(existing) == 1 {
		issue = existing[0]
		if issue.Title != input.Draft.Title || issue.Body != body {
			return issueCreateResult{}, fmt.Errorf("request ID %q already exists with different content", input.RequestID)
		}
		recovered = true
	} else {
		issue, err = store.Create(ctx, input.Repository, input.Draft.Title, body)
		if err != nil {
			matches, lookupErr := store.FindByRequestID(ctx, input.Repository, input.RequestID)
			switch {
			case lookupErr != nil:
				return issueCreateResult{}, fmt.Errorf("issue creation outcome is unknown for request %q; follow-up lookup failed (%v): %w", input.RequestID, lookupErr, err)
			case len(matches) > 1:
				return issueCreateResult{}, fmt.Errorf("issue creation outcome is ambiguous: request %q matches %d issues; refusing another create", input.RequestID, len(matches))
			case len(matches) == 1:
				issue = matches[0]
				if issue.Title != input.Draft.Title || issue.Body != body {
					return issueCreateResult{}, fmt.Errorf("issue creation outcome is ambiguous: request %q found an issue with different content", input.RequestID)
				}
				recovered = true
			default:
				return issueCreateResult{}, fmt.Errorf("issue creation outcome is unknown for request %q; no blind retry was attempted: %w", input.RequestID, err)
			}
		} else {
			created = true
		}
	}
	if issue.Number < 1 || issue.ID < 1 || strings.TrimSpace(issue.URL) == "" {
		return issueCreateResult{}, fmt.Errorf("GitHub returned an incomplete issue identity for request %q", input.RequestID)
	}
	if issue.Title != input.Draft.Title || issue.Body != body {
		return issueCreateResult{}, fmt.Errorf("issue request %q resolved to a different title or body", input.RequestID)
	}
	result := issueCreateResult{Kind: input.Draft.Kind, Title: issue.Title, Number: issue.Number, URL: issue.URL, RequestID: input.RequestID, Created: created, Recovered: recovered, ParentIssue: input.ParentIssue}
	if input.ParentIssue == 0 {
		result.ParentLinked = true
		return result, nil
	}
	if err := store.EnsureParentLink(ctx, input.Repository, input.ParentIssue, issue.ID); err != nil {
		result.LinkError = err.Error()
		return result, nil
	}
	result.ParentLinked = true
	return result, nil
}

func validateParentIssueSelection(nativeParent int, traceParent *int) error {
	if nativeParent > 0 && traceParent != nil {
		return fmt.Errorf("select one parent representation: use --parent-issue for a GitHub sub-issue link or trace.parentIssue as metadata, not both")
	}
	return nil
}

func issueRequestMarker(input issueCreateInput) string {
	canonical, _ := json.Marshal(struct {
		Repository string `json:"repository"`
		RequestID  string `json:"requestId"`
		Parent     int    `json:"parentIssue"`
		Kind       string `json:"kind"`
		Title      string `json:"title"`
		Body       string `json:"body"`
	}{input.Repository, input.RequestID, input.ParentIssue, input.Draft.Kind, input.Draft.Title, input.Draft.Body})
	digest := sha256.Sum256(canonical)
	return issueRequestMarkerPrefix + input.RequestID + " sha256=" + hex.EncodeToString(digest[:]) + " -->"
}

type ghBacklogIssueStore struct {
	runner plan.GHRunner
}

func newGHBacklogIssueStore() ghBacklogIssueStore {
	return ghBacklogIssueStore{runner: plan.NewGHStore().Runner}
}

func (store ghBacklogIssueStore) run(ctx context.Context, args []string, input []byte) ([]byte, error) {
	runner := store.runner
	if runner == nil {
		runner = plan.NewGHStore().Runner
	}
	return runner.Run(ctx, args, input)
}

func (store ghBacklogIssueStore) FindByRequestID(ctx context.Context, repository, requestID string) ([]backlogIssue, error) {
	if !validBacklogRepository(repository) || !issueRequestIDPattern.MatchString(requestID) {
		return nil, fmt.Errorf("invalid repository or request ID")
	}
	needle := issueRequestMarkerPrefix + requestID + " "
	var matches []backlogIssue
	for page := 1; page <= issueSearchMaxPages+1; page++ {
		issues, err := store.listIssuePage(ctx, repository, "issues?state=all", page)
		if err != nil {
			return nil, fmt.Errorf("list repository issues page %d: %w", page, err)
		}
		if page > issueSearchMaxPages && len(issues) > 0 {
			return nil, fmt.Errorf("repository has more than %d issues; request lookup fails closed at the configured scan limit", issueSearchMaxPages*issueSearchPageSize)
		}
		for _, issue := range issues {
			if strings.Contains(issue.Body, needle) {
				matches = append(matches, issue)
			}
		}
		if len(issues) < issueSearchPageSize {
			return matches, nil
		}
	}
	return nil, fmt.Errorf("repository issue scan exceeded its configured page limit")
}

func (store ghBacklogIssueStore) Create(ctx context.Context, repository, title, body string) (backlogIssue, error) {
	if !validBacklogRepository(repository) || strings.TrimSpace(title) == "" || body == "" {
		return backlogIssue{}, fmt.Errorf("invalid issue create request")
	}
	input, err := json.Marshal(map[string]string{"title": title, "body": body})
	if err != nil {
		return backlogIssue{}, err
	}
	output, err := store.run(ctx, []string{"api", "-X", "POST", "repos/" + repository + "/issues", "--input", "-"}, input)
	if err != nil {
		return backlogIssue{}, err
	}
	var issue backlogIssue
	if err := json.Unmarshal(output, &issue); err != nil {
		return backlogIssue{}, fmt.Errorf("decode created issue: %w", err)
	}
	return issue, nil
}

func (store ghBacklogIssueStore) EnsureParentLink(ctx context.Context, repository string, parentNumber int, childID int64) error {
	if !validBacklogRepository(repository) || parentNumber < 1 || childID < 1 {
		return fmt.Errorf("invalid parent link request")
	}
	for page := 1; page <= issueSearchMaxPages+1; page++ {
		issues, err := store.listIssuePage(ctx, repository, "issues/"+fmt.Sprint(parentNumber)+"/sub_issues", page)
		if err != nil {
			return fmt.Errorf("list parent issue sub-issues page %d: %w", page, err)
		}
		for _, issue := range issues {
			if issue.ID == childID {
				return nil
			}
		}
		if len(issues) < issueSearchPageSize {
			break
		}
		if page == issueSearchMaxPages {
			return fmt.Errorf("parent has more than %d sub-issues; link lookup fails closed at the configured scan limit", issueSearchMaxPages*issueSearchPageSize)
		}
	}
	request, err := json.Marshal(struct {
		SubIssueID int64 `json:"sub_issue_id"`
	}{childID})
	if err != nil {
		return err
	}
	if _, err := store.run(ctx, []string{"api", "-X", "POST", "repos/" + repository + "/issues/" + fmt.Sprint(parentNumber) + "/sub_issues", "--input", "-"}, request); err != nil {
		return fmt.Errorf("link child issue to parent: %w", err)
	}
	return nil
}

func (store ghBacklogIssueStore) listIssuePage(ctx context.Context, repository, resource string, page int) ([]backlogIssue, error) {
	if page < 1 || page > issueSearchMaxPages+1 {
		return nil, fmt.Errorf("issue page is outside the configured scan limit")
	}
	endpoint := fmt.Sprintf("repos/%s/%s&per_page=%d&page=%d", repository, resource, issueSearchPageSize, page)
	if !strings.Contains(resource, "?") {
		endpoint = fmt.Sprintf("repos/%s/%s?per_page=%d&page=%d", repository, resource, issueSearchPageSize, page)
	}
	output, err := store.run(ctx, []string{"api", endpoint}, nil)
	if err != nil {
		return nil, err
	}
	if len(output) > issueSearchMaxResponseBytes {
		return nil, fmt.Errorf("issue page response exceeds %d bytes", issueSearchMaxResponseBytes)
	}
	var issues []backlogIssue
	if err := json.Unmarshal(output, &issues); err != nil {
		return nil, err
	}
	for _, issue := range issues {
		if issue.ID < 1 || issue.Number < 1 {
			return nil, fmt.Errorf("issue page contains a record without a stable identity")
		}
	}
	return issues, nil
}

func validBacklogRepository(repository string) bool {
	return backlogRepositoryPattern.MatchString(repository)
}
