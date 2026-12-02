// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/pflag"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

// mcpServerFlags are the flags that state a server: its name and its contract. Create needs a name; update overlays what
// was given on the stored server, and what is not given keeps its stored value. The address and the credential are the
// binding's: see `mcp-server binding`. There is no flag for a credential: its value goes to the credential intake with
// `mcp-server binding set-credential`, from a variable or a file, and never through the Control API.
type mcpServerFlags struct {
	name, title, description, transport, authType, forward stringFlag
	authConfig                                             listFlag
}

func (s *mcpServerFlags) register(flags *pflag.FlagSet) {
	flags.Var(&s.name, "name", "letters, digits, dots, underscores and hyphens, 1 to 64 characters")
	flags.Var(&s.title, "title", "a display title")
	flags.Var(&s.description, "description", "what the server is for")
	flags.Var(&s.transport, "transport", "streamable_http or sse")
	flags.Var(&s.authType, "auth-type", "none, api_key or basic_auth")
	flags.Var(&s.authConfig, "auth-config", "key=value of the authentication that is not secret (header, username), repeatable; replaces it")
	flags.Var(&s.forward, "forward-user-token", "true or false: forward the token of the calling user to the server")
}

func (s *mcpServerFlags) validate(create bool) error {
	if create {
		if !s.name.set || strings.TrimSpace(s.name.value) == "" {
			return errors.New("--name is required")
		}
	}
	for _, kv := range s.authConfig.values {
		if k, _, ok := strings.Cut(kv, "="); !ok || k == "" {
			return fmt.Errorf("--auth-config %q must be key=value", kv)
		}
	}
	if s.forward.set {
		if _, err := strconv.ParseBool(s.forward.value); err != nil {
			return fmt.Errorf("--forward-user-token %q must be true or false", s.forward.value)
		}
	}
	return nil
}

// overlay writes the flags that were given onto spec.
func (s *mcpServerFlags) overlay(spec *controlplanev1.McpServerSpec) {
	for _, f := range []struct {
		flag stringFlag
		into *string
	}{
		{s.name, &spec.Name},
		{s.title, &spec.Title},
		{s.description, &spec.Description},
		{s.transport, &spec.Transport},
		{s.authType, &spec.AuthType},
	} {
		if f.flag.set {
			*f.into = f.flag.value
		}
	}
	if s.authConfig.set {
		spec.AuthConfig = map[string]string{}
		for _, kv := range s.authConfig.values {
			k, v, _ := strings.Cut(kv, "=") // checked by validate
			spec.AuthConfig[k] = v
		}
	}
	if s.forward.set {
		spec.ForwardUserToken, _ = strconv.ParseBool(s.forward.value) // checked by validate
	}
}

func mcpServerSpecOf(s *controlplanev1.McpServer) *controlplanev1.McpServerSpec {
	return &controlplanev1.McpServerSpec{
		Name: s.GetName(), Title: s.GetTitle(), Description: s.GetDescription(), Transport: s.GetTransport(),
		AuthType: s.GetAuthType(), AuthConfig: s.GetAuthConfig(), ForwardUserToken: s.GetForwardUserToken(),
	}
}

func mcpServerDetail(w io.Writer, s *controlplanev1.McpServer) error {
	archived := ""
	if s.GetArchivedAt() != nil {
		archived = "\narchived: " + formatTime(s.GetArchivedAt())
	}
	if _, err := fmt.Fprintf(w, "%s  %s\ntitle: %s\ndescription: %s\ntransport: %s\nauth: %s\nforward user token: %t\nversion: %d\ntools: %d\nbound in: %s\nlast synced: %s%s\n",
		s.GetId(), s.GetName(), s.GetTitle(), s.GetDescription(), s.GetTransport(), s.GetAuthType(), s.GetForwardUserToken(),
		s.GetVersion(), s.GetToolCount(), strings.Join(s.GetEnvironments(), ", "), formatTime(s.GetLastSyncedAt()), archived); err != nil {
		return fmt.Errorf("write MCP server: %w", err)
	}
	return nil
}

func mcpToolTable(w io.Writer, tools []*controlplanev1.McpTool) error {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "ID\tNAME\tVERSION\tAPPROVAL\tDESCRIPTION")
	for _, t := range tools {
		approval := ""
		if t.GetNeedsApproval() {
			approval = "needs approval"
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\tv%d\t%s\t%s\n", t.GetId(), t.GetName(), t.GetVersion(), approval, t.GetDescription())
	}
	if err := table.Flush(); err != nil {
		return fmt.Errorf("write table: %w", err)
	}
	return nil
}

