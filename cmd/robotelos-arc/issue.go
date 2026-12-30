// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

// issueSectionHelp lists the sections of each kind; a test compares it with template-catalog.yaml.
const issueSectionHelp = `Required sections (--section name=text) and trace fields (--trace) per kind:

  epic          outcome, scope, acceptanceCriteria; trace: goals
  feature       outcome, scope, acceptanceCriteria
  story         userStory, acceptanceCriteria; trace: functionalRequirements
  task          objective, work, verification
  bug           observed, expected, reproduction, acceptanceCriteria
  spike         question, timebox, decisionOutput
  e2e-scenario  scenarioId, journey, fixture, assertions; trace: acceptanceScenarios

Write acceptanceCriteria as one "AC-01: text" per line. Trace example:
  --trace '{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}'`

func newIssueCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{Use: "issue", Short: "Preview and explicitly manage versioned GitHub issues"}
	command.AddCommand(newIssueDraftCommand(rootDir))
	command.AddCommand(newIssueSnapshotCommand(rootDir))
	command.AddCommand(newIssueTraceCommand(rootDir, time.Now))
	command.AddCommand(newIssueCreateCommand(rootDir))
	command.AddCommand(newIssueLinkCommand(func() issueLinkStore { return newGHBacklogIssueStore() }))
	command.AddCommand(newIssueUpdateCommandWithStore(rootDir, func() issueTitleStore { return newGHBacklogIssueStore() }))
	command.AddCommand(newIssueUpdateBodyCommand(rootDir, func() issueBodyUpdateStore { return newGHBacklogIssueStore() }))
	command.AddCommand(newIssueReconcileCommand(rootDir))
	command.AddCommand(newIssueResetRequestCommand(rootDir))
	return command
}

func newIssueCreateCommand(rootDir *string) *cobra.Command {
	return newIssueCreateCommandWithStore(rootDir, func() backlogIssueStore { return newGHBacklogIssueStore() })
}

