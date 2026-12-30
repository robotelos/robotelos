// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package main implements repository-local architecture and agent tooling.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/agentinit"
)

func newAgentInitCommand(rootDir *string) *cobra.Command {
	var agents []string
	var dryRun, asJSON, adopt, detect, diff bool
	command := &cobra.Command{
		Use:   "init",
		Short: "Install repository-local Robotelos coding-agent instructions and skills",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if diff && (!dryRun || detect) {
				return errors.New("--diff requires --dry-run without --detect")
			}
			if detect {
				candidates, err := agentinit.DetectCandidates(*rootDir)
				if err != nil {
					return err
				}
				status, err := agentinit.Status(*rootDir)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd.OutOrStdout(), map[string]any{"candidates": candidates, "installed": status.Installed})
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "candidate profiles already present: %s\n", strings.Join(profileNames(candidates), ", "))
				return err
			}
			profiles, err := parseAgentProfiles(agents)
			if err != nil {
				return err
			}
			var report agentinit.Report
			if dryRun {
				report, err = agentinit.PreviewInstall(*rootDir, profiles, adopt, diff)
			} else {
				report, err = agentinit.Install(*rootDir, profiles, adopt)
			}
			if err != nil {
				if asJSON {
					_ = writeJSON(cmd.OutOrStdout(), report)
				}
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), report)
			}
			return writeAgentReport(cmd.OutOrStdout(), report, dryRun)
		},
	}
	command.Flags().StringArrayVar(&agents, "agent", nil, "coding-agent profile: codex, claude-code, copilot, or all (repeatable)")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "show planned file changes without writing")
	command.Flags().BoolVar(&diff, "diff", false, "include before and proposed after content for managed files and blocks")
	command.Flags().BoolVar(&asJSON, "json", false, "emit machine-readable JSON")
	command.Flags().BoolVar(&adopt, "adopt", false, "adopt pre-existing exact managed files into the manifest")
	command.Flags().BoolVar(&detect, "detect", false, "report repository-local candidate profiles without installing")
	return command
}

func newAgentSkillsCommand(rootDir *string) *cobra.Command {
	command := &cobra.Command{Use: "skills", Short: "Inspect and maintain repository-local coding-agent skills"}
	command.AddCommand(newAgentSkillsListCommand())
	command.AddCommand(newAgentSkillsStatusCommand(rootDir))
	command.AddCommand(newAgentSkillsUpdateCommand(rootDir))
	command.AddCommand(newAgentSkillsRemoveCommand(rootDir))
	return command
}

func newAgentSkillsListCommand() *cobra.Command {
	var asJSON bool
	command := &cobra.Command{
		Use: "list", Short: "List the canonical development skill bundle", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result := []map[string]string{{"name": "robotelos-issue-workflow", "version": agentinit.BundleVersion, "description": "Plan, implement, verify and resume issue work from the canonical GitHub plan."}}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), result)
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "robotelos-issue-workflow %s\n", agentinit.BundleVersion)
			return err
		},
	}
	command.Flags().BoolVar(&asJSON, "json", false, "emit machine-readable JSON")
	return command
}

func newAgentSkillsStatusCommand(rootDir *string) *cobra.Command {
	var asJSON bool
	command := &cobra.Command{
		Use: "status", Short: "Report installed profiles, missing files and managed drift", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			status, err := agentinit.Status(*rootDir)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), status)
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "installed: %t\nbundle version: %s\nprofiles: %s\nmissing files: %s\ndrifted files: %s\n", status.Installed, status.BundleVersion, strings.Join(profileNames(status.Profiles), ", "), strings.Join(status.Missing, ", "), strings.Join(status.Drifted, ", ")); err != nil {
				return err
			}
			return nil
		},
	}
	command.Flags().BoolVar(&asJSON, "json", false, "emit machine-readable JSON")
	return command
}

func newAgentSkillsUpdateCommand(rootDir *string) *cobra.Command {
	var dryRun, asJSON, adopt, diff bool
	command := &cobra.Command{
		Use: "update", Short: "Update eligible unmodified managed skills", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if diff && !dryRun {
				return errors.New("--diff requires --dry-run")
			}
			var report agentinit.Report
			var err error
			if dryRun {
				report, err = agentinit.PreviewUpdate(*rootDir, adopt, diff)
			} else {
				report, err = agentinit.Update(*rootDir, adopt)
			}
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), report)
			}
			return writeAgentReport(cmd.OutOrStdout(), report, dryRun)
		},
	}
	command.Flags().BoolVar(&dryRun, "dry-run", false, "show planned file changes without writing")
	command.Flags().BoolVar(&diff, "diff", false, "include before and proposed after content for managed files and blocks")
	command.Flags().BoolVar(&asJSON, "json", false, "emit machine-readable JSON")
	command.Flags().BoolVar(&adopt, "adopt", false, "adopt pre-existing exact managed files into the manifest")
	return command
}

func newAgentSkillsRemoveCommand(rootDir *string) *cobra.Command {
	return &cobra.Command{
		Use: "remove", Short: "Remove only unmodified files owned by this installer", Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error { return agentinit.Remove(*rootDir) },
	}
}