// mcpServerVersion returns the version a change names, or nil for force alone. When neither flag was given it reads the
// server now, so that the change is built on what the command just saw.
func mcpServerVersion(ctx context.Context, c platformClients, lock *lockFlags, account, server string) (*int32, error) {
	if expected := lock.named(); expected != nil || lock.force {
		return expected, nil
	}
	stored, err := c.McpServers.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: account, ServerId: server})
	if err != nil {
		return nil, err
	}
	v := stored.GetVersion()
	return &v, nil
}

func buildMcpServerList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var archived bool
	var query stringFlag
	var lf listFlags
	output := commandOutput(cmd, "mcp-server list <account-id> [--include-archived] [--query Q] [--page-size N] [--page-token T] [--order-by O] [--all] [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.BoolVar(&archived, "include-archived", false, "also list archived servers")
		f.Var(&query, "query", "matches the name or the description")
		lf.register(f, "name, updated_at or created_at")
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
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.McpServer], error) {
				list, err := c.McpServers.ListMcpServers(ctx, &controlplanev1.ListMcpServersRequest{AccountId: positional[0], IncludeArchived: archived, Query: query.value, PageSize: size, PageToken: token, OrderBy: lf.orderBy.value})
				return pageResult[*controlplanev1.McpServer]{list.GetServers(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListMcpServersResponse{Servers: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tNAME\tTRANSPORT\tTOOLS\tVERSION\tBOUND IN")
				for _, s := range list.GetServers() {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%d\t%d\t%s\n", s.GetId(), s.GetName(), s.GetTransport(), s.GetToolCount(), s.GetVersion(), strings.Join(s.GetEnvironments(), ","))
				}
				if err := table.Flush(); err != nil {
					return fmt.Errorf("write table: %w", err)
				}
				return pageFooter(w, len(list.GetServers()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

// serverCommand builds the commands that take an account and a server and print the server they get back.
func serverCommand(usage string, call func(ctx context.Context, c platformClients, account, server string) (*controlplanev1.McpServer, error)) commandBuilder[platformInvocation] {
	return func(cmd *cobra.Command) argumentBuilder[platformInvocation] {
		output := commandOutput(cmd, usage, 2)
		return func(positional []string) (platformInvocation, error) {
			format, err := output()
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context, c platformClients, stdout io.Writer) error {
				s, err := call(ctx, c, positional[0], positional[1])
				if err != nil {
					return err
				}
				return emit(stdout, format, s, func(w io.Writer) error { return mcpServerDetail(w, s) })
			}, nil
		}
	}
}

// lockedServerCommand builds the commands that change the state of a server and name the version they were built on.
func lockedServerCommand(path string, call func(ctx context.Context, c platformClients, account, server string, expected *int32, force bool) (*controlplanev1.McpServer, error)) commandBuilder[platformInvocation] {
	return func(cmd *cobra.Command) argumentBuilder[platformInvocation] {
		var lock lockFlags
		output := commandOutput(cmd, path+" <account-id> <server-id> [--expected-version N | --force] [-o text|json]", 2)
		lock.register(cmd.Flags())
		return func(positional []string) (platformInvocation, error) {
			format, err := output()
			if err != nil {
				return nil, err
			}
			if err := lock.validate(); err != nil {
				return nil, err
			}
			return func(ctx context.Context, c platformClients, stdout io.Writer) error {
				expected, err := mcpServerVersion(ctx, c, &lock, positional[0], positional[1])
				if err != nil {
					return err
				}
				s, err := call(ctx, c, positional[0], positional[1], expected, lock.force)
				if err != nil {
					return err
				}
				return emit(stdout, format, s, func(w io.Writer) error { return mcpServerDetail(w, s) })
			}, nil
		}
	}
}

var (
	buildMcpServerShow = serverCommand("mcp-server show <account-id> <server-id> [-o text|json]",
		func(ctx context.Context, c platformClients, a, s string) (*controlplanev1.McpServer, error) {
			return c.McpServers.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: a, ServerId: s})
		})
	buildMcpServerArchive = lockedServerCommand("mcp-server archive",
		func(ctx context.Context, c platformClients, a, s string, expected *int32, force bool) (*controlplanev1.McpServer, error) {
			return c.McpServers.ArchiveMcpServer(ctx, &controlplanev1.ArchiveMcpServerRequest{AccountId: a, ServerId: s, ExpectedVersion: expected, Force: force})
		})
	buildMcpServerUnarchive = lockedServerCommand("mcp-server unarchive",
		func(ctx context.Context, c platformClients, a, s string, expected *int32, force bool) (*controlplanev1.McpServer, error) {
			return c.McpServers.UnarchiveMcpServer(ctx, &controlplanev1.UnarchiveMcpServerRequest{AccountId: a, ServerId: s, ExpectedVersion: expected, Force: force})
		})
)

func buildMcpServerCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var flags mcpServerFlags
	var (
		url         stringFlag
		environment string
	)
	output := commandOutput(cmd, "mcp-server create <account-id> --name N --url URL (--environment ENV | --all-environments) [--transport T] [--auth-type A] [--auth-config k=v] [-o text|json]   (then: mcp-server binding set-credential)", 1)
	{
		f := cmd.Flags()
		flags.register(f)
		f.Var(&url, "url", "the address of the server in the first binding; https unless the operator allows http")
		environmentFlag(&environment)(f)
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if err := flags.validate(true); err != nil {
			return nil, err
		}
		if !url.set || strings.TrimSpace(url.value) == "" {
			return nil, errors.New("--url is required: a server is created with its first binding")
		}
		if environment == "" {
			return nil, errors.New("--environment or --all-environments is required: the first binding says where it applies")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			spec := &controlplanev1.McpServerSpec{}
			flags.overlay(spec)
			initial := &controlplanev1.McpBindingSpec{Environment: environment, Url: url.value}
			s, err := c.McpServers.CreateMcpServer(ctx, &controlplanev1.CreateMcpServerRequest{AccountId: positional[0], Spec: spec, InitialBinding: initial})
			if err != nil {
				return err
			}
			return emit(stdout, format, s, func(w io.Writer) error { return mcpServerDetail(w, s) })
		}, nil
	}
}

func buildMcpServerUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var flags mcpServerFlags
	var lock lockFlags
	output := commandOutput(cmd, "mcp-server update <account-id> <server-id> [server flags] [--expected-version N | --force] [-o text|json]", 2)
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
			stored, err := c.McpServers.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: positional[0], ServerId: positional[1]})
			if err != nil {
				return err
			}
			spec := mcpServerSpecOf(stored)
			flags.overlay(spec)
			// The change was built on the server just read, unless the caller says on which version it was decided.
			expected := new(stored.GetVersion())
			if named := lock.named(); named != nil {
				expected = named
			} else if lock.force {
				expected = nil
			}
			s, err := c.McpServers.UpdateMcpServer(ctx, &controlplanev1.UpdateMcpServerRequest{
				AccountId: positional[0], ServerId: positional[1], Spec: spec, ExpectedVersion: expected, Force: lock.force,
			})
			if err != nil {
				return err
			}
			return emit(stdout, format, s, func(w io.Writer) error { return mcpServerDetail(w, s) })
		}, nil
	}
}

func buildMcpServerDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	var lock lockFlags
	output := commandOutput(cmd, "mcp-server delete <account-id> <server-id> --yes [--expected-version N | --force]", 2)
	{
		f := cmd.Flags()
		f.BoolVar(&yes, "yes", false, "confirm that the server, its bindings, its tools and their credentials are deleted for good")
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("deleting an MCP server cannot be undone (archive it to keep its history); repeat the command with --yes")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			expected, err := mcpServerVersion(ctx, c, &lock, positional[0], positional[1])
			if err != nil {
				return err
			}
			if _, err := c.McpServers.DeleteMcpServer(ctx, &controlplanev1.DeleteMcpServerRequest{AccountId: positional[0], ServerId: positional[1], ExpectedVersion: expected, Force: lock.force}); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "deleted MCP server %s\n", positional[1])
			return err
		}, nil
	}
}

func buildMcpServerSyncTools(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var environment string
	output := commandOutput(cmd, "mcp-server sync-tools <account-id> <server-id> [--environment ENV] [-o text|json]", 2)
	environmentFlag(&environment)(cmd.Flags())
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			list, err := c.McpServers.SyncMcpServerTools(ctx, &controlplanev1.SyncMcpServerToolsRequest{AccountId: positional[0], ServerId: positional[1], Environment: environment})
			if err != nil {
				return err
			}
			return emit(stdout, format, list, func(w io.Writer) error { return mcpToolTable(w, list.GetTools()) })
		}, nil
	}
}

