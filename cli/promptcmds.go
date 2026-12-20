// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"text/tabwriter"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

func readJSONFile(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	return nil
}

func promptDetail(w io.Writer, p *controlplanev1.Prompt) error {
	if _, err := fmt.Fprintf(w, "%s  %s\ntype: %s\nscope: %s\nversion: %d of %d\ndescription: %s\noutput: %s\n\n%s\n",
		p.GetId(), p.GetName(), p.GetPromptType(), p.GetScope(), p.GetVersion(), p.GetVersionCount(), p.GetDescription(), p.GetOutputMode(), p.GetContent()); err != nil {
		return fmt.Errorf("write prompt: %w", err)
	}
	return nil
}

func buildPromptList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var query, scope, promptType stringFlag
	var lf listFlags
	output := commandOutput(cmd, "prompt list <account-id> [--query Q] [--scope team|personal] [--type chat|completion|personality] [--page-size N] [--page-token T] [--order-by O] [--all] [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.Var(&query, "query", "matches the name or the description")
		f.Var(&scope, "scope", "team or personal")
		f.Var(&promptType, "type", "chat, completion or personality")
		lf.register(f, "name, updated_at, created_at, prompt_type or scope")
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
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.Prompt], error) {
				list, err := c.Prompts.ListPrompts(ctx, &controlplanev1.ListPromptsRequest{
					AccountId: positional[0], Query: query.value, Scope: scope.value, PromptType: promptType.value, PageSize: size, PageToken: token, OrderBy: lf.orderBy.value,
				})
				return pageResult[*controlplanev1.Prompt]{list.GetPrompts(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListPromptsResponse{Prompts: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tNAME\tTYPE\tSCOPE\tVERSION\tOUTPUT")
				for _, p := range list.GetPrompts() {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%d\t%s\n", p.GetId(), p.GetName(), p.GetPromptType(), p.GetScope(), p.GetVersion(), p.GetOutputMode())
				}
				if err := table.Flush(); err != nil {
					return fmt.Errorf("write table: %w", err)
				}
				return pageFooter(w, len(list.GetPrompts()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

func buildPromptShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var version stringFlag
	output := commandOutput(cmd, "prompt show <account-id> <prompt-id> [--version N] [-o text|json]", 2)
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
			p, err := c.Prompts.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: positional[0], PromptId: positional[1], Version: number})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, func(w io.Writer) error { return promptDetail(w, p) })
		}, nil
	}
}

func buildPromptVersions(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var lf listFlags
	output := commandOutput(cmd, "prompt versions <account-id> <prompt-id> [--page-size N] [--page-token T] [--order-by version[ asc|desc]] [--all] [-o text|json]", 2)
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
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.PromptVersion], error) {
				list, err := c.Prompts.ListPromptVersions(ctx, &controlplanev1.ListPromptVersionsRequest{AccountId: positional[0], PromptId: positional[1], PageSize: size, PageToken: token, OrderBy: lf.orderBy.value})
				return pageResult[*controlplanev1.PromptVersion]{list.GetVersions(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListPromptVersionsResponse{Versions: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tVERSION\tCURRENT\tOUTPUT\tCREATED")
				for _, v := range list.GetVersions() {
					current := ""
					if v.GetIsCurrent() {
						current = "current"
					}
					_, _ = fmt.Fprintf(table, "%s\t%d\t%s\t%s\t%s\n", v.GetId(), v.GetVersion(), current, v.GetOutputMode(), formatTime(v.GetCreatedAt()))
				}
				if err := table.Flush(); err != nil {
					return fmt.Errorf("write table: %w", err)
				}
				return pageFooter(w, len(list.GetVersions()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

func buildPromptDuplicate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "prompt duplicate <account-id> <prompt-id> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			p, err := c.Prompts.DuplicatePrompt(ctx, &controlplanev1.DuplicatePromptRequest{AccountId: positional[0], PromptId: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, func(w io.Writer) error { return promptDetail(w, p) })
		}, nil
	}
}

// readProtoJSONFile reads a protobuf message from a JSON file with the JSON names (displayName) or the proto names
// (display_name). Unlike readJSONFile it refuses a key the message does not have, so a misspelled field is not
// silently dropped.
func readProtoJSONFile(path string, into proto.Message) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := protojson.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s is not valid %s JSON: %w", path, into.ProtoReflect().Descriptor().Name(), err)
	}
	return nil
}

// removedCommands makes `<noun> create`, `<noun> update` and `<noun> delete` fail with a pointer to apply or delete
// instead of a complaint about the first flag of the old command. A flag error on the group itself is replaced only when
// the first word before the flag was one of them; any other unknown flag stays an error. kind is the kind of the file
// that replaces create and update, deleteKind the KIND of `robotelos delete KIND NAME`. With readsGone, `<noun> list` and
// `<noun> show` are gone too and point to `robotelos get`.
func removedCommands(group *cobra.Command, noun, kind, deleteKind string, readsGone bool) {
	removed := func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		switch args[0] {
		case "create", "update":
			return fmt.Errorf("unknown command %q for %q: %ss are written by file; put the %s in a %s file and run \"robotelos apply -f FILE\"", args[0], cmd.CommandPath(), noun, noun, kind)
		case "delete":
			return fmt.Errorf("unknown command %q for %q: delete by name with \"robotelos delete %s NAME\"", args[0], cmd.CommandPath(), deleteKind)
		case "list":
			if readsGone {
				return fmt.Errorf("unknown command %q for %q: list with \"robotelos get %ss\"", args[0], cmd.CommandPath(), deleteKind)
			}
		case "show":
			if readsGone {
				return fmt.Errorf("unknown command %q for %q: read one by name with \"robotelos get %s NAME\"", args[0], cmd.CommandPath(), deleteKind)
			}
		}
		return nil
	}
	group.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		if cmd == group {
			if removedErr := removed(cmd, cmd.Flags().Args()); removedErr != nil {
				return removedErr
			}
		}
		return err
	})
	group.Args = func(cmd *cobra.Command, args []string) error {
		if err := removed(cmd, args); err != nil {
			return err
		}
		return cobra.NoArgs(cmd, args)
	}
}
