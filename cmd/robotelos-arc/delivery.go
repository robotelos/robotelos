// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
)

func newDeliveryCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{Use: "delivery", Short: "Inspect functional-requirement delivery evidence"}
	command.AddCommand(newDeliveryCheckCommand(rootDir))
	command.AddCommand(newDeliveryDriftCommand(rootDir))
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
			model, err := loadValidModel(repositoryRoot)
			if err != nil {
				return err
			}
			entity, ok := model.Entities[args[0]]
			if !ok || entity.Type != "functional-requirement" {
				return fmt.Errorf("unknown functional requirement %q", args[0])
			}
			var result arcspec.DeliveryHistoryResult
			if sourceRoot != "" && includeRefinements {
				return errors.New("--source cannot be combined with --include-refinements")
			}
			switch {
			case sourceRoot != "":
				result, err = arcspec.CheckDeliveryHistoryFromSource(cmd.Context(), model, sourceRoot, entity.ID, ref)
			case includeRefinements:
				result, err = arcspec.CheckUseCaseDeliveryHistory(cmd.Context(), repositoryRoot, model, entity.ID, ref)
			default:
				result, err = arcspec.CheckRequirementDeliveryHistory(cmd.Context(), repositoryRoot, model, entity.ID, ref)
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

func loadValidModel(repositoryRoot string) (*arcspec.Model, error) {
	model, err := arcspec.LoadModel(filepath.Join(repositoryRoot, "architecture", "arc"))
	if err != nil {
		return nil, fmt.Errorf("load architecture model: %w", err)
	}
	if err := model.Validate(); err != nil {
		return nil, fmt.Errorf("validate architecture model: %w", err)
	}
	return model, nil
}

func newDeliveryDriftCommand(rootDir *string) *cobra.Command {
	var ref string
	var write bool
	command := &cobra.Command{
		Use:   "drift [FR-ID|UC-ID...]",
		Short: "Find delivered requirements that changed after their delivery check",
		Long: "Compare every delivered requirement, or the given ones, with the commit that recorded its delivery.\n" +
			"--write marks a changed requirement as outdated. The command fails when a requirement needs a person's attention.",
		RunE: func(cmd *cobra.Command, args []string) error {
			repositoryRoot, err := filepath.Abs(*rootDir)
			if err != nil {
				return fmt.Errorf("resolve repository root: %w", err)
			}
			model, err := loadValidModel(repositoryRoot)
			if err != nil {
				return err
			}
			ids, err := model.DeliveredRequirementIDs(args)
			if err != nil {
				return err
			}
			open := 0
			recheck := make(map[string][]string)
			for _, id := range ids {
				result, err := arcspec.CheckRequirementDeliveryHistory(cmd.Context(), repositoryRoot, model, id, ref)
				if err != nil {
					return fmt.Errorf("check %s: %w", id, err)
				}
				line := fmt.Sprintf("%s: %s", id, result.State)
				if result.Reason != "" {
					line += ", " + result.Reason
				}
				switch result.State {
				case arcspec.DeliveryCheckBaselineUnavailable:
					open++
				case arcspec.DeliveryCheckDrift:
					open++
					entity := model.Entities[id]
					line += fmt.Sprintf("; compare with: git diff %s:%s architecture/arc/%s", result.BaselineCommit, result.BaselinePath, entity.Path)
					if write && entity.Delivery != "outdated" {
						committed, err := arcspec.DeliveryRecordCommitted(cmd.Context(), repositoryRoot, model, id, ref)
						if err != nil {
							return err
						}
						if committed {
							if err := arcspec.MarkDeliveryOutdated(model, id); err != nil {
								return err
							}
							line += " (marked outdated)"
						} else {
							line += " (not marked: the delivery record is not committed yet)"
						}
					}
				}
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), line); err != nil {
					return err
				}
				for _, useCaseID := range result.RecheckUseCaseIDs {
					recheck[useCaseID] = append(recheck[useCaseID], id)
				}
			}
			for _, useCaseID := range slices.Sorted(maps.Keys(recheck)) {
				open++
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: recheck the use case, outdated stories: %s\n", useCaseID, strings.Join(recheck[useCaseID], ", ")); err != nil {
					return err
				}
			}
			if open > 0 {
				return fmt.Errorf("%d delivery records need attention", open)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "checked %d requirements, no delivery drift\n", len(ids))
			return err
		},
	}
	command.Flags().StringVar(&ref, "ref", "HEAD", "Git commit or ref whose history holds the delivery records")
	command.Flags().BoolVar(&write, "write", false, "mark changed requirements as outdated; default is report only")
	return command
}
