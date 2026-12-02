// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/pflag"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/client/skillpatch"

	"github.com/spf13/cobra"
)

// skillFlags are the flags that state a skill. Create needs a name and the instructions; update overlays what was
// given on the stored skill, and what is not given keeps its stored value.
type skillFlags struct {
	name, description, scope, instructions, modality, features stringFlag
	instructionsFile, examplesFile                             string
	channels, tools                                            listFlag
	clearExamples, clearFeatures, clearTools                   bool
}

func (s *skillFlags) register(flags *pflag.FlagSet) {
	flags.Var(&s.name, "name", "lower case letters, digits and single hyphens, 1 to 64 characters")
	flags.Var(&s.description, "description", "what the skill is for")
	flags.Var(&s.scope, "scope", "team or personal")
	flags.Var(&s.instructions, "instructions", "what the skill tells the agent to do")
	flags.StringVar(&s.instructionsFile, "instructions-file", "", "read the instructions from this file")
	flags.Var(&s.modality, "modality", "text, voice or both")
	flags.Var(&s.channels, "channel", "a channel the skill is meant for, repeatable; replaces the channels")
	flags.StringVar(&s.examplesFile, "examples-file", "", "a JSON file with a list of example requests")
	flags.Var(&s.features, "features", "context dependency, labels and files as a JSON object")
	flags.Var(&s.tools, "tool", "an MCP tool the skill may use, by tool id (mcp-tool list), repeatable; replaces the tools")
	flags.BoolVar(&s.clearTools, "clear-tools", false, "update: allow no tools")
	flags.BoolVar(&s.clearExamples, "clear-examples", false, "update: remove the examples")
	flags.BoolVar(&s.clearFeatures, "clear-features", false, "update: remove the features")
}

// validate checks what needs no I/O, so a usage error never opens a connection.
func (s *skillFlags) validate(create bool) error {
	if create {
		if !s.name.set || strings.TrimSpace(s.name.value) == "" {
			return errors.New("--name is required")
		}
		if !s.instructions.set && s.instructionsFile == "" {
			return errors.New("the instructions are required: give --instructions or --instructions-file")
		}
	}
	if s.instructions.set && s.instructionsFile != "" {
		return errors.New("give the instructions with --instructions or --instructions-file, not both")
	}
	if s.features.set {
		var object map[string]any
		if err := json.Unmarshal([]byte(s.features.value), &object); err != nil || object == nil {
			return errors.New("--features must be a JSON object")
		}
	}
	if s.clearExamples && s.examplesFile != "" {
		return errors.New("--examples-file cannot be used together with --clear-examples")
	}
	if s.clearFeatures && s.features.set {
		return errors.New("--features cannot be used together with --clear-features")
	}
	if s.clearTools && s.tools.set {
		return errors.New("--tool cannot be used together with --clear-tools")
	}
	return nil
}

// patch reads the files and builds what the flags change.
func (s *skillFlags) patch() (skillpatch.Patch, error) {
	var out skillpatch.Patch
	for _, f := range []struct {
		flag stringFlag
		into **string
	}{{s.name, &out.Name}, {s.description, &out.Description}, {s.scope, &out.Scope}, {s.instructions, &out.Instructions}, {s.modality, &out.Modality}} {
		if f.flag.set {
			v := f.flag.value
			*f.into = &v
		}
	}
	if s.instructionsFile != "" {
		raw, err := os.ReadFile(s.instructionsFile)
		if err != nil {
			return out, fmt.Errorf("read the instructions: %w", err)
		}
		instructions := string(raw)
		out.Instructions = &instructions
	}
	if s.channels.set {
		out.Channels = s.channels.values
	}
	if s.examplesFile != "" {
		if err := readJSONFile(s.examplesFile, &out.Examples); err != nil {
			return out, err
		}
	}
	if s.features.set {
		_ = json.Unmarshal([]byte(s.features.value), &out.Features) // checked by validate
	}
	if s.tools.set {
		out.ToolIDs = s.tools.values
	}
	if s.clearTools {
		out.ToolIDs = []string{}
	}
	if s.clearExamples {
		out.Examples = []string{}
	}
	if s.clearFeatures {
		out.Features = map[string]any{}
	}
	return out, nil
}

func skillDetail(w io.Writer, s *controlplanev1.Skill) error {
	if _, err := fmt.Fprintf(w, "%s  %s\nscope: %s\nversion: %d of %d\nmodality: %s\nchannels: %s\ntools: %s\ndescription: %s\nexamples: %d\n\n%s\n",
		s.GetId(), s.GetName(), s.GetScope(), s.GetVersion(), s.GetVersionCount(), s.GetModality(), strings.Join(s.GetChannels(), ","),
		strings.Join(s.GetToolIds(), ","), s.GetDescription(), len(s.GetExamples()), s.GetInstructions()); err != nil {
		return fmt.Errorf("write skill: %w", err)
	}
	return nil
}

