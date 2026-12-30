// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

func newPlanNextCommand() *cobra.Command {
	return newPlanNextCommandWithStore(func() plan.Store { return plan.NewGHStore() })
}

func newPlanNextCommandWithStore(newStore func() plan.Store) *cobra.Command {
	var repository string
	var issueNumber int
	var asJSON, requireReady bool
	command := &cobra.Command{
		Use:   "next",
		Short: "Show ready plan work, blockers, and remaining acceptance checks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" || issueNumber < 1 {
				return errors.New("--repo and a positive --issue are required")
			}
			payload, comment, err := readCanonicalPlanWithComment(cmd, newStore(), repository, issueNumber)
			if err != nil {
				return err
			}
			view, err := plan.BuildNextView(payload)
			if err != nil {
				return err
			}
			view.CommentURL = comment.URL
			if err := writeNextView(cmd, view, asJSON); err != nil {
				return err
			}
			if requireReady && !view.Ready {
				cmd.SilenceUsage = true
				return errors.New("plan is not ready: resolve the outstanding work and acceptance checks listed above")
			}
			return nil
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "explicit GitHub repository in owner/name form")
	command.Flags().IntVar(&issueNumber, "issue", 0, "issue number")
	command.Flags().BoolVar(&asJSON, "json", false, "emit machine-readable JSON")
	command.Flags().BoolVar(&requireReady, "require-ready", false, "exit unsuccessfully if the plan has outstanding work, blockers or unverified criteria")
	return command
}

func writeNextView(cmd *cobra.Command, view plan.NextView, asJSON bool) error {
	if !asJSON {
		return writeNextSummary(cmd, view)
	}
	encoder := json.NewEncoder(cmd.OutOrStdout())
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(view); err != nil {
		return fmt.Errorf("write plan status: %w", err)
	}
	return nil
}

func writeNextSummary(cmd *cobra.Command, view plan.NextView) error {
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Next work for %s#%d (plan revision %d, receipt epoch %d, digest %s)\nCanonical plan: %s\nAll work and checks done: %t\n", view.Repository, view.IssueNumber, view.Revision, view.ReceiptEpoch, view.PayloadDigest, view.CommentURL, view.Ready); err != nil {
		return err
	}
	if len(view.ReadyTasks) == 0 {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), "Ready tasks: none"); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), "Ready tasks:"); err != nil {
			return err
		}
		for _, task := range view.ReadyTasks {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "- %s (%s): %s\n", task.ID, task.State, task.Title); err != nil {
				return err
			}
			if len(task.ExpectedChecks) > 0 {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  expected checks: %s\n", strings.Join(task.ExpectedChecks, ", ")); err != nil {
					return err
				}
			}
		}
	}
	if len(view.WaitingTasks) > 0 {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), "Waiting on dependencies:"); err != nil {
			return err
		}
		for _, task := range view.WaitingTasks {
			dependencies := make([]string, 0, len(task.WaitingFor))
			for _, dependency := range task.WaitingFor {
				dependencies = append(dependencies, dependency.TaskID+" ("+dependency.State+")")
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "- %s: %s\n", task.ID, strings.Join(dependencies, ", ")); err != nil {
				return err
			}
		}
	}
	if err := writeIDList(cmd, "Remaining acceptance criteria", view.RemainingAcceptance); err != nil {
		return err
	}
	if err := writeIDList(cmd, "Uncovered acceptance criteria", view.UncoveredAcceptance); err != nil {
		return err
	}
	if len(view.OpenAcceptance) > 0 {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), "Open acceptance verification:"); err != nil {
			return err
		}
		for _, criterion := range view.OpenAcceptance {
			detail := strings.Join(criterion.OutstandingChecks, ", ")
			if criterion.VerificationMethodMissing {
				detail = "verification method missing"
			}
			if criterion.WaiverAuthorizationPending {
				detail = "not-applicable waiver awaits authorization: " + criterion.Rationale
			}
			if detail == "" {
				detail = "state: " + criterion.State
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "- %s (%s): %s\n", criterion.ID, criterion.State, detail); err != nil {
				return err
			}
		}
	}
	if err := writeIDList(cmd, "Blockers", view.Blockers); err != nil {
		return err
	}
	if len(view.OpenDecisions) > 0 {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), "Open decisions:"); err != nil {
			return err
		}
		for _, decision := range view.OpenDecisions {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "- %s (%s): %s\n", decision.ID, decision.State, decision.Text); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeIDList(cmd *cobra.Command, label string, values []string) error {
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: ", label); err != nil {
		return err
	}
	if len(values) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "none")
		return err
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), strings.Join(values, ", "))
	return err
}
