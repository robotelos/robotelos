// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

func newIssueCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{Use: "issue", Short: "Preview and explicitly manage versioned GitHub issues"}
	command.AddCommand(newIssueDraftCommand(rootDir))
	command.AddCommand(newIssueCreateCommand(rootDir))
	command.AddCommand(newIssueReconcileCommand())
	return command
}

func newIssueCreateCommand(rootDir *string) *cobra.Command {
	return newIssueCreateCommandWithStore(rootDir, func() backlogIssueStore { return newGHBacklogIssueStore() })
}

func newIssueCreateCommandWithStore(rootDir *string, newStore func() backlogIssueStore) *cobra.Command {
	var repository, requestID, kind, title, traceJSON string
	var parentIssue int
	var sectionInputs []string
	command := &cobra.Command{
		Use:   "create",
		Short: "Explicitly create an issue with request-ID recovery and parent linking",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" || strings.TrimSpace(requestID) == "" || strings.TrimSpace(kind) == "" || strings.TrimSpace(title) == "" {
				return fmt.Errorf("--repo, --request-id, --type and --title are required")
			}
			if !validBacklogRepository(repository) || !issueRequestIDPattern.MatchString(requestID) {
				return fmt.Errorf("--repo or --request-id has an invalid format")
			}
			sections, err := parseIssueSections(sectionInputs)
			if err != nil {
				return err
			}
			architectureRoot := filepath.Join(*rootDir, "architecture", "arc")
			model, err := arcspec.LoadModel(architectureRoot)
			if err != nil {
				return fmt.Errorf("load architecture model: %w", err)
			}
			catalog := filepath.Join(*rootDir, "architecture", "backlog", "v1", "template-catalog.yaml")
			draft, err := arcspec.RenderIssueDraft(catalog, model, arcspec.IssueDraftInput{Kind: kind, Title: title, Sections: sections, TraceJSON: traceJSON})
			if err != nil {
				return err
			}
			if err := validateParentIssueSelection(parentIssue, draft.Trace.Trace.ParentIssue); err != nil {
				return err
			}
			lockName := strings.ReplaceAll(repository, "/", "--") + "--" + requestID + ".json"
			unlock, err := plan.LockOfflineCache(*rootDir, filepath.Join(".cache", "robotelos-arc", "plans", "issue-requests", lockName))
			if err != nil {
				return fmt.Errorf("lock issue request locally: %w", err)
			}
			defer unlock()
			result, err := createBacklogIssue(cmd.Context(), newStore(), issueCreateInput{Repository: repository, RequestID: requestID, ParentIssue: parentIssue, Draft: draft})
			if err != nil {
				return err
			}
			if result.LinkError != "" {
				result.LinkError = "parent link incomplete; retry the same request ID to recover safely: " + result.LinkError
			}
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetIndent("", "  ")
			return encoder.Encode(result)
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "target GitHub repository in owner/name form")
	command.Flags().StringVar(&requestID, "request-id", "", "stable lowercase request ID reused for safe retries")
	command.Flags().StringVar(&kind, "type", "", "issue kind: epic, feature, story, task, bug, spike, e2e-scenario")
	command.Flags().StringVar(&title, "title", "", "issue title")
	command.Flags().IntVar(&parentIssue, "parent-issue", 0, "optional parent issue number for GitHub sub-issue linking")
	command.Flags().StringArrayVar(&sectionInputs, "section", nil, "section content as name=text (repeatable; multiline values supported)")
	command.Flags().StringVar(&traceJSON, "trace", "", "typed trace payload JSON matching the issue kind")
	return command
}

func newIssueReconcileCommand() *cobra.Command {
	return newIssueReconcileCommandWithStore(func() backlogIssueStore { return newGHBacklogIssueStore() })
}

func newIssueReconcileCommandWithStore(newStore func() backlogIssueStore) *cobra.Command {
	var repository, requestID string
	command := &cobra.Command{
		Use:   "reconcile",
		Short: "Read-only lookup for an issue request with an uncertain create outcome",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !validBacklogRepository(repository) || !issueRequestIDPattern.MatchString(requestID) {
				return fmt.Errorf("valid --repo and --request-id are required")
			}
			issues, err := newStore().FindByRequestID(cmd.Context(), repository, requestID)
			if err != nil {
				return err
			}
			if len(issues) > 1 {
				return fmt.Errorf("request ID %q matches %d issues; inspect them manually before proceeding", requestID, len(issues))
			}
			response := struct {
				RequestID string `json:"requestId"`
				Found     bool   `json:"found"`
				Issue     *struct {
					Number int    `json:"number"`
					Title  string `json:"title"`
					URL    string `json:"url"`
					State  string `json:"state,omitempty"`
				} `json:"issue,omitempty"`
			}{RequestID: requestID, Found: len(issues) == 1}
			if len(issues) == 1 {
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

func newIssueDraftCommand(rootDir *string) *cobra.Command {
	var kind, title, traceJSON string
	var sectionInputs []string
	var jsonOutput bool
	command := &cobra.Command{
		Use:   "draft",
		Short: "Render an exact issue body preview from the versioned template catalog",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(kind) == "" || strings.TrimSpace(title) == "" {
				return fmt.Errorf("--type and --title are required")
			}
			sections, err := parseIssueSections(sectionInputs)
			if err != nil {
				return err
			}
			architectureRoot := filepath.Join(*rootDir, "architecture", "arc")
			model, err := arcspec.LoadModel(architectureRoot)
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
