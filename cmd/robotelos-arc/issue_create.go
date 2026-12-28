// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/internal/arcspec"
	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

const (
	issueRequestMarkerPrefix    = "<!-- robotelos-arc:create:v1:"
	issueSearchPageSize         = 100
	issueSearchMaxPages         = 25
	issueSearchMaxResponseBytes = 8 << 20
	issueSearchMaxDuration      = 2 * time.Minute
)

var (
	issueRequestIDPattern         = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	backlogRepositoryPattern      = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,38})/[A-Za-z0-9](?:[A-Za-z0-9_.-]{0,99})$`)
	issueRequestMarkerLinePattern = regexp.MustCompile(`^<!-- robotelos-arc:create:v1:([a-z0-9][a-z0-9._-]{0,62}) sha256=([0-9a-f]{64}) -->$`)
)

type backlogIssue struct {
	ID        int64  `json:"id"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Comments  *int   `json:"comments,omitempty"`
	URL       string `json:"html_url"`
	State     string `json:"state,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Labels    []struct {
		Name string `json:"name"`
	} `json:"labels,omitempty"`
	Type *struct {
		Name string `json:"name"`
	} `json:"type,omitempty"`
	PullRequest *struct {
		URL string `json:"url"`
	} `json:"pull_request,omitempty"`
}

type backlogIssueStore interface {
	FindByRequestID(context.Context, string, string) ([]backlogIssue, error)
	ValidateParentIssue(context.Context, string, int) (backlogIssue, error)
	Create(context.Context, string, string, string) (backlogIssue, error)
	EnsureParentLink(context.Context, string, backlogIssue, backlogIssue) error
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
	ReceiptError string `json:"receiptError,omitempty"`
}

type issueCreatePreview struct {
	DryRun      bool   `json:"dryRun"`
	Repository  string `json:"repository"`
	RequestID   string `json:"requestId"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	ParentIssue int    `json:"parentIssue,omitempty"`
	Body        string `json:"body"`
}

