// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

func newPlanCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{
		Use:   "plan",
		Short: "Manage the canonical GitHub issue plan",
	}
	command.AddCommand(newPlanInitCommand(rootDir))
	command.AddCommand(newPlanShowCommand(false))
	command.AddCommand(newPlanShowCommand(true))
	command.AddCommand(newPlanNextCommand())
	command.AddCommand(newPlanApplyCommand())
	command.AddCommand(newPlanTaskCommand(newLivePlanStores, time.Now))
	command.AddCommand(newPlanPublishCommand(newLivePlanStores))
	command.AddCommand(newPlanSnapshotCommand(rootDir))
	command.AddCommand(newPlanOfflineCommand(rootDir))
	command.AddCommand(newPlanReconcileCommand(rootDir))
	acceptIssueArgument(command, rootDir, map[string]bool{"show": true, "validate": true, "next": true, "snapshot": true})
	return command
}

// planDraftExample is a minimal valid draft; a test builds a plan from it.
const planDraftExample = `{
  "objective": "What is true when the issue is done.",
  "acceptanceCriteria": [
    {"id": "AC-001", "text": "The criterion.", "issueText": "Exact text that occurs once in the issue body.", "state": "not_verified", "taskIds": ["T-001"], "checks": ["name-of-check"]}
  ],
  "tasks": [
    {"id": "T-001", "title": "First step", "state": "pending", "acceptanceIds": ["AC-001"]}
  ],
  "checkpoint": {"commitRemotelyAccessible": false}
}`

const planInitHelp = "Preview or initialize the canonical managed issue-plan comment.\n\n" +
	"The draft is one JSON object. taskIds and acceptanceIds must agree in both directions, " +
	"and dependsOn of a task can name earlier tasks:\n\n" + planDraftExample

func newPlanInitCommand(rootDir *string) *cobra.Command {
	return newPlanInitCommandWithStore(rootDir, func() plan.Store { return plan.NewGHStore() }, time.Now)
}

func newPlanInitCommandWithStore(rootDir *string, newStore func() plan.Store, clock func() time.Time) *cobra.Command {
	var repository, inputPath string
	var issueNumber int
	var dryRun, confirmNoComment bool
	command := &cobra.Command{
		Use:   "init",
		Short: "Preview or initialize the canonical managed issue-plan comment",
		Long:  planInitHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" || issueNumber < 1 {
				return errors.New("--repo and a positive --issue are required")
			}
			draft, err := readPlanDraft(inputPath, cmd.InOrStdin())
			if err != nil {
				return err
			}
			store := newStore()
			if dryRun {
				prepared, err := plan.PrepareInitialization(cmd.Context(), store, repository, issueNumber, draft, clock().UTC())
				if err != nil {
					return err
				}
				if prepared.Comment.ID == 0 {
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), "DRY RUN: no issue comment was written; proposed comment follows")
				} else {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "DRY RUN: existing canonical comment %s; no write performed\n", prepared.Comment.URL)
				}
				_, err = io.WriteString(cmd.OutOrStdout(), prepared.Preview)
				return err
			}
			journal := plan.FileInitializationJournal{Root: *rootDir}
			result, err := plan.Initialize(cmd.Context(), store, journal, repository, issueNumber, draft, confirmNoComment, clock().UTC())
			if err != nil {
				return err
			}
			verb := "verified existing"
			if result.Created {
				verb = "created and verified"
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s canonical plan revision %d at %s\n", verb, result.Payload.Revision, result.Comment.URL)
			return err
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "explicit GitHub repository in owner/name form")
	command.Flags().IntVar(&issueNumber, "issue", 0, "issue number")
	command.Flags().StringVar(&inputPath, "input", "-", "JSON plan draft file, or - for stdin")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "show the exact proposed comment without writing")
	command.Flags().BoolVar(&confirmNoComment, "confirm-no-comment", false, "resolve a prior ambiguous create only after confirming no managed comment exists on GitHub")
	return command
}

// planReadReport is the --json output of plan show and plan validate.
type planReadReport struct {
	Valid         bool          `json:"valid"`
	CommentURL    string        `json:"commentUrl"`
	Revision      int           `json:"revision"`
	PayloadDigest string        `json:"payloadDigest"`
	ReceiptEpoch  int           `json:"receiptEpoch"`
	Plan          *plan.Payload `json:"plan,omitempty"`
}

func newPlanShowCommand(validateOnly bool) *cobra.Command {
	return newPlanShowCommandWithStore(validateOnly, func() plan.Store { return plan.NewGHStore() })
}

