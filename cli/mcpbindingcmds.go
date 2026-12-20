// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/pflag"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

// The commands of a binding: how an MCP server is reached in one environment. The address is stated here, and the
// credential goes to the credential intake from a variable or a file, never through the Control API and never as an
// argument. --environment is dev when it is not given.

// environmentFlag registers --environment (dev, stg or prod) and --all-environments (the default binding, which applies
// to every environment without a binding of its own and has one credential for all of them). Commands that read or
// call take dev when neither is given; a command that creates a binding demands one.
func environmentFlag(into *string) func(*pflag.FlagSet) {
	return func(f *pflag.FlagSet) {
		f.Func("environment", "dev, stg or prod (dev when not given, except where a binding is created)", func(v string) error {
			if *into == "all" {
				return errors.New("--environment and --all-environments exclude each other")
			}
			*into = v
			return nil
		})
		f.BoolFunc("all-environments", "the default binding: it applies to every environment without a binding of its own, with one credential for all of them", func(string) error {
			if *into != "" {
				return errors.New("--environment and --all-environments exclude each other")
			}
			*into = "all"
			return nil
		})
	}
}

func orDev(environment string) string {
	if environment == "" {
		return "dev"
	}
	return environment
}

func mcpBindingDetail(w io.Writer, b *controlplanev1.McpBinding) error {
	credential := "none"
	if b.GetHasCredential() {
		credential = "stored"
	}
	health := "not checked"
	if b.HealthPercentage != nil {
		health = fmt.Sprintf("%d%%", b.GetHealthPercentage())
	}
	if _, err := fmt.Fprintf(w, "%s  server %s in %s\nurl: %s\nsecret ref: %s\ncredential: %s\nstatus: %s (%s)\nversion: %d\n",
		b.GetId(), b.GetServerId(), b.GetEnvironment(), b.GetUrl(), b.GetSecretRef(), credential, b.GetStatus(), health, b.GetVersion()); err != nil {
		return fmt.Errorf("write MCP binding: %w", err)
	}
	return nil
}

func buildMcpServerCheckHealth(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var environment string
	output := commandOutput(cmd, "mcp-server check-health <account-id> <server-id> [--environment ENV] [-o text|json]", 2)
	environmentFlag(&environment)(cmd.Flags())
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			b, err := c.McpServers.CheckMcpServerHealth(ctx, &controlplanev1.CheckMcpServerHealthRequest{AccountId: positional[0], ServerId: positional[1], Environment: environment})
			if err != nil {
				return err
			}
			return emit(stdout, format, b, func(w io.Writer) error { return mcpBindingDetail(w, b) })
		}, nil
	}
}

func buildMcpBindingList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "mcp-server binding list <account-id> <server-id> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			list, err := c.McpServers.ListMcpBindings(ctx, &controlplanev1.ListMcpBindingsRequest{AccountId: positional[0], ServerId: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "BINDING\tVERSION\tSTATUS\tCREDENTIAL\tURL")
				for _, b := range list.GetBindings() {
					_, _ = fmt.Fprintf(table, "%s\t%d\t%s\t%t\t%s\n", b.GetEnvironment(), b.GetVersion(), b.GetStatus(), b.GetHasCredential(), b.GetUrl())
				}
				_, _ = fmt.Fprintln(table, "\nENVIRONMENT\tAPPLIES\tBINDING VERSION\t\t")
				for _, r := range list.GetResolutions() {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%d\t\t\n", r.GetEnvironment(), r.GetVia(), r.GetBindingVersion())
				}
				return table.Flush()
			})
		}, nil
	}
}

func buildMcpBindingShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var environment string
	output := commandOutput(cmd, "mcp-server binding show <account-id> <server-id> [--environment ENV] [-o text|json]", 2)
	environmentFlag(&environment)(cmd.Flags())
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			b, err := c.McpServers.GetMcpBinding(ctx, &controlplanev1.GetMcpBindingRequest{AccountId: positional[0], ServerId: positional[1], Environment: orDev(environment)})
			if err != nil {
				return err
			}
			return emit(stdout, format, b, func(w io.Writer) error { return mcpBindingDetail(w, b) })
		}, nil
	}
}

// buildMcpBindingCreate binds a server in an environment it is not bound in.
func buildMcpBindingCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var environment, url string
	output := commandOutput(cmd, "mcp-server binding create <account-id> <server-id> --url URL (--environment ENV | --all-environments) [-o text|json]   (then: mcp-server binding set-credential)", 2)
	{
		f := cmd.Flags()
		environmentFlag(&environment)(f)
		f.StringVar(&url, "url", "", "the address of the server in this environment; https unless the operator allows http")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(url) == "" {
			return nil, errors.New("--url is required")
		}
		if environment == "" {
			return nil, errors.New("--environment or --all-environments is required: a binding says where it applies")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			b, err := c.McpServers.CreateMcpBinding(ctx, &controlplanev1.CreateMcpBindingRequest{
				AccountId: positional[0], ServerId: positional[1],
				Binding: &controlplanev1.McpBindingSpec{Environment: environment, Url: url},
			})
			if err != nil {
				return err
			}
			return emit(stdout, format, b, func(w io.Writer) error { return mcpBindingDetail(w, b) })
		}, nil
	}
}