// createBacklogIssue performs an explicit, request-ID-bound issue create. A
// retry first searches the entire repository for the embedded marker. If the
// create response is ambiguous and no marker is visible, it fails closed and
// does not issue another create request.
func createBacklogIssue(ctx context.Context, store backlogIssueStore, input issueCreateInput, ledger issueRequestLedger) (issueCreateResult, error) {
	if store == nil {
		return issueCreateResult{}, errors.New("GitHub issue store is required")
	}
	if ledger == nil {
		return issueCreateResult{}, errors.New("durable issue request receipt is required")
	}
	input.Repository = normalizeBacklogRepository(input.Repository)
	if !validBacklogRepository(input.Repository) {
		return issueCreateResult{}, errors.New("repository must use owner/name form")
	}
	if !issueRequestIDPattern.MatchString(input.RequestID) {
		return issueCreateResult{}, errors.New("request ID must contain 1-63 lowercase letters, digits, dots, underscores or hyphens")
	}
	if strings.TrimSpace(input.Draft.Title) == "" || input.Draft.Body == "" {
		return issueCreateResult{}, errors.New("validated issue title and body are required")
	}
	if input.ParentIssue < 0 {
		return issueCreateResult{}, errors.New("parent issue must be positive when supplied")
	}
	if input.Draft.Trace.Trace.ParentIssue != nil {
		return issueCreateResult{}, errors.New("trace parent must be normalized to the native parent relation before issue creation")
	}
	marker, digest := prepareIssueCreate(input)
	body := issueCreateBody(input.Draft.Body, marker)
	receipt, receiptExists, err := ledger.Load()
	if err != nil {
		return issueCreateResult{}, fmt.Errorf("read issue request receipt: %w", err)
	}
	if receiptExists && receipt.RequestDigest != digest {
		return issueCreateResult{}, fmt.Errorf("request ID %q already has a receipt for different content", input.RequestID)
	}
	if receiptExists && (receipt.Repository != input.Repository || receipt.RequestID != input.RequestID) {
		return issueCreateResult{}, errors.New("durable receipt identity does not match request")
	}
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
		if receiptExists && receipt.IssueID > 0 && (receipt.IssueID != issue.ID || receipt.IssueNumber != issue.Number) {
			return issueCreateResult{}, fmt.Errorf("request ID %q resolves to issue %d (%d), but its durable receipt records issue %d (%d)", input.RequestID, issue.Number, issue.ID, receipt.IssueNumber, receipt.IssueID)
		}
		if issue.Title != input.Draft.Title || issue.Body != body {
			return issueCreateResult{}, fmt.Errorf("request ID %q already exists with different content", input.RequestID)
		}
		recovered = true
	} else {
		if receiptExists {
			return issueCreateResult{}, fmt.Errorf("pending request receipt exists for %q but no exact remote issue is visible; create is read-only until reconciliation or explicit reset", input.RequestID)
		}
		if input.ParentIssue > 0 {
			if _, err := store.ValidateParentIssue(ctx, input.Repository, input.ParentIssue); err != nil {
				return issueCreateResult{}, fmt.Errorf("validate parent issue before child create: %w", err)
			}
		}
		if err := ledger.Save(issueRequestReceipt{SchemaVersion: 1, Repository: input.Repository, RequestID: input.RequestID, RequestDigest: digest, State: issueRequestPending}); err != nil {
			return issueCreateResult{}, fmt.Errorf("persist issue create intent before GitHub write: %w", err)
		}
		issue, err = store.Create(ctx, input.Repository, input.Draft.Title, body)
		if err != nil {
			matches, lookupErr := store.FindByRequestID(ctx, input.Repository, input.RequestID)
			switch {
			case lookupErr != nil:
				return issueCreateResult{}, fmt.Errorf("issue creation outcome is unknown for request %q; follow-up lookup failed: %w (create error: %w)", input.RequestID, lookupErr, err)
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
		result.ReceiptError = saveIssueRequestResult(ledger, input, digest, issue, issueRequestComplete, true)
		return result, nil
	}
	state, parentLinked := issueRequestCreated, false
	if receiptExists && receipt.State == issueRequestComplete {
		state, parentLinked = issueRequestComplete, true
	}
	result.ReceiptError = saveIssueRequestResult(ledger, input, digest, issue, state, parentLinked)
	if result.ReceiptError != "" {
		return result, nil
	}
	parent, err := store.ValidateParentIssue(ctx, input.Repository, input.ParentIssue)
	if err != nil {
		result.LinkError = err.Error()
		return result, nil
	}
	if err := store.EnsureParentLink(ctx, input.Repository, parent, issue); err != nil {
		result.LinkError = err.Error()
		return result, nil
	}
	result.ParentLinked = true
	result.ReceiptError = saveIssueRequestResult(ledger, input, digest, issue, issueRequestComplete, true)
	return result, nil
}

func saveIssueRequestResult(ledger issueRequestLedger, input issueCreateInput, digest string, issue backlogIssue, state string, parentLinked bool) string {
	receipt := issueRequestReceipt{SchemaVersion: 1, Repository: input.Repository, RequestID: input.RequestID, RequestDigest: digest, State: state, IssueID: issue.ID, IssueNumber: issue.Number, IssueURL: issue.URL, ParentLinked: parentLinked}
	if err := ledger.Save(receipt); err != nil {
		return fmt.Sprintf("could not persist remote outcome: %v", err)
	}
	return ""
}

func prepareIssueCreate(input issueCreateInput) (marker string, digest string) {
	input.Repository = normalizeBacklogRepository(input.Repository)
	canonical, _ := json.Marshal(struct {
		Repository string `json:"repository"`
		RequestID  string `json:"requestId"`
		Parent     int    `json:"parentIssue"`
		Kind       string `json:"kind"`
		Title      string `json:"title"`
		Body       string `json:"body"`
	}{input.Repository, input.RequestID, input.ParentIssue, input.Draft.Kind, input.Draft.Title, input.Draft.Body})
	hash := sha256.Sum256(canonical)
	digestText := hex.EncodeToString(hash[:])
	return issueRequestMarkerPrefix + input.RequestID + " sha256=" + digestText + " -->", digestText
}

func issueRequestMarker(input issueCreateInput) string {
	marker, _ := prepareIssueCreate(input)
	return marker
}

func issueCreateBody(draftBody, marker string) string {
	return strings.TrimRight(draftBody, "\n") + "\n\n" + marker
}

type ghBacklogIssueStore struct {
	runner plan.GHRunner
}

func newGHBacklogIssueStore() ghBacklogIssueStore {
	return ghBacklogIssueStore{runner: plan.NewGHStore().Runner}
}

func (store ghBacklogIssueStore) runBounded(ctx context.Context, args []string, input []byte, maxBytes int) ([]byte, error) {
	runner := store.runner
	if runner == nil {
		runner = plan.NewGHStore().Runner
	}
	if bounded, ok := runner.(plan.BoundedGHRunner); ok {
		return bounded.RunBounded(ctx, args, input, maxBytes)
	}
	return runner.Run(ctx, args, input)
}

func (store ghBacklogIssueStore) FindByRequestID(ctx context.Context, repository, requestID string) ([]backlogIssue, error) {
	ctx, cancel := context.WithTimeout(ctx, issueSearchMaxDuration)
	defer cancel()
	if !validBacklogRepository(repository) || !issueRequestIDPattern.MatchString(requestID) {
		return nil, errors.New("invalid repository or request ID")
	}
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
			if issue.PullRequest != nil {
				continue
			}
			_, found, err := findIssueRequestMarker(issue.Body, requestID)
			if err != nil {
				return nil, fmt.Errorf("issue #%d has a malformed reserved request marker: %w", issue.Number, err)
			}
			if found {
				matches = append(matches, issue)
			}
		}
		if len(issues) < issueSearchPageSize {
			return matches, nil
		}
	}
	return nil, errors.New("repository issue scan exceeded its configured page limit")
}

