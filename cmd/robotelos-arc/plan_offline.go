// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

func newPlanSnapshotCommand(rootDir *string) *cobra.Command {
	return newPlanSnapshotCommandWithStore(rootDir, func() plan.Store { return plan.NewGHStore() }, time.Now)
}

func newPlanSnapshotCommandWithStore(rootDir *string, newStore func() plan.Store, clock func() time.Time) *cobra.Command {
	var repository, cachePath string
	var issueNumber int
	command := &cobra.Command{
		Use:   "snapshot",
		Short: "Save the current canonical plan as an ignored local offline snapshot",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" || issueNumber < 1 {
				return errors.New("--repo and a positive --issue are required")
			}
			if cachePath == "" {
				var err error
				cachePath, err = plan.ResolveOfflineCachePath(*rootDir, repository, issueNumber)
				if err != nil {
					return err
				}
			}
			payload, comment, err := readCanonicalPlanWithComment(cmd, newStore(), repository, issueNumber)
			if err != nil {
				return err
			}
			cache, err := plan.NewOfflineCache(payload, clock().UTC(), comment.ID)
			if err != nil {
				return err
			}
			release, err := plan.LockOfflineCache(*rootDir, cachePath)
			if err != nil {
				return err
			}
			defer release()
			cacheAbsolute := cachePath
			if !filepath.IsAbs(cacheAbsolute) {
				cacheAbsolute = filepath.Join(*rootDir, cacheAbsolute)
			}
			if _, err := os.Lstat(cacheAbsolute); err == nil {
				return fmt.Errorf("offline cache already exists at %s; snapshot will not overwrite local work", cachePath)
			} else if !os.IsNotExist(err) {
				return fmt.Errorf("inspect offline cache: %w", err)
			}
			if err := plan.WriteOfflineCache(*rootDir, cachePath, cache); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "saved unpublished offline snapshot at %s (base revision %d, digest %s); GitHub plan was not changed\n", cachePath, cache.BaseRevision, cache.BaseDigest)
			return err
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "explicit GitHub repository in owner/name form")
	command.Flags().IntVar(&issueNumber, "issue", 0, "issue number")
	command.Flags().StringVar(&cachePath, "cache", "", "workspace-local offline cache path (default under .cache/robotelos-arc/plans)")
	return command
}

func newPlanOfflineCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{Use: "offline", Short: "Queue explicit plan changes in the untracked local cache"}
	command.AddCommand(newPlanOfflineApplyCommand(rootDir))
	return command
}

func newPlanOfflineApplyCommand(rootDir *string) *cobra.Command {
	var cachePath, inputPath string
	command := &cobra.Command{
		Use:   "apply",
		Short: "Queue one structured operation locally without contacting GitHub",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(cachePath) == "" {
				return errors.New("--cache is required; initialize it with robotelos-arc plan snapshot")
			}
			mutation, err := readPlanMutation(inputPath, cmd.InOrStdin())
			if err != nil {
				return err
			}
			release, err := plan.LockOfflineCache(*rootDir, cachePath)
			if err != nil {
				return err
			}
			defer release()
			cache, err := plan.ReadOfflineCache(*rootDir, cachePath)
			if err != nil {
				return err
			}
			cache, err = plan.QueueOfflineOperation(cache, mutation, time.Now().UTC())
			if err != nil {
				return err
			}
			if err := plan.WriteOfflineCache(*rootDir, cachePath, cache); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "queued operation %s locally; %d operation(s) remain unpublished at base revision %d\n", mutation.OperationID, len(cache.Operations), cache.BaseRevision)
			return err
		},
	}
	command.Flags().StringVar(&cachePath, "cache", "", "workspace-local offline cache path")
	command.Flags().StringVar(&inputPath, "input", "-", "JSON plan operation file, or - for stdin")
	return command
}

func newPlanReconcileCommand(rootDir *string) *cobra.Command {
	return newPlanReconcileCommandWithStore(rootDir, func() plan.Store { return plan.NewGHStore() }, time.Now)
}