type doctorReport struct {
	SkillsInstalled bool     `json:"skillsInstalled"`
	BundleVersion   string   `json:"bundleVersion,omitempty"`
	Profiles        []string `json:"profiles"`
	MissingFiles    []string `json:"missingFiles,omitempty"`
	DriftedFiles    []string `json:"driftedFiles,omitempty"`
	CLIAvailable    bool     `json:"cliAvailable"`
	GHAvailable     bool     `json:"ghAvailable"`
	GHAuthenticated bool     `json:"ghAuthenticated"`
}

// githubReachable reads the rate limit through gh. gh refuses the call without a token and GitHub refuses
// an invalid one. "gh auth status" is no substitute: it calls the working token of a cloud session invalid.
func githubReachable(ctx context.Context, ghPath string) bool {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, ghPath, "api", "rate_limit").Run() == nil // #nosec G204 -- gh comes from exec.LookPath
}

func newAgentDoctorCommand(rootDir *string) *cobra.Command {
	var asJSON bool
	command := &cobra.Command{
		Use: "doctor", Short: "Check installed agent instructions, CLI and optional GitHub CLI auth", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			status, err := agentinit.Status(*rootDir)
			if err != nil {
				return err
			}
			_, cliErr := exec.LookPath("robotelos-arc")
			if cliErr != nil {
				if _, err := os.Stat(filepath.Join(*rootDir, "cmd", "robotelos-arc", "main.go")); err == nil {
					if _, err := os.Stat(filepath.Join(*rootDir, "go.mod")); err == nil {
						cliErr = nil
					}
				}
			}
			ghPath, ghErr := exec.LookPath("gh")
			authenticated := false
			if ghErr == nil {
				authenticated = githubReachable(cmd.Context(), ghPath)
			}
			profiles := make([]string, 0, len(status.Profiles))
			for _, profile := range status.Profiles {
				profiles = append(profiles, string(profile))
			}
			report := doctorReport{
				SkillsInstalled: status.Installed, BundleVersion: status.BundleVersion, Profiles: profiles,
				MissingFiles: status.Missing, DriftedFiles: status.Drifted,
				CLIAvailable: cliErr == nil, GHAvailable: ghErr == nil, GHAuthenticated: authenticated,
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), report)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "skills installed: %t\nCLI available: %t\ngh available: %t\ngh authenticated: %t\n", report.SkillsInstalled, report.CLIAvailable, report.GHAvailable, report.GHAuthenticated)
			return err
		},
	}
	command.Flags().BoolVar(&asJSON, "json", false, "emit machine-readable JSON")
	return command
}

func parseAgentProfiles(raw []string) ([]agentinit.Profile, error) {
	if len(raw) == 1 && raw[0] == "all" {
		return []agentinit.Profile{agentinit.ProfileCodex, agentinit.ProfileClaudeCode, agentinit.ProfileCopilot}, nil
	}
	profiles := make([]agentinit.Profile, 0, len(raw))
	for _, value := range raw {
		if value == "all" {
			return nil, errors.New("--agent all cannot be combined with other --agent values")
		}
		profiles = append(profiles, agentinit.Profile(value))
	}
	return profiles, nil
}

func profileNames(profiles []agentinit.Profile) []string {
	result := make([]string, len(profiles))
	for index, profile := range profiles {
		result[index] = string(profile)
	}
	return result
}

func writeAgentReport(output io.Writer, report agentinit.Report, dryRun bool) error {
	label := "installed"
	if dryRun {
		label = "dry-run"
	}
	if _, err := fmt.Fprintf(output, "agent skill %s: %d change(s), %d conflict(s)\n", label, report.Changed, report.Conflicts); err != nil {
		return err
	}
	for _, change := range report.Changes {
		line := fmt.Sprintf("%s %s", change.Action, change.Path)
		if change.Reason != "" {
			line += ": " + change.Reason
		}
		if _, err := fmt.Fprintln(output, line); err != nil {
			return err
		}
		if change.Diff != nil {
			if err := writeAgentDiff(output, *change.Diff); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeAgentDiff(output io.Writer, diff agentinit.ContentDiff) error {
	var before []string
	if diff.Before != nil {
		before = contentLines(*diff.Before)
	}
	after := contentLines(diff.After)
	// Drop unchanged leading and trailing lines before printing the changed region.
	for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
		before, after = before[1:], after[1:]
	}
	for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
		before, after = before[:len(before)-1], after[:len(after)-1]
	}
	for _, line := range before {
		if _, err := fmt.Fprintf(output, "  - %q\n", line); err != nil {
			return err
		}
	}
	for _, line := range after {
		if _, err := fmt.Fprintf(output, "  + %q\n", line); err != nil {
			return err
		}
	}
	return nil
}

func contentLines(content string) []string {
	var lines []string
	for line := range strings.SplitAfterSeq(content, "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func writeJSON(output io.Writer, value any) error {
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("encode JSON output: %w", err)
	}
	return nil
}