func buildSkillList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var query, scope stringFlag
	var lf listFlags
	output := commandOutput(cmd, "skill list <account-id> [--query Q] [--scope team|personal] [--page-size N] [--page-token T] [--order-by O] [--all] [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.Var(&query, "query", "matches the name or the description")
		f.Var(&scope, "scope", "team or personal")
		lf.register(f, "name, updated_at, created_at or scope")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		size, err := lf.pageSize()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.Skill], error) {
				list, err := c.Skills.ListSkills(ctx, &controlplanev1.ListSkillsRequest{
					AccountId: positional[0], Query: query.value, Scope: scope.value, PageSize: size, PageToken: token, OrderBy: lf.orderBy.value,
				})
				return pageResult[*controlplanev1.Skill]{list.GetSkills(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListSkillsResponse{Skills: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tNAME\tSCOPE\tVERSION\tMODALITY\tCHANNELS")
				for _, s := range list.GetSkills() {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%d\t%s\t%s\n", s.GetId(), s.GetName(), s.GetScope(), s.GetVersion(), s.GetModality(), strings.Join(s.GetChannels(), ","))
				}
				if err := table.Flush(); err != nil {
					return fmt.Errorf("write table: %w", err)
				}
				return pageFooter(w, len(list.GetSkills()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

func buildSkillShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var version stringFlag
	output := commandOutput(cmd, "skill show <account-id> <skill-id> [--version N] [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.Var(&version, "version", "a version number; the current version when empty")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		var number int32
		if version.set {
			n, err := strconv.ParseInt(version.value, 10, 32)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("--version %q is not a whole number of 0 or more", version.value)
			}
			number = int32(n)
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			s, err := c.Skills.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: positional[0], SkillId: positional[1], Version: number})
			if err != nil {
				return err
			}
			return emit(stdout, format, s, func(w io.Writer) error { return skillDetail(w, s) })
		}, nil
	}
}

func buildSkillVersions(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var lf listFlags
	output := commandOutput(cmd, "skill versions <account-id> <skill-id> [--page-size N] [--page-token T] [--order-by version[ asc|desc]] [--all] [-o text|json]", 2)
	{
		f := cmd.Flags()
		lf.register(f, "version, the newest first by default")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		size, err := lf.pageSize()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.SkillVersion], error) {
				list, err := c.Skills.ListSkillVersions(ctx, &controlplanev1.ListSkillVersionsRequest{AccountId: positional[0], SkillId: positional[1], PageSize: size, PageToken: token, OrderBy: lf.orderBy.value})
				return pageResult[*controlplanev1.SkillVersion]{list.GetVersions(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListSkillVersionsResponse{Versions: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tVERSION\tCURRENT\tMODALITY\tCREATED")
				for _, v := range list.GetVersions() {
					current := ""
					if v.GetIsCurrent() {
						current = "current"
					}
					_, _ = fmt.Fprintf(table, "%s\t%d\t%s\t%s\t%s\n", v.GetId(), v.GetVersion(), current, v.GetModality(), formatTime(v.GetCreatedAt()))
				}
				if err := table.Flush(); err != nil {
					return fmt.Errorf("write table: %w", err)
				}
				return pageFooter(w, len(list.GetVersions()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

func buildSkillCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var flags skillFlags
	output := commandOutput(cmd, "skill create <account-id> --name N (--instructions TEXT | --instructions-file PATH) [skill flags] [-o text|json]", 1)
	flags.register(cmd.Flags())
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if err := flags.validate(true); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			patch, err := flags.patch()
			if err != nil {
				return err
			}
			// A new skill starts from nothing.
			spec, err := skillpatch.Merge(&controlplanev1.Skill{}, patch)
			if err != nil {
				return err
			}
			s, err := c.Skills.CreateSkill(ctx, &controlplanev1.CreateSkillRequest{AccountId: positional[0], Spec: spec})
			if err != nil {
				return err
			}
			return emit(stdout, format, s, func(w io.Writer) error { return skillDetail(w, s) })
		}, nil
	}
}

func buildSkillUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var flags skillFlags
	var lock lockFlags
	output := commandOutput(cmd, "skill update <account-id> <skill-id> [skill flags] [--expected-version N | --force] [-o text|json]", 2)
	{
		f := cmd.Flags()
		flags.register(f)
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if err := flags.validate(false); err != nil {
			return nil, err
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			patch, err := flags.patch()
			if err != nil {
				return err
			}
			stored, err := c.Skills.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: positional[0], SkillId: positional[1]})
			if err != nil {
				return err
			}
			spec, err := skillpatch.Merge(stored, patch)
			if err != nil {
				return err
			}
			// The change is built on the version it just read, unless the caller names another or forces.
			expected := lock.named()
			if expected == nil && !lock.force {
				version := stored.GetVersion()
				expected = &version
			}
			s, err := c.Skills.UpdateSkill(ctx, &controlplanev1.UpdateSkillRequest{
				AccountId: positional[0], SkillId: positional[1], Spec: spec, ExpectedVersion: expected, Force: lock.force,
			})
			if err != nil {
				return err
			}
			return emit(stdout, format, s, func(w io.Writer) error { return skillDetail(w, s) })
		}, nil
	}
}

func buildSkillDuplicate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "skill duplicate <account-id> <skill-id> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			s, err := c.Skills.DuplicateSkill(ctx, &controlplanev1.DuplicateSkillRequest{AccountId: positional[0], SkillId: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, s, func(w io.Writer) error { return skillDetail(w, s) })
		}, nil
	}
}

func buildSkillDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	var lock lockFlags
	output := commandOutput(cmd, "skill delete <account-id> <skill-id> --yes [--expected-version N | --force]", 2)
	{
		f := cmd.Flags()
		f.BoolVar(&yes, "yes", false, "confirm that the skill and all its versions are deleted for good")
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("deleting a skill cannot be undone; repeat the command with --yes")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			expected := lock.named()
			if expected == nil && !lock.force {
				stored, err := c.Skills.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: positional[0], SkillId: positional[1]})
				if err != nil {
					return err
				}
				version := stored.GetVersion()
				expected = &version
			}
			if _, err := c.Skills.DeleteSkill(ctx, &controlplanev1.DeleteSkillRequest{AccountId: positional[0], SkillId: positional[1], ExpectedVersion: expected, Force: lock.force}); err != nil {
				return err
			}
			_, err := fmt.Fprintf(stdout, "deleted skill %s\n", positional[1])
			return err
		}, nil
	}
}