func newPlanReconcileCommandWithStore(rootDir *string, newStore func() plan.Store, clock func() time.Time) *cobra.Command {
	var repository, cachePath string
	var issueNumber int
	var apply bool
	command := &cobra.Command{
		Use:   "reconcile",
		Short: "Preview offline operations against GitHub or explicitly apply safe ones",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" || issueNumber < 1 {
				return errors.New("--repo and a positive --issue are required")
			}
			if cachePath == "" {
				var err error
				cachePath, err = plan.ResolveOfflineCachePath(*rootDir, repository, issueNumber)
				if err != nil {
					return err
				}
			}
			cache, err := plan.ReadOfflineCache(*rootDir, cachePath)
			if err != nil {
				return err
			}
			if !strings.EqualFold(cache.Repository, repository) || cache.IssueNumber != issueNumber {
				return fmt.Errorf("offline cache belongs to %s#%d, not %s#%d", cache.Repository, cache.IssueNumber, repository, issueNumber)
			}
			store := newStore()
			if !apply {
				payload, comment, err := readCanonicalPlanWithComment(cmd, store, repository, issueNumber)
				if err != nil {
					return err
				}
				if cache.CanonicalCommentID != 0 && cache.CanonicalCommentID != comment.ID {
					return errors.New("canonical plan comment identity changed since offline snapshot")
				}
				statuses, projected, err := plan.PreviewOfflineReconcile(cache, payload)
				if err != nil {
					return err
				}
				return writeReconcilePreview(cmd, statuses, projected, cache, false, noConflicts(statuses))
			}
			release, err := plan.LockOfflineCache(*rootDir, cachePath)
			if err != nil {
				return err
			}
			defer release()
			cache, err = plan.ReadOfflineCache(*rootDir, cachePath)
			if err != nil {
				return err
			}
			result, err := plan.ReconcileOffline(cmd.Context(), store, repository, issueNumber, cache, clock().UTC(), func(updated plan.OfflineCache) error {
				return plan.WriteOfflineCache(*rootDir, cachePath, updated)
			})
			if err != nil {
				_ = writeReconcilePreview(cmd, result.Statuses, result.Payload, result.Cache, true, result.Complete)
				return err
			}
			return writeReconcilePreview(cmd, result.Statuses, result.Payload, result.Cache, true, result.Complete)
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "explicit GitHub repository in owner/name form")
	command.Flags().IntVar(&issueNumber, "issue", 0, "issue number")
	command.Flags().StringVar(&cachePath, "cache", "", "workspace-local offline cache path (default under .cache/robotelos-arc/plans)")
	command.Flags().BoolVar(&apply, "apply", false, "persist replayable operations to GitHub and update the local cache")
	return command
}

func readCanonicalPlanWithComment(cmd *cobra.Command, store plan.Store, repository string, issueNumber int) (plan.Payload, plan.GitHubComment, error) {
	issue, err := store.GetIssue(cmd.Context(), repository, issueNumber)
	if err != nil {
		return plan.Payload{}, plan.GitHubComment{}, err
	}
	comments, err := store.ListIssueComments(cmd.Context(), repository, issueNumber)
	if err != nil {
		return plan.Payload{}, plan.GitHubComment{}, err
	}
	comment, err := plan.FindCanonical(comments)
	if err != nil {
		return plan.Payload{}, plan.GitHubComment{}, err
	}
	if comment == nil {
		return plan.Payload{}, plan.GitHubComment{}, errors.New("no canonical managed plan comment found")
	}
	payload, err := plan.ParseComment(comment.Body)
	if err != nil {
		return plan.Payload{}, plan.GitHubComment{}, err
	}
	if !strings.EqualFold(payload.Repository, repository) || payload.IssueNumber != issueNumber || payload.IssueDigest != plan.IssueBodyDigest(issue.Body) {
		return plan.Payload{}, plan.GitHubComment{}, errors.New("canonical plan scope is stale or does not match the selected issue")
	}
	latestIssue, err := store.GetIssue(cmd.Context(), repository, issueNumber)
	if err != nil {
		return plan.Payload{}, plan.GitHubComment{}, err
	}
	if payload.IssueDigest != plan.IssueBodyDigest(latestIssue.Body) {
		return plan.Payload{}, plan.GitHubComment{}, errors.New("issue body changed while reading canonical plan; it is stale")
	}
	return payload, *comment, nil
}

func noConflicts(statuses []plan.ReconcileStatus) bool {
	for _, status := range statuses {
		if status.Status == "conflict" || status.Status == "unknown" {
			return false
		}
	}
	return true
}

func writeReconcilePreview(cmd *cobra.Command, statuses []plan.ReconcileStatus, payload plan.Payload, cache plan.OfflineCache, applyRequested, complete bool) error {
	digest, err := plan.PayloadDigest(payload)
	if err != nil {
		return err
	}
	result := struct {
		ApplyRequested  bool                   `json:"applyRequested"`
		Complete        bool                   `json:"complete"`
		Issue           string                 `json:"issue"`
		BaseRevision    int                    `json:"baseRevision"`
		BaseDigest      string                 `json:"baseDigest"`
		CurrentRevision int                    `json:"currentRevision"`
		CurrentDigest   string                 `json:"currentDigest"`
		Remaining       int                    `json:"remainingOperations"`
		Statuses        []plan.ReconcileStatus `json:"statuses"`
	}{applyRequested, complete, fmt.Sprintf("%s#%d", cache.Repository, cache.IssueNumber), cache.BaseRevision, cache.BaseDigest, payload.Revision, digest, len(cache.Operations), statuses}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("encode reconciliation result: %w", err)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
	return err
}