func newPlanShowCommandWithStore(validateOnly bool, newStore func() plan.Store) *cobra.Command {
	use, short := "show", "Read the canonical managed issue plan"
	if validateOnly {
		use, short = "validate", "Validate the canonical managed issue plan against the live issue body"
	}
	var repository string
	var issueNumber int
	var asJSON bool
	command := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" || issueNumber < 1 {
				return errors.New("--repo and a positive --issue are required")
			}
			store := newStore()
			issue, err := store.GetIssue(cmd.Context(), repository, issueNumber)
			if err != nil {
				return err
			}
			comments, err := store.ListIssueComments(cmd.Context(), repository, issueNumber)
			if err != nil {
				return err
			}
			comment, err := plan.FindCanonical(comments)
			if err != nil {
				return err
			}
			if comment == nil {
				return plan.ErrNoPlan
			}
			payload, err := plan.ParseComment(comment.Body)
			if err != nil {
				return err
			}
			if !strings.EqualFold(payload.Repository, repository) || payload.IssueNumber != issueNumber {
				return errors.New("managed plan belongs to a different repository or issue")
			}
			if payload.IssueDigest != plan.IssueBodyDigest(issue.Body) {
				return errors.New("managed plan is stale because the issue body changed")
			}
			latestIssue, err := store.GetIssue(cmd.Context(), repository, issueNumber)
			if err != nil {
				return err
			}
			if payload.IssueDigest != plan.IssueBodyDigest(latestIssue.Body) {
				return errors.New("issue body changed while reading canonical plan; it is stale")
			}
			if validateOnly {
				if err := plan.ValidateCoverage(payload); err != nil {
					return fmt.Errorf("canonical plan is structurally valid but incomplete: %w", err)
				}
				digest, err := plan.PayloadDigest(payload)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd.OutOrStdout(), planReadReport{Valid: true, CommentURL: comment.URL, Revision: payload.Revision, PayloadDigest: digest, ReceiptEpoch: payload.ReceiptEpoch})
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "valid canonical plan revision %d for %s#%d at %s\nPayload digest: %s\n", payload.Revision, repository, issueNumber, comment.URL, digest)
				return err
			}
			digest, err := plan.PayloadDigest(payload)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), planReadReport{Valid: plan.ValidateCoverage(payload) == nil, CommentURL: comment.URL, Revision: payload.Revision, PayloadDigest: digest, ReceiptEpoch: payload.ReceiptEpoch, Plan: &payload})
			}
			encoded, err := json.MarshalIndent(payload, "", "  ")
			if err != nil {
				return fmt.Errorf("encode plan output: %w", err)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Canonical comment: %s\nRevision digest: %s\nCurrent receipt epoch: %d\n%s\n", comment.URL, digest, payload.ReceiptEpoch, encoded)
			return err
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "explicit GitHub repository in owner/name form")
	command.Flags().IntVar(&issueNumber, "issue", 0, "issue number")
	command.Flags().BoolVar(&asJSON, "json", false, "emit machine-readable JSON")
	return command
}

func newPlanApplyCommand() *cobra.Command {
	return newPlanApplyCommandWithStore(func() plan.Store { return plan.NewGHStore() }, time.Now)
}

func newPlanApplyCommandWithStore(newStore func() plan.Store, clock func() time.Time) *cobra.Command {
	var repository, inputPath, expectedDigest string
	var issueNumber, expectedRevision int
	command := &cobra.Command{
		Use:   "apply",
		Short: "Apply one revision-checked structured issue-plan operation",
		Long:  "Apply one revision-checked operation. For schema v5 and later, include the current receiptEpoch from plan show or plan next in the mutation JSON; retries must reuse the original epoch. Use kind=operations.rotate for an explicit online-only bounded receipt rotation, and kind=evidence.prune to drop superseded remote access evidence.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" || issueNumber < 1 || expectedRevision < 1 || strings.TrimSpace(expectedDigest) == "" {
				return errors.New("--repo, positive --issue, --expect-revision, and --expect-digest are required")
			}
			mutation, err := readPlanMutation(inputPath, cmd.InOrStdin())
			if err != nil {
				return err
			}
			result, err := plan.UpdateCanonical(cmd.Context(), newStore(), repository, issueNumber, expectedRevision, expectedDigest, mutation, clock().UTC())
			if err != nil {
				return err
			}
			digest, err := plan.PayloadDigest(result.Payload)
			if err != nil {
				return err
			}
			status := "applied"
			if result.Recovered {
				status = "already applied; recovered by operation ID"
			} else if !result.Applied {
				status = "already applied"
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s plan revision %d at %s\nPayload digest: %s\n", status, result.Payload.Revision, result.Comment.URL, digest)
			return err
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "explicit GitHub repository in owner/name form")
	command.Flags().IntVar(&issueNumber, "issue", 0, "issue number")
	command.Flags().IntVar(&expectedRevision, "expect-revision", 0, "revision read by the caller")
	command.Flags().StringVar(&expectedDigest, "expect-digest", "", "payload digest read by the caller")
	command.Flags().StringVar(&inputPath, "input", "-", "JSON operation file, or - for stdin")
	return command
}

func readPlanMutation(path string, stdin io.Reader) (mutation plan.Mutation, retErr error) {
	input := stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return plan.Mutation{}, fmt.Errorf("open plan operation: %w", err)
		}
		defer func() {
			if err := file.Close(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("close plan operation: %w", err))
			}
		}()
		input = file
	}
	decoder := json.NewDecoder(io.LimitReader(input, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&mutation); err != nil {
		return plan.Mutation{}, fmt.Errorf("decode plan operation JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return plan.Mutation{}, errors.New("plan operation must contain one JSON value")
	}
	return mutation, nil
}

func readPlanDraft(path string, stdin io.Reader) (draft plan.Draft, retErr error) {
	input := stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return plan.Draft{}, fmt.Errorf("open plan draft: %w", err)
		}
		defer func() {
			if err := file.Close(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("close plan draft: %w", err))
			}
		}()
		input = file
	}
	decoder := json.NewDecoder(io.LimitReader(input, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&draft); err != nil {
		if errors.Is(err, io.EOF) {
			return plan.Draft{}, errors.New("the plan draft is empty: pass it with --input <file> or on stdin; plan init --help shows the format")
		}
		return plan.Draft{}, fmt.Errorf("decode plan draft JSON (plan init --help shows the format): %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return plan.Draft{}, errors.New("plan draft must contain one JSON value")
	}
	return draft, nil
}