func newIssueCreateCommandWithStore(rootDir *string, newStore func() backlogIssueStore) *cobra.Command {
	var repository, requestID, kind, title, traceJSON string
	var parentIssue int
	var dryRun bool
	var sectionInputs []string
	command := &cobra.Command{
		Use:   "create",
		Short: "Explicitly create an issue with request-ID recovery and parent linking",
		Long:  "Explicitly create an issue with request-ID recovery and parent linking.\n\n" + issueSectionHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" || strings.TrimSpace(requestID) == "" || strings.TrimSpace(kind) == "" || strings.TrimSpace(title) == "" {
				return errors.New("--repo, --request-id, --type and --title are required")
			}
			repository = normalizeBacklogRepository(repository)
			if !validBacklogRepository(repository) || !issueRequestIDPattern.MatchString(requestID) {
				return errors.New("--repo or --request-id has an invalid format")
			}
			sections, err := parseIssueSections(sectionInputs)
			if err != nil {
				return err
			}
			architectureRoot := filepath.Join(*rootDir, "architecture", "arc")
			model, err := loadIssueModel(cmd, architectureRoot)
			if err != nil {
				return fmt.Errorf("load architecture model: %w", err)
			}
			catalog := filepath.Join(*rootDir, "architecture", "backlog", "v1", "template-catalog.yaml")
			draft, err := arcspec.RenderIssueDraft(catalog, model, arcspec.IssueDraftInput{Kind: kind, Title: title, Sections: sections, TraceJSON: traceJSON})
			if err != nil {
				return err
			}
			normalizedTrace, normalizedParent, err := normalizeCreateTraceParent(parentIssue, draft.Trace)
			if err != nil {
				return err
			}
			if draft.Trace.Trace.ParentIssue != nil {
				traceBytes, err := json.Marshal(normalizedTrace)
				if err != nil {
					return fmt.Errorf("encode normalized trace payload: %w", err)
				}
				draft, err = arcspec.RenderIssueDraft(catalog, model, arcspec.IssueDraftInput{Kind: kind, Title: title, Sections: sections, TraceJSON: string(traceBytes)})
				if err != nil {
					return err
				}
			}
			parentIssue = normalizedParent
			input := issueCreateInput{Repository: repository, RequestID: requestID, ParentIssue: parentIssue, Draft: draft}
			if dryRun {
				marker, _ := prepareIssueCreate(input)
				preview := issueCreatePreview{DryRun: true, Repository: repository, RequestID: requestID, Kind: draft.Kind, Title: draft.Title, ParentIssue: parentIssue, Body: issueCreateBody(draft.Body, marker)}
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(preview)
			}
			ledger, err := newFileIssueRequestLedger(*rootDir, repository, requestID)
			if err != nil {
				return err
			}
			lockName := issueRequestFileName(repository, requestID) + ".lock"
			unlock, err := plan.LockOfflineCache(*rootDir, filepath.Join(".cache", "robotelos-arc", "plans", "issue-requests", lockName))
			if err != nil {
				return fmt.Errorf("lock issue request locally: %w", err)
			}
			defer unlock()
			result, err := createBacklogIssue(cmd.Context(), newStore(), input, ledger)
			if err != nil {
				return err
			}
			if result.LinkError != "" {
				result.LinkError = "parent link incomplete; retry the same request ID to recover safely: " + result.LinkError
			}
			if err := writeJSON(cmd.OutOrStdout(), result); err != nil {
				return err
			}
			if result.LinkError != "" {
				cmd.SilenceUsage = true
				return errors.New(result.LinkError)
			}
			if result.ReceiptError != "" {
				cmd.SilenceUsage = true
				return errors.New(result.ReceiptError)
			}
			return nil
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "target GitHub repository in owner/name form")
	command.Flags().StringVar(&requestID, "request-id", "", "stable lowercase request ID reused for safe retries")
	command.Flags().StringVar(&kind, "type", "", "issue kind: epic, feature, story, task, bug, spike, e2e-scenario")
	command.Flags().StringVar(&title, "title", "", "issue title")
	command.Flags().IntVar(&parentIssue, "parent-issue", 0, "optional parent issue number for GitHub sub-issue linking")
	command.Flags().StringArrayVar(&sectionInputs, "section", nil, "section content as name=text (repeatable; multiline values supported)")
	command.Flags().StringVar(&traceJSON, "trace", "", "typed trace payload JSON matching the issue kind")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "show the exact target, parent, marker and body without network or local state writes")
	return command
}

func normalizeCreateTraceParent(nativeParent int, payload arcspec.IssueTracePayload) (arcspec.IssueTracePayload, int, error) {
	if nativeParent < 0 {
		return arcspec.IssueTracePayload{}, 0, errors.New("parent issue must be positive when supplied")
	}
	if nativeParent > 0 && payload.Trace.ParentIssue != nil {
		return arcspec.IssueTracePayload{}, 0, errors.New("select one parent: --parent-issue is canonical and cannot be combined with trace.parentIssue")
	}
	if nativeParent == 0 && payload.Trace.ParentIssue != nil {
		nativeParent = *payload.Trace.ParentIssue
		if nativeParent < 1 {
			return arcspec.IssueTracePayload{}, 0, errors.New("trace parent issue must be positive")
		}
	}
	payload.Trace.ParentIssue = nil
	return payload, nativeParent, nil
}

func newIssueReconcileCommand(rootDir *string) *cobra.Command {
	return newIssueReconcileCommandWithStore(rootDir, func() backlogIssueStore { return newGHBacklogIssueStore() })
}

