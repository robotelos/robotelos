// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
)

func newSpecCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{Use: "spec", Short: "Create and validate local architecture specifications"}
	command.AddCommand(newSpecDraftCommand(rootDir))
	return command
}

func newSpecDraftCommand(rootDir *string) *cobra.Command {
	var kind, title, date string
	var links []string
	var write, jsonOutput bool
	command := &cobra.Command{
		Use:   "draft",
		Short: "Preview or write a validated GOAL/FR/QR/CON/SOL draft",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(kind) == "" || strings.TrimSpace(title) == "" {
				return errors.New("--type and --title are required")
			}
			parsedLinks, err := parseDraftLinks(links)
			if err != nil {
				return err
			}
			architectureRoot := filepath.Join(*rootDir, "architecture", "arc")
			historyIndex := filepath.Join(*rootDir, "architecture", "arc-history-index.tsv")
			draft, err := arcspec.GenerateDraft(architectureRoot, historyIndex, arcspec.DraftInput{Kind: kind, Title: title, Date: date, Links: parsedLinks})
			if err != nil {
				return err
			}
			resultPath := filepath.ToSlash(filepath.Join("architecture", "arc", filepath.FromSlash(draft.Path)))
			if write {
				if _, err := arcspec.WriteDraft(architectureRoot, historyIndex, draft); err != nil {
					return err
				}
			}
			if jsonOutput {
				result := struct {
					ID      string `json:"id"`
					Path    string `json:"path"`
					Written bool   `json:"written"`
					Content string `json:"content"`
				}{ID: draft.ID, Path: resultPath, Written: write, Content: string(draft.Content)}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
			}
			if write {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "wrote %s (%s)\n", resultPath, draft.ID); err != nil {
					return err
				}
			} else {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "preview %s (%s); pass --write to create it\n", resultPath, draft.ID); err != nil {
					return err
				}
			}
			_, err = cmd.OutOrStdout().Write(draft.Content)
			return err
		},
	}
	command.Flags().StringVar(&kind, "type", "", "specification kind: goal, functional-requirement, quality-requirement, constraint, solution-strategy")
	command.Flags().StringVar(&title, "title", "", "new page title")
	command.Flags().StringVar(&date, "date", "", "creation date (YYYY-MM-DD, defaults to today UTC)")
	command.Flags().StringArrayVar(&links, "link", nil, "typed link as field=ID (repeatable)")
	command.Flags().BoolVar(&write, "write", false, "write the validated draft; default is preview only")
	command.Flags().BoolVar(&jsonOutput, "json", false, "emit ID, path, write status and exact content as JSON")
	return command
}

func parseDraftLinks(inputs []string) (map[string][]string, error) {
	links := make(map[string][]string)
	for _, input := range inputs {
		field, id, ok := strings.Cut(input, "=")
		field, id = strings.TrimSpace(field), strings.TrimSpace(id)
		if !ok || field == "" || id == "" {
			return nil, fmt.Errorf("link must use field=ID: %q", input)
		}
		links[field] = append(links[field], id)
	}
	return links, nil
}
