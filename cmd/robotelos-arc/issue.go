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
)

func newIssueCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{Use: "issue", Short: "Preview versioned GitHub issue content"}
	command.AddCommand(newIssueDraftCommand(rootDir))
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
