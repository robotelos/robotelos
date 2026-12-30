// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

const maxIssueUpdateDraftBytes = 1 << 20

type issueBodyUpdateStore interface {
	readIssue(context.Context, string, int) (backlogIssue, error)
	hasManagedPlan(context.Context, string, int, int) (bool, error)
	patchIssueBody(context.Context, string, int, string) error
}

type bodyUpdateRequest struct {
	repository     string
	number         int
	expectedDigest string
	proposedDigest string
	checkReceipt   func(backlogIssue, string, string) error
	dryRun         bool
}

type bodyUpdateDraft struct {
	Kind     string            `json:"kind"`
	Sections map[string]string `json:"sections"`
	Trace    json.RawMessage   `json:"trace"`
}

type bodyUpdateResult struct {
	URL          string `json:"url"`
	Number       int    `json:"number"`
	PriorDigest  string `json:"priorDigest"`
	BodyDigest   string `json:"bodyDigest"`
	Body         string `json:"body"`
	ManagedPlan  *bool  `json:"managedPlan,omitempty"`
	WriteBlocker string `json:"writeBlocker,omitempty"`
	Status       string `json:"status"`
}

func newIssueUpdateBodyCommand(rootDir *string, newStore func() issueBodyUpdateStore) *cobra.Command {
	var request bodyUpdateRequest
	var draftPath string
	command := &cobra.Command{
		Use: "update-body", Short: "Preview or apply a typed template to an issue without a managed plan", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			config, err := readIssueBodyUpdateDraft(cmd.InOrStdin(), draftPath)
			if err != nil {
				return err
			}
			model, err := loadIssueModel(cmd, filepath.Join(*rootDir, "architecture", "arc"))
			if err != nil {
				return fmt.Errorf("load architecture model: %w", err)
			}
			catalog := filepath.Join(*rootDir, "architecture", "backlog", "v1", "template-catalog.yaml")
			request.checkReceipt = func(issue backlogIssue, id, digest string) error {
				return checkCompletedIssueCreation(*rootDir, request.repository, issue, id, digest)
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), issueSearchMaxDuration)
			defer cancel()
			result, err := updateIssueBody(ctx, newStore(), request, func(title string) (string, error) {
				draft, err := arcspec.RenderIssueDraft(catalog, model, arcspec.IssueDraftInput{
					Kind: config.Kind, Title: title, Sections: config.Sections, TraceJSON: string(config.Trace),
				})
				if err != nil {
					return "", err
				}
				if draft.Trace.Trace.ParentIssue != nil {
					return "", errors.New("issue body updates cannot set the parent relationship")
				}
				return draft.Body, nil
			})
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	command.Flags().StringVar(&request.repository, "repo", "", "GitHub repository in owner/name form")
	command.Flags().IntVar(&request.number, "issue", 0, "existing GitHub issue number")
	command.Flags().StringVar(&draftPath, "draft-file", "", "JSON template input path, or - for stdin")
	command.Flags().StringVar(&request.expectedDigest, "expect-body-digest", "", "exact prior issue body digest from a dry-run")
	command.Flags().StringVar(&request.proposedDigest, "expect-proposed-digest", "", "exact proposed body digest from a dry-run")
	command.Flags().BoolVar(&request.dryRun, "dry-run", false, "show the proposed body without writing")
	return command
}

func readIssueBodyUpdateDraft(input io.Reader, path string) (bodyUpdateDraft, error) {
	switch path {
	case "":
		return bodyUpdateDraft{}, errors.New("--draft-file is required")
	case "-":
	default:
		file, err := os.Open(path)
		if err != nil {
			return bodyUpdateDraft{}, fmt.Errorf("open issue body draft: %w", err)
		}
		defer func() { _ = file.Close() }()
		input = file
	}
	data, err := io.ReadAll(io.LimitReader(input, maxIssueUpdateDraftBytes+1))
	if err != nil {
		return bodyUpdateDraft{}, fmt.Errorf("read issue body draft: %w", err)
	}
	if len(data) > maxIssueUpdateDraftBytes || !utf8.Valid(data) {
		return bodyUpdateDraft{}, errors.New("issue body draft must be valid UTF-8 no larger than 1 MiB")
	}
	var draft bodyUpdateDraft
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&draft); err != nil {
		return bodyUpdateDraft{}, fmt.Errorf("decode issue body draft: %w", err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return bodyUpdateDraft{}, errors.New("issue body draft must contain exactly one JSON object")
	}
	return draft, nil
}