func newIssueReconcileCommandWithStore(rootDir *string, newStore func() backlogIssueStore) *cobra.Command {
	var repository, requestID string
	command := &cobra.Command{
		Use:   "reconcile",
		Short: "Read-only lookup for an issue request with an uncertain create outcome",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			repository = normalizeBacklogRepository(repository)
			if !validBacklogRepository(repository) || !issueRequestIDPattern.MatchString(requestID) {
				return errors.New("valid --repo and --request-id are required")
			}
			issues, err := newStore().FindByRequestID(cmd.Context(), repository, requestID)
			if err != nil {
				return err
			}
			if len(issues) > 1 {
				return fmt.Errorf("request ID %q matches %d issues; inspect them manually before proceeding", requestID, len(issues))
			}
			ledger, err := newFileIssueRequestLedger(*rootDir, repository, requestID)
			if err != nil {
				return err
			}
			receipt, receiptExists, err := ledger.Load()
			if err != nil {
				return err
			}
			response := struct {
				RequestID    string `json:"requestId"`
				Found        bool   `json:"found"`
				ReceiptState string `json:"receiptState"`
				ReceiptIssue int    `json:"receiptIssue,omitempty"`
				Issue        *struct {
					Number int    `json:"number"`
					Title  string `json:"title"`
					URL    string `json:"url"`
					State  string `json:"state,omitempty"`
				} `json:"issue,omitempty"`
			}{RequestID: requestID, Found: len(issues) == 1, ReceiptState: "unrecorded"}
			if receiptExists {
				response.ReceiptState = receipt.State
				response.ReceiptIssue = receipt.IssueNumber
			}
			if len(issues) == 1 {
				if receiptExists && receipt.IssueID > 0 && (receipt.IssueID != issues[0].ID || receipt.IssueNumber != issues[0].Number) {
					return fmt.Errorf("remote marker resolves to issue %d (%d), but local receipt records issue %d (%d)", issues[0].Number, issues[0].ID, receipt.IssueNumber, receipt.IssueID)
				}
				markerDigest, found, err := findIssueRequestMarker(issues[0].Body, requestID)
				if err != nil || !found || (receiptExists && receipt.RequestDigest != markerDigest) {
					return errors.New("remote issue marker does not match the durable request receipt")
				}
				response.Issue = &struct {
					Number int    `json:"number"`
					Title  string `json:"title"`
					URL    string `json:"url"`
					State  string `json:"state,omitempty"`
				}{Number: issues[0].Number, Title: issues[0].Title, URL: issues[0].URL, State: issues[0].State}
			}
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetIndent("", "  ")
			return encoder.Encode(response)
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "target GitHub repository in owner/name form")
	command.Flags().StringVar(&requestID, "request-id", "", "stable lowercase request ID used by issue create")
	return command
}

func newIssueResetRequestCommand(rootDir *string) *cobra.Command {
	return newIssueResetRequestCommandWithStore(rootDir, func() backlogIssueStore { return newGHBacklogIssueStore() })
}

func newIssueResetRequestCommandWithStore(rootDir *string, newStore func() backlogIssueStore) *cobra.Command {
	var repository, requestID string
	var confirmNoIssue bool
	command := &cobra.Command{
		Use:   "reset-request",
		Short: "Explicitly clear an unresolved local issue request receipt after remote reconciliation",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			repository = normalizeBacklogRepository(repository)
			if !validBacklogRepository(repository) || !issueRequestIDPattern.MatchString(requestID) {
				return errors.New("valid --repo and --request-id are required")
			}
			ledger, err := newFileIssueRequestLedger(*rootDir, repository, requestID)
			if err != nil {
				return err
			}
			lockName := issueRequestFileName(repository, requestID) + ".lock"
			unlock, err := plan.LockOfflineCache(*rootDir, filepath.Join(".cache", "robotelos-arc", "plans", "issue-requests", lockName))
			if err != nil {
				return fmt.Errorf("lock issue request locally: %w", err)
			}
			defer unlock()
			receipt, exists, err := ledger.Load()
			if err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("no local receipt exists for request %q", requestID)
			}
			if receipt.State != issueRequestPending {
				return fmt.Errorf("request receipt is %q; only unresolved pending receipts can be reset", receipt.State)
			}
			issues, err := newStore().FindByRequestID(cmd.Context(), repository, requestID)
			if err != nil {
				return fmt.Errorf("remote lookup before receipt reset: %w", err)
			}
			if len(issues) != 0 {
				return fmt.Errorf("remote issue exists for request %q; reconcile it instead of resetting", requestID)
			}
			if !confirmNoIssue {
				return errors.New("remote issue was not found; rerun with --confirm-no-issue after reviewing the remote lookup")
			}
			if err := ledger.Delete(); err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
				RequestID string `json:"requestId"`
				Reset     bool   `json:"reset"`
			}{RequestID: requestID, Reset: true})
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "target GitHub repository in owner/name form")
	command.Flags().StringVar(&requestID, "request-id", "", "stable lowercase request ID used by issue create")
	command.Flags().BoolVar(&confirmNoIssue, "confirm-no-issue", false, "confirm the reviewed remote lookup found no issue")
	return command
}