func buildMcpToolList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var query stringFlag
	var lf listFlags
	output := commandOutput(cmd, "mcp-tool list <account-id> <server-id> [--query Q] [--page-size N] [--page-token T] [--order-by name[ asc|desc]] [--all] [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.Var(&query, "query", "matches the name, the title or the description")
		lf.register(f, "name")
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
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.McpTool], error) {
				list, err := c.McpServers.ListMcpTools(ctx, &controlplanev1.ListMcpToolsRequest{AccountId: positional[0], ServerId: positional[1], Query: query.value, PageSize: size, PageToken: token, OrderBy: lf.orderBy.value})
				return pageResult[*controlplanev1.McpTool]{list.GetTools(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListMcpToolsResponse{Tools: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				if err := mcpToolTable(w, list.GetTools()); err != nil {
					return err
				}
				return pageFooter(w, len(list.GetTools()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

func buildMcpToolShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "mcp-tool show <account-id> <tool-id> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			t, err := c.McpServers.GetMcpTool(ctx, &controlplanev1.GetMcpToolRequest{AccountId: positional[0], ToolId: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, t, func(w io.Writer) error {
				input, _ := json.Marshal(t.GetInputSchema().AsMap())
				removed := ""
				if t.GetRemovedAt() != nil {
					removed = "\nremoved: " + formatTime(t.GetRemovedAt()) + " (its server no longer offers it)"
				}
				_, err := fmt.Fprintf(w, "%s  %s\nserver: %s\nversion: %d\nneeds approval: %t\ndescription: %s\ninput schema: %s%s\n",
					t.GetId(), t.GetName(), t.GetServerName(), t.GetVersion(), t.GetNeedsApproval(), t.GetDescription(), input, removed)
				return err
			})
		}, nil
	}
}

func buildMcpToolCall(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var arguments stringFlag
	var argumentsFile string
	var (
		confirm     bool
		environment string
	)
	output := commandOutput(cmd, "mcp-tool call <account-id> <tool-id> [--environment ENV] [--arguments JSON | --arguments-file PATH] [--confirm] [-o text|json]", 2)
	{
		f := cmd.Flags()
		environmentFlag(&environment)(f)
		f.Var(&arguments, "arguments", "the arguments of the tool as a JSON object")
		f.StringVar(&argumentsFile, "arguments-file", "", "read the arguments of the tool from this JSON file")
		f.BoolVar(&confirm, "confirm", false, "confirm a tool that needs approval; without it such a tool is not run")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if arguments.set && argumentsFile != "" {
			return nil, errors.New("give the arguments with --arguments or --arguments-file, not both")
		}
		if arguments.set {
			var object map[string]any
			if err := json.Unmarshal([]byte(arguments.value), &object); err != nil || object == nil {
				return nil, errors.New("--arguments must be a JSON object")
			}
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			object := map[string]any{}
			switch {
			case arguments.set:
				_ = json.Unmarshal([]byte(arguments.value), &object) // checked above
			case argumentsFile != "":
				if err := readJSONFile(argumentsFile, &object); err != nil {
					return err
				}
			}
			callArgs, err := structpb.NewStruct(object)
			if err != nil {
				return fmt.Errorf("the arguments cannot be sent: %w", err)
			}
			att, err := c.McpServers.CallMcpTool(ctx, &controlplanev1.CallMcpToolRequest{AccountId: positional[0], ToolId: positional[1], Arguments: callArgs, Confirm: confirm, Environment: environment})
			if err != nil {
				return err
			}
			return emit(stdout, format, att, func(w io.Writer) error {
				if _, err := fmt.Fprintf(w, "attempt %s: %s\n", att.GetId(), att.GetStatus()); err != nil {
					return err //nolint:wrapcheck // a write error
				}
				if att.GetStatus() == "UNKNOWN" {
					if _, err := fmt.Fprintln(w, "the outcome is not known: the tool may have run"); err != nil {
						return err //nolint:wrapcheck // a write error
					}
				}
				if att.GetError() != "" {
					if _, err := fmt.Fprintf(w, "error: %s\n", att.GetError()); err != nil {
						return err //nolint:wrapcheck // a write error
					}
				}
				if att.GetResult() != nil {
					result, _ := json.Marshal(att.GetResult().AsMap())
					_, err := fmt.Fprintf(w, "result: %s\n", result)
					return err //nolint:wrapcheck // a write error
				}
				return nil
			})
		}, nil
	}
}