func updateIssueBody(ctx context.Context, store issueBodyUpdateStore, request bodyUpdateRequest, render func(string) (string, error)) (bodyUpdateResult, error) {
	if !validBacklogRepository(request.repository) || request.number < 1 {
		return bodyUpdateResult{}, errors.New("--repo and a positive --issue are required")
	}
	if !request.dryRun && (!isSHA256Hex(request.expectedDigest) || !isSHA256Hex(request.proposedDigest)) {
		return bodyUpdateResult{}, errors.New("--expect-body-digest and --expect-proposed-digest from the dry-run are required for a write")
	}
	before, err := store.readIssue(ctx, request.repository, request.number)
	if err != nil {
		return bodyUpdateResult{}, err
	}
	if !matchesIssueIdentity(before, request.repository, request.number) {
		return bodyUpdateResult{}, errors.New("GitHub response did not identify the requested issue")
	}
	proposed, err := render(before.Title)
	if err != nil {
		return bodyUpdateResult{}, err
	}
	marker, err := existingIssueCreationMarker(before.Body)
	if err != nil {
		return bodyUpdateResult{}, err
	}
	if marker != "" {
		proposed = issueCreateBody(proposed, marker)
	}
	result := bodyUpdateResult{
		URL: before.URL, Number: before.Number, PriorDigest: exactBodyDigest(before.Body),
		BodyDigest: exactBodyDigest(proposed), Body: proposed,
	}
	if !request.dryRun && result.BodyDigest != request.proposedDigest {
		return bodyUpdateResult{}, errors.New("proposed body differs from --expect-proposed-digest; preview again")
	}
	if !request.dryRun && proposed == before.Body {
		result.Status = "unchanged"
		return result, nil
	}
	if !request.dryRun && result.PriorDigest != request.expectedDigest {
		return bodyUpdateResult{}, errors.New("current body differs from --expect-body-digest; preview again")
	}
	if before.Comments == nil || *before.Comments < 0 {
		return bodyUpdateResult{}, errors.New("GitHub issue did not report a valid comment count")
	}
	managed, err := store.hasManagedPlan(ctx, request.repository, request.number, *before.Comments)
	if err != nil {
		return bodyUpdateResult{}, err
	}
	result.ManagedPlan = &managed
	if managed {
		result.WriteBlocker = "a managed plan binds this issue body; reconcile the plan scope before editing"
	} else if marker != "" {
		identity := issueRequestMarkerLinePattern.FindStringSubmatch(marker)
		if request.checkReceipt == nil {
			return bodyUpdateResult{}, errors.New("no issue creation receipt checker configured")
		}
		if receiptErr := request.checkReceipt(before, identity[1], identity[2]); receiptErr != nil {
			result.WriteBlocker = receiptErr.Error()
		}
	}
	if request.dryRun {
		result.Status = "preview"
		return result, nil
	}
	if result.WriteBlocker != "" {
		return bodyUpdateResult{}, errors.New(result.WriteBlocker)
	}
	latest, err := store.readIssue(ctx, request.repository, request.number)
	if err != nil {
		return bodyUpdateResult{}, err
	}
	if !matchesIssueIdentity(latest, request.repository, request.number) || latest.ID != before.ID || latest.Body != before.Body || latest.Title != before.Title ||
		latest.Comments == nil || *latest.Comments != *before.Comments {
		return bodyUpdateResult{}, errors.New("issue identity, title, body or comment count changed before update; preview again")
	}
	patchErr := store.patchIssueBody(ctx, request.repository, request.number, proposed)
	after, readErr := store.readIssue(ctx, request.repository, request.number)
	if readErr != nil || !matchesIssueIdentity(after, request.repository, request.number) || after.ID != before.ID || after.Body != proposed {
		return bodyUpdateResult{}, errors.Join(errors.New("body update was not verified; preview the current issue before retrying"), patchErr, readErr)
	}
	result.Status = "updated"
	if patchErr != nil {
		result.Status = "recovered"
	}
	return result, nil
}