func (store ghBacklogIssueStore) Create(ctx context.Context, repository, title, body string) (backlogIssue, error) {
	if !validBacklogRepository(repository) || strings.TrimSpace(title) == "" || body == "" {
		return backlogIssue{}, errors.New("invalid issue create request")
	}
	input, err := json.Marshal(map[string]string{"title": title, "body": body})
	if err != nil {
		return backlogIssue{}, fmt.Errorf("encode GitHub issue create request: %w", err)
	}
	output, err := store.runBounded(ctx, []string{"api", "-X", "POST", "repos/" + repository + "/issues", "--input", "-", "--hostname", "github.com"}, input, issueSearchMaxResponseBytes)
	if err != nil {
		return backlogIssue{}, err
	}
	var issue backlogIssue
	if err := json.Unmarshal(output, &issue); err != nil {
		return backlogIssue{}, fmt.Errorf("decode created issue: %w", err)
	}
	issue.Body = plan.TrimIssueAttribution(issue.Body)
	return issue, nil
}

func (store ghBacklogIssueStore) ValidateParentIssue(ctx context.Context, repository string, parentNumber int) (backlogIssue, error) {
	if !validBacklogRepository(repository) || parentNumber < 1 {
		return backlogIssue{}, errors.New("invalid parent issue")
	}
	parent, err := store.readIssue(ctx, repository, parentNumber)
	if err != nil {
		return backlogIssue{}, fmt.Errorf("read parent issue before child create: %w", err)
	}
	if !matchesIssueIdentity(parent, repository, parentNumber) {
		return backlogIssue{}, fmt.Errorf("parent #%d is missing, invalid, or is a pull request", parentNumber)
	}
	resource := "issues/" + strconv.Itoa(parentNumber) + "/sub_issues"
	if _, err := store.listIssuePage(ctx, repository, resource, 1); err != nil {
		return backlogIssue{}, fmt.Errorf("native GitHub sub-issue capability is unavailable: %w", err)
	}
	return parent, nil
}

func (store ghBacklogIssueStore) EnsureParentLink(ctx context.Context, repository string, parent, child backlogIssue) error {
	writeCtx, cancelWrite := context.WithTimeout(ctx, issueSearchMaxDuration)
	defer cancelWrite()
	if !validBacklogRepository(repository) || !matchesIssueIdentity(parent, repository, parent.Number) ||
		!matchesIssueIdentity(child, repository, child.Number) || parent.ID == child.ID || parent.Number == child.Number {
		return errors.New("invalid parent link request")
	}
	resource := "issues/" + strconv.Itoa(parent.Number) + "/sub_issues"
	linked, err := store.hasParentLink(writeCtx, repository, resource, child.ID)
	if err != nil {
		return err
	}
	var postErr error
	if !linked {
		request, err := json.Marshal(struct {
			SubIssueID int64 `json:"sub_issue_id"`
		}{child.ID})
		if err != nil {
			return fmt.Errorf("encode GitHub sub-issue link request: %w", err)
		}
		endpoint := "repos/" + repository + "/" + resource
		_, postErr = store.runBounded(writeCtx, []string{"api", "-X", "POST", endpoint, "--input", "-", "--hostname", "github.com"}, request, issueSearchMaxResponseBytes)
	}
	cancelWrite()
	readCtx, cancelRead := context.WithTimeout(ctx, 15*time.Second)
	defer cancelRead()
	readErr := store.verifyParentLink(readCtx, repository, parent, child.Number)
	if readErr == nil {
		return nil
	}
	return errors.Join(errors.New("parent link was not verified"), postErr, readErr)
}

