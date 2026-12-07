// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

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