// exactBodyDigest covers every byte, also the check marks that a plan digest
// ignores, so that an update never undoes a tick made after the preview.
func exactBodyDigest(body string) string {
	digest := sha256.Sum256([]byte(body))
	return hex.EncodeToString(digest[:])
}

func existingIssueCreationMarker(current string) (string, error) {
	var marker string
	for line := range strings.SplitSeq(current, "\n") {
		if !strings.Contains(line, issueRequestMarkerPrefix) {
			continue
		}
		line = strings.TrimSuffix(line, "\r")
		if marker != "" || !issueRequestMarkerLinePattern.MatchString(line) {
			return "", errors.New("issue has an invalid or duplicate create request marker")
		}
		marker = line
	}
	return marker, nil
}

func checkCompletedIssueCreation(root, repository string, issue backlogIssue, id, digest string) error {
	ledger, err := newFileIssueRequestLedger(root, repository, id)
	if err != nil {
		return err
	}
	receipt, exists, err := ledger.Load()
	if err != nil {
		return fmt.Errorf("read create receipt before editing issue: %w", err)
	}
	if !exists || receipt.State != issueRequestComplete || !receipt.ParentLinked ||
		receipt.IssueID != issue.ID || receipt.IssueNumber != issue.Number || receipt.RequestDigest != digest ||
		!strings.EqualFold(receipt.IssueURL, issue.URL) {
		return errors.New("issue creation is not confirmed complete in this checkout; retry the original create request before editing")
	}
	return nil
}

func (store ghBacklogIssueStore) hasManagedPlan(ctx context.Context, repository string, number, expectedCount int) (bool, error) {
	seen := make(map[int64]bool)
	for page := 1; page <= issueSearchMaxPages; page++ {
		endpoint := fmt.Sprintf("%s/comments?per_page=%d&page=%d", issueEndpoint(repository, number), issueSearchPageSize, page)
		data, err := store.runBounded(ctx, []string{"api", "--hostname", "github.com", endpoint}, nil, issueSearchMaxResponseBytes)
		if err != nil {
			return false, fmt.Errorf("inspect issue comments before editing body: %w", err)
		}
		if len(data) > issueSearchMaxResponseBytes || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
			return false, errors.New("invalid issue comment page")
		}
		var pageComments []struct {
			ID   int64   `json:"id"`
			Body *string `json:"body"`
		}
		if err := json.Unmarshal(data, &pageComments); err != nil {
			return false, fmt.Errorf("decode issue comment page: %w", err)
		}
		if len(pageComments) > issueSearchPageSize {
			return false, errors.New("issue comment page exceeded the requested size")
		}
		comments := make([]plan.GitHubComment, 0, len(pageComments))
		for _, comment := range pageComments {
			if comment.ID < 1 || comment.Body == nil || seen[comment.ID] {
				return false, errors.New("issue comment page contains an invalid or repeated comment")
			}
			seen[comment.ID] = true
			comments = append(comments, plan.GitHubComment{ID: comment.ID, Body: *comment.Body})
		}
		comment, err := plan.FindCanonical(comments)
		if err != nil || comment != nil {
			// A malformed or ambiguous managed marker is also a write guard.
			return true, nil
		}
		if len(seen) > expectedCount || len(comments) < issueSearchPageSize && len(seen) != expectedCount {
			return false, errors.New("issue comment count changed during scan; preview again")
		}
		if len(seen) == expectedCount {
			return false, nil
		}
	}
	return false, errors.New("issue comment scan limit reached; body update refused")
}

func (store ghBacklogIssueStore) patchIssueBody(ctx context.Context, repository string, number int, body string) error {
	input, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return fmt.Errorf("encode GitHub issue body: %w", err)
	}
	_, err = store.runBounded(ctx, []string{"api", "--hostname", "github.com", "-X", "PATCH", issueEndpoint(repository, number), "--input", "-"}, input, issueSearchMaxResponseBytes)
	if err != nil {
		return fmt.Errorf("patch GitHub issue body: %w", err)
	}
	return nil
}
