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

func newDeliveryCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{Use: "delivery", Short: "Inspect functional-requirement delivery evidence"}
	command.AddCommand(newDeliveryCheckCommand(rootDir))
	return command
}

func newDeliveryCheckCommand(rootDir *string) *cobra.Command {
	var ref string
	var sourceRoot string
	var includeRefinements bool
	command := &cobra.Command{
		Use:   "check FR-ID|UC-ID",
		Short: "Compare a requirement and optionally its use-case stories with local Git baselines",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(ref) == "" {
				return errors.New("--ref is required and must identify an explicit history commit or ref")
			}
			repositoryRoot, err := filepath.Abs(*rootDir)
			if err != nil {
				return fmt.Errorf("resolve repository root: %w", err)
			}
			architectureRoot := filepath.Join(repositoryRoot, "architecture", "arc")
			model, err := arcspec.LoadModel(architectureRoot)
			if err != nil {
				return fmt.Errorf("load architecture model: %w", err)
			}
			if err := model.Validate(); err != nil {
				return fmt.Errorf("validate architecture model: %w", err)
			}
			entity, ok := model.Entities[args[0]]
			if !ok || entity.Type != "functional-requirement" {
				return fmt.Errorf("unknown functional requirement %q", args[0])
			}
			current, ok := model.RequirementSnapshot(entity.ID)
			if !ok {
				return fmt.Errorf("validated requirement %s has no source snapshot", entity.ID)
			}
			relativePath := filepath.ToSlash(filepath.Join("architecture", "arc", filepath.FromSlash(entity.Path)))
			var result arcspec.DeliveryHistoryResult
			if sourceRoot != "" && includeRefinements {
				return errors.New("--source cannot be combined with --include-refinements")
			}
			switch {
			case sourceRoot != "":
				result, err = arcspec.CheckDeliveryHistoryFromSource(cmd.Context(), model, sourceRoot, entity.ID, ref)
			case includeRefinements:
				result, err = arcspec.CheckUseCaseDeliveryHistory(cmd.Context(), repositoryRoot, model, entity.ID, ref)
			case entity.Stereotype == "agile" && entity.Level == "story" && entity.Status != "deprecated":
				result, err = arcspec.CheckStoryDeliveryHistory(cmd.Context(), repositoryRoot, model, entity.ID, ref)
			default:
				result, err = arcspec.CheckDeliveryHistory(cmd.Context(), repositoryRoot, relativePath, current, ref)
			}
			if err != nil {
				return err
			}
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetIndent("", "  ")
			return encoder.Encode(result)
		},
	}
	command.Flags().StringVar(&ref, "ref", "", "explicit Git commit or ref used as the current history boundary")
	command.Flags().StringVar(&sourceRoot, "source", "", "local reviewed origin checkout used as read-only history authority (requires a full --ref commit ID)")
	command.Flags().BoolVar(&includeRefinements, "include-refinements", false, "for a use case, include active refining story delivery checks")
	return command
}
