// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
)

func newConceptsCommand(rootDir *string) *cobra.Command {
	var jsonOutput bool
	command := &cobra.Command{
		Use:   "concepts",
		Short: "List concepts that several page types describe, with the links missing between their pages",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			model, err := arcspec.LoadModel(filepath.Join(*rootDir, "architecture", "arc"))
			if err != nil {
				return err
			}
			concepts := model.Concepts()
			if jsonOutput {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(concepts)
			}
			return writeConcepts(cmd.OutOrStdout(), concepts)
		},
	}
	command.Flags().BoolVar(&jsonOutput, "json", false, "emit machine-readable JSON")
	return command
}

func writeConcepts(output io.Writer, concepts []arcspec.Concept) error {
	var text strings.Builder
	missing := 0
	for _, concept := range concepts {
		fmt.Fprintln(&text, concept.Title)
		for _, page := range concept.Pages {
			fmt.Fprintf(&text, "  %s %s\n", page.ID, page.Path)
			if page.Definition != "" {
				fmt.Fprintf(&text, "    says: %s\n", page.Definition)
			}
			if len(page.MissingLinks) > 0 {
				missing += len(page.MissingLinks)
				fmt.Fprintf(&text, "    add to related: %s\n", strings.Join(page.MissingLinks, ", "))
			}
		}
	}
	fmt.Fprintf(&text, "%d concepts with several page types, %d missing links\n", len(concepts), missing)
	_, err := io.WriteString(output, text.String())
	return err
}
