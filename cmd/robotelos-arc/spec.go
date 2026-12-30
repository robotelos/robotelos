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
	command.AddCommand(newSpecInitCommand(rootDir), newSpecDraftCommand(rootDir), newSpecDecisionCommand(rootDir))
	return command
}

func newSpecInitCommand(rootDir *string) *cobra.Command {
	var name, language string
	var write bool
	command := &cobra.Command{
		Use:   "init",
		Short: "Preview or set up a specification from the standard templates",
		Long: "Preview or set up a specification from the standard templates.\n\n" +
			"Writes the metamodel, templates and anchors below architecture/arc, with their licence (CC BY-SA 4.0) and notice, " +
			"and the empty page folders. It never overwrites a file.",
		Example: "  robotelos-arc spec init --name \"Order service\" --write",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(name) == "" {
				return errors.New("--name is required")
			}
			files, err := arcspec.SpecificationFiles(name, language)
			if err != nil {
				return err
			}
			if !write {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "preview: %d files below architecture/; pass --write to create them\n", len(files))
				return err
			}
			written, err := arcspec.WriteSpecification(*rootDir, files)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "wrote %d files below architecture/; the templates are CC BY-SA 4.0, see architecture/arc/_system/NOTICE.md\n", len(written))
			return err
		},
	}
	command.Flags().StringVar(&name, "name", "", "name of the system the specification describes")
	command.Flags().StringVar(&language, "language", "en", "project language as a two-letter code; pages use templates of this language where they exist, else English")
	command.Flags().BoolVar(&write, "write", false, "write the files; default is preview only")
	return command
}

func newSpecDraftCommand(rootDir *string) *cobra.Command {
	var kind, stereotype, level, title, date string
	var links []string
	var write, jsonOutput bool
	command := &cobra.Command{
		Use:   "draft",
		Short: "Preview or write a validated draft of any architecture page type",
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
			draft, err := arcspec.GenerateDraft(architectureRoot, historyIndex, arcspec.DraftInput{Kind: kind, Stereotype: stereotype, Level: level, Title: title, Date: date, Links: parsedLinks})
			if err != nil {
				return err
			}
			return finishDraft(cmd, architectureRoot, historyIndex, draft, write, jsonOutput)
		},
	}
	command.Flags().StringVar(&kind, "type", "", "page type of the architecture metamodel, such as goal, functional-requirement or domain-term")
	command.Flags().StringVar(&stereotype, "stereotype", "", "stereotype of the page type, such as agile or use-case (defaults to the project's or the type's default)")
	command.Flags().StringVar(&level, "level", "", "level of the stereotype, such as epic or story (defaults to its first level)")
	command.Flags().StringVar(&title, "title", "", "new page title")
	command.Flags().StringVar(&date, "date", "", "creation date (YYYY-MM-DD, defaults to today UTC)")
	command.Flags().StringArrayVar(&links, "link", nil, "typed link as field=ID (repeatable)")
	command.Flags().BoolVar(&write, "write", false, "write the validated draft; default is preview only")
	command.Flags().BoolVar(&jsonOutput, "json", false, "emit ID, path, write status and exact content as JSON")
	return command
}

// finishDraft writes the draft if asked to, and reports it.
func finishDraft(cmd *cobra.Command, architectureRoot, historyIndex string, draft arcspec.Draft, write, jsonOutput bool) error {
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
		if err := json.NewEncoder(cmd.OutOrStdout()).Encode(result); err != nil {
			return fmt.Errorf("write draft result: %w", err)
		}
		return nil
	}
	message := "preview %s (%s); pass --write to create it\n"
	if write {
		message = "wrote %s (%s)\n"
	}
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), message, resultPath, draft.ID); err != nil {
		return err
	}
	_, err := cmd.OutOrStdout().Write(draft.Content)
	return err
}

func newSpecDecisionCommand(rootDir *string) *cobra.Command {
	var date string
	var links []string
	var write, jsonOutput bool
	command := &cobra.Command{
		Use:   "decision <ADR file>",
		Short: "Preview or write the entry of an ADR in the architecture specification",
		Long: "Preview or write the entry of an ADR in the architecture specification.\n\n" +
			"The entry gives the decision its stable ID and its links to requirements. The text stays in the ADR, and the site generates the page from it.",
		Example: "  robotelos-arc spec decision docs/adr/0066-short-title.md --link drivers=FR-001 --write",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			parsedLinks, err := parseDraftLinks(links)
			if err != nil {
				return err
			}
			architectureRoot := filepath.Join(*rootDir, "architecture", "arc")
			historyIndex := filepath.Join(*rootDir, "architecture", "arc-history-index.tsv")
			adr := filepath.Join(*rootDir, "docs", "adr", filepath.Base(args[0]))
			draft, err := arcspec.GenerateDecisionEntry(architectureRoot, historyIndex, adr, date, parsedLinks)
			if err != nil {
				return err
			}
			return finishDraft(cmd, architectureRoot, historyIndex, draft, write, jsonOutput)
		},
	}
	command.Flags().StringVar(&date, "date", "", "creation date (YYYY-MM-DD, defaults to today UTC)")
	command.Flags().StringArrayVar(&links, "link", nil, "typed link as field=ID, such as drivers=FR-001 (repeatable)")
	command.Flags().BoolVar(&write, "write", false, "write the validated entry; default is preview only")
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
