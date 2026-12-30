// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
)

func newTemplatesCommand(rootDir *string) *cobra.Command {
	var language string
	command := &cobra.Command{
		Use:   "templates",
		Short: "Show which issue and page templates apply, and copy one to change it",
		Long: "Show which issue and page templates apply, and copy one to change it.\n\n" +
			"A file in the repository wins over the standard one that comes with the CLI.",
	}
	command.PersistentFlags().StringVar(&language, "language", "", "language of the page templates as a two-letter code (default: the project's, else en)")
	projectLanguage := func() (string, error) {
		if language != "" {
			return language, nil
		}
		return arcspec.ProjectLanguage(*rootDir)
	}
	command.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List every template and where it comes from",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			language, err := projectLanguage()
			if err != nil {
				return err
			}
			templates, err := arcspec.Templates(*rootDir, language)
			if err != nil {
				return err
			}
			for _, template := range templates {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", template.Name, template.Source); err != nil {
					return fmt.Errorf("write template list: %w", err)
				}
			}
			return nil
		},
	}, &cobra.Command{
		Use:     "show <name>",
		Short:   "Print the template that applies",
		Example: "  robotelos-arc templates show issue/epic\n  robotelos-arc templates show page/goal.vision",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			language, err := projectLanguage()
			if err != nil {
				return err
			}
			templates, err := arcspec.Templates(*rootDir, language)
			if err != nil {
				return err
			}
			for _, template := range templates {
				if template.Name != args[0] {
					continue
				}
				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "source: %s\n", template.Source); err != nil {
					return fmt.Errorf("write template source: %w", err)
				}
				if _, err := cmd.OutOrStdout().Write(template.Content()); err != nil {
					return fmt.Errorf("write template: %w", err)
				}
				return nil
			}
			return fmt.Errorf("no template %q; `templates list` names them", args[0])
		},
	}, &cobra.Command{
		Use:     "export <name>",
		Short:   "Copy a template into the repository to change it; never overwrites a file",
		Example: "  robotelos-arc templates export issues\n  robotelos-arc templates export page/goal.vision",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			language, err := projectLanguage()
			if err != nil {
				return err
			}
			written, err := arcspec.ExportTemplate(*rootDir, language, args[0])
			if err != nil {
				return err
			}
			for _, file := range written {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), "wrote "+file); err != nil {
					return fmt.Errorf("write result: %w", err)
				}
			}
			return nil
		},
	})
	command.AddCommand(newTemplatesFormsCommand(rootDir))
	return command
}

func newTemplatesFormsCommand(rootDir *string) *cobra.Command {
	var write bool
	command := &cobra.Command{
		Use:   "forms",
		Short: "Preview or write the GitHub web forms of the issue catalog",
		Long: "Preview or write the GitHub web forms of the issue catalog.\n\n" +
			"Forms are made for epic, story, task, spike and e2e-scenario. It replaces only files it has generated.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			forms, err := arcspec.IssueForms(filepath.Join(*rootDir, "architecture", "backlog", "v1", "template-catalog.yaml"))
			if err != nil {
				return err
			}
			if write {
				if err := arcspec.WriteIssueForms(*rootDir, forms); err != nil {
					return err
				}
			}
			verb := "would write "
			if write {
				verb = "wrote "
			}
			for _, name := range slices.Sorted(maps.Keys(forms)) {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), verb+name); err != nil {
					return fmt.Errorf("write result: %w", err)
				}
			}
			return nil
		},
	}
	command.Flags().BoolVar(&write, "write", false, "write the files; default is preview only")
	return command
}