func newIssueDraftCommand(rootDir *string) *cobra.Command {
	var kind, title, traceJSON string
	var sectionInputs []string
	var jsonOutput bool
	command := &cobra.Command{
		Use:   "draft",
		Short: "Render an exact issue body preview from the versioned template catalog",
		Long:  "Render an exact issue body preview from the versioned template catalog.\n\n" + issueSectionHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(kind) == "" || strings.TrimSpace(title) == "" {
				return errors.New("--type and --title are required")
			}
			sections, err := parseIssueSections(sectionInputs)
			if err != nil {
				return err
			}
			architectureRoot := filepath.Join(*rootDir, "architecture", "arc")
			model, err := loadIssueModel(cmd, architectureRoot)
			if err != nil {
				return fmt.Errorf("load architecture model: %w", err)
			}
			catalog := filepath.Join(*rootDir, "architecture", "backlog", "v1", "template-catalog.yaml")
			draft, err := arcspec.RenderIssueDraft(catalog, model, arcspec.IssueDraftInput{Kind: kind, Title: title, Sections: sections, TraceJSON: traceJSON})
			if err != nil {
				return err
			}
			if jsonOutput {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
					Kind  string `json:"kind"`
					Title string `json:"title"`
					Body  string `json:"body"`
				}{Kind: draft.Kind, Title: draft.Title, Body: draft.Body})
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), draft.Body)
			return err
		},
	}
	command.Flags().StringVar(&kind, "type", "", "issue kind: epic, feature, story, task, bug, spike, e2e-scenario")
	command.Flags().StringVar(&title, "title", "", "issue title")
	command.Flags().StringArrayVar(&sectionInputs, "section", nil, "section content as name=text (repeatable; multiline values supported)")
	command.Flags().StringVar(&traceJSON, "trace", "", "typed trace payload JSON matching the issue kind")
	command.Flags().BoolVar(&jsonOutput, "json", false, "emit kind, title and exact rendered body as JSON")
	return command
}

func parseIssueSections(inputs []string) (map[string]string, error) {
	sections := make(map[string]string, len(inputs))
	for _, input := range inputs {
		name, value, ok := strings.Cut(input, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("section must use name=non-empty text: %q", input)
		}
		if _, exists := sections[name]; exists {
			return nil, fmt.Errorf("section %s was supplied more than once", name)
		}
		sections[name] = value
	}
	return sections, nil
}

// loadIssueModel loads the specification that trace references point to, and
// says so when the repository has none.
func loadIssueModel(cmd *cobra.Command, architectureRoot string) (*arcspec.Model, error) {
	model, err := arcspec.LoadModelIfPresent(architectureRoot)
	if err != nil {
		return nil, err
	}
	if model.WithoutSpecification {
		if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "note: no specification in this repository; trace references are not required"); err != nil {
			return nil, fmt.Errorf("write note: %w", err)
		}
	}
	return model, nil
}