func (store ghBacklogIssueStore) verifyParentLink(ctx context.Context, repository string, parent backlogIssue, childNumber int) error {
	endpoint := issueEndpoint(repository, childNumber) + "/parent"
	output, err := store.runBounded(ctx, []string{"api", endpoint, "--hostname", "github.com"}, nil, issueSearchMaxResponseBytes)
	if err != nil {
		return fmt.Errorf("read native parent of issue #%d: %w", childNumber, err)
	}
	var observed backlogIssue
	if err := json.Unmarshal(output, &observed); err != nil {
		return fmt.Errorf("decode native parent of issue #%d: %w", childNumber, err)
	}
	if observed.ID != parent.ID || !matchesIssueIdentity(observed, repository, parent.Number) {
		return fmt.Errorf("native parent of issue #%d differs from requested parent #%d", childNumber, parent.Number)
	}
	return nil
}

func (store ghBacklogIssueStore) hasParentLink(ctx context.Context, repository, resource string, childID int64) (bool, error) {
	for page := 1; page <= issueSearchMaxPages; page++ {
		issues, err := store.listIssuePage(ctx, repository, resource, page)
		if err != nil {
			return false, fmt.Errorf("list parent issue sub-issues page %d: %w", page, err)
		}
		for _, issue := range issues {
			if issue.ID == childID && issue.PullRequest == nil {
				return true, nil
			}
		}
		if len(issues) < issueSearchPageSize {
			return false, nil
		}
	}
	return false, fmt.Errorf("parent may have more than %d sub-issues; link lookup fails closed at the configured scan limit", issueSearchMaxPages*issueSearchPageSize)
}

func (store ghBacklogIssueStore) listIssuePage(ctx context.Context, repository, resource string, page int) ([]backlogIssue, error) {
	if page < 1 || page > issueSearchMaxPages+1 {
		return nil, errors.New("issue page is outside the configured scan limit")
	}
	endpoint := fmt.Sprintf("repos/%s/%s&per_page=%d&page=%d", repository, resource, issueSearchPageSize, page)
	if !strings.Contains(resource, "?") {
		endpoint = fmt.Sprintf("repos/%s/%s?per_page=%d&page=%d", repository, resource, issueSearchPageSize, page)
	}
	output, err := store.runBounded(ctx, []string{"api", endpoint, "--hostname", "github.com"}, nil, issueSearchMaxResponseBytes)
	if err != nil {
		return nil, err
	}
	if len(output) > issueSearchMaxResponseBytes {
		return nil, fmt.Errorf("issue page response exceeds %d bytes", issueSearchMaxResponseBytes)
	}
	trimmed := strings.TrimSpace(string(output))
	if trimmed == "" || trimmed[0] != '[' {
		return nil, errors.New("GitHub issue page response must be a JSON array")
	}
	var issues []backlogIssue
	if err := json.Unmarshal(output, &issues); err != nil {
		return nil, fmt.Errorf("decode GitHub issue page JSON: %w", err)
	}
	for i, issue := range issues {
		if issue.ID < 1 || issue.Number < 1 {
			return nil, errors.New("issue page contains a record without a stable identity")
		}
		issues[i].Body = plan.TrimIssueAttribution(issue.Body)
	}
	return issues, nil
}

func (store ghBacklogIssueStore) ListIssuePage(ctx context.Context, repository string, page int) ([]backlogIssue, error) {
	return store.listIssuePage(ctx, repository, "issues?state=all", page)
}

func findIssueRequestMarker(body, requestID string) (string, bool, error) {
	count := 0
	digest := ""
	for line := range strings.SplitSeq(body, "\n") {
		_, remainder, found := strings.Cut(line, issueRequestMarkerPrefix)
		if !found {
			continue
		}
		fields := strings.Fields(remainder)
		if len(fields) == 0 || fields[0] != requestID {
			continue
		}
		match := issueRequestMarkerLinePattern.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if len(match) != 3 || match[1] != requestID || !isSHA256Hex(match[2]) {
			return "", false, fmt.Errorf("reserved marker for request %q is malformed", requestID)
		}
		count++
		digest = match[2]
	}
	if count > 1 {
		return "", false, fmt.Errorf("request %q has multiple reserved marker lines", requestID)
	}
	return digest, count == 1, nil
}

func validBacklogRepository(repository string) bool {
	return backlogRepositoryPattern.MatchString(repository)
}