// buildMcpBindingUpdate changes the address of a binding, on the version just read unless the caller names one or forces.
func buildMcpBindingUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var (
		environment, url string
		lock             lockFlags
	)
	output := commandOutput(cmd, "mcp-server binding update <account-id> <server-id> --url URL [--environment ENV] [--expected-version N | --force] [-o text|json]", 2)
	{
		f := cmd.Flags()
		environmentFlag(&environment)(f)
		f.StringVar(&url, "url", "", "the new address of the server in this environment")
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(url) == "" {
			return nil, errors.New("--url is required")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			env := orDev(environment)
			expected := lock.named()
			if expected == nil && !lock.force {
				stored, err := c.McpServers.GetMcpBinding(ctx, &controlplanev1.GetMcpBindingRequest{AccountId: positional[0], ServerId: positional[1], Environment: env})
				if err != nil {
					return err
				}
				expected = new(stored.GetVersion())
			}
			b, err := c.McpServers.UpdateMcpBinding(ctx, &controlplanev1.UpdateMcpBindingRequest{
				AccountId: positional[0], ServerId: positional[1],
				Environment: env, Url: url, ExpectedVersion: expected, Force: lock.force,
			})
			if err != nil {
				return err
			}
			return emit(stdout, format, b, func(w io.Writer) error { return mcpBindingDetail(w, b) })
		}, nil
	}
}

func buildMcpBindingDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var (
		yes         bool
		environment string
		lock        lockFlags
	)
	output := commandOutput(cmd, "mcp-server binding delete <account-id> <server-id> [--environment ENV] --yes [--expected-version N | --force]", 2)
	{
		f := cmd.Flags()
		environmentFlag(&environment)(f)
		f.BoolVar(&yes, "yes", false, "confirm that the binding, its versions and its credential are deleted for good")
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("deleting a binding cannot be undone; repeat the command with --yes")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			env := orDev(environment)
			expected := lock.named()
			if expected == nil && !lock.force {
				stored, err := c.McpServers.GetMcpBinding(ctx, &controlplanev1.GetMcpBindingRequest{AccountId: positional[0], ServerId: positional[1], Environment: env})
				if err != nil {
					return err
				}
				expected = new(stored.GetVersion())
			}
			if _, err := c.McpServers.DeleteMcpBinding(ctx, &controlplanev1.DeleteMcpBindingRequest{AccountId: positional[0], ServerId: positional[1], Environment: env, ExpectedVersion: expected, Force: lock.force}); err != nil {
				return err
			}
			_, err := fmt.Fprintf(stdout, "deleted the binding of MCP server %s in %s\n", positional[1], env)
			return err
		}, nil
	}
}

// buildMcpBindingCredentialLink asks for a one-time link; the address alone goes to standard output, so a script or a
// person can pass it on, and the rest to standard error.
func buildMcpBindingCredentialLink(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var environment string
	output := commandOutput(cmd, "mcp-server binding credential-link <account-id> <server-id> [--environment ENV] [-o text|json]", 2)
	environmentFlag(&environment)(cmd.Flags())
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			link, err := c.McpServers.CreateMcpBindingCredentialLink(ctx, &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: positional[0], ServerId: positional[1], Environment: orDev(environment)})
			if err != nil {
				return err
			}
			return emit(stdout, format, link, func(w io.Writer) error {
				if _, err := fmt.Fprintln(w, link.GetUrl()); err != nil {
					return err
				}
				_, err := fmt.Fprintf(cmd.ErrOrStderr(), "credential for %s: the link works once and expires at %s; a person opens it and types the value\n", link.GetSecretRef(), formatTime(link.GetExpiresAt()))
				return err
			})
		}, nil
	}
}

// buildMcpBindingSetCredential reads the binding for its reference, and sends the value to the credential intake. It is
// the CLI's way to set or rotate a credential; the binding, its versions and the releases do not change.
func buildMcpBindingSetCredential(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var (
		source      credentialSource
		environment string
	)
	output := commandOutput(cmd, "mcp-server binding set-credential <account-id> <server-id> [--environment ENV] (--credential-env VAR | --credential-file PATH)", 2)
	{
		f := cmd.Flags()
		environmentFlag(&environment)(f)
		source.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if err := source.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			value, err := source.read(c.Getenv)
			if err != nil {
				return err
			}
			b, err := c.McpServers.GetMcpBinding(ctx, &controlplanev1.GetMcpBindingRequest{AccountId: positional[0], ServerId: positional[1], Environment: orDev(environment)})
			if err != nil {
				return err
			}
			if err := c.Intake.Put(ctx, positional[0], b.GetSecretRef(), value); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "credential stored for MCP server %s in %s at %s\n", positional[1], b.GetEnvironment(), b.GetSecretRef())
			return err
		}, nil
	}
}

func buildMcpBindingRemoveCredential(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var (
		yes         bool
		environment string
	)
	output := commandOutput(cmd, "mcp-server binding remove-credential <account-id> <server-id> [--environment ENV] --yes", 2)
	{
		f := cmd.Flags()
		environmentFlag(&environment)(f)
		f.BoolVar(&yes, "yes", false, "confirm that the stored credential is removed")
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("removing a credential cannot be undone; repeat the command with --yes")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			b, err := c.McpServers.GetMcpBinding(ctx, &controlplanev1.GetMcpBindingRequest{AccountId: positional[0], ServerId: positional[1], Environment: orDev(environment)})
			if err != nil {
				return err
			}
			if err := c.Intake.Delete(ctx, positional[0], b.GetSecretRef()); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "credential removed for MCP server %s in %s\n", positional[1], b.GetEnvironment())
			return err
		}, nil
	}
}
