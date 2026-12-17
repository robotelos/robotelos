// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
)

type (
	argumentBuilder[T any] func([]string) (T, error)
	commandBuilder[T any]  func(*cobra.Command) argumentBuilder[T]
	commandAction          func(context.Context, []string, io.Writer, io.Writer) error
)

func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	return runWith(ctx, args, stdout, stderr, getenv, defaultDeps())
}

func runWith(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string, d deps) error {
	return runWithInput(ctx, args, nil, stdout, stderr, getenv, d)
}

func runWithInput(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, d deps) error {
	root := newRootCommand(getenv, d)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetArgs(append([]string{}, args...))
	return root.ExecuteContext(ctx) //nolint:wrapcheck // Cobra errors are displayed at the CLI boundary
}

func newRootCommand(getenv func(string) string, d deps) *cobra.Command {
	root := &cobra.Command{
		Use: "robotelos", Short: "Manage Robotelos resources and services",
		Example:      "  robotelos dev up",
		SilenceUsage: true, SilenceErrors: true,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.Long = root.Short + "\n\nPrint the build with 'robotelos --version' (one line) or 'robotelos version [-o text|json]'.\n\n" + environmentUsage
	explicit := new(string)
	root.PersistentFlags().Func("context", "use Robotelos context `NAME` for this command", func(name string) error {
		if strings.TrimSpace(name) == "" {
			return errors.New("--context needs a name, for example --context prod")
		}
		if *explicit != "" {
			return errors.New("--context may only be specified once")
		}
		*explicit = name
		return nil
	})

	for _, spec := range apiCommands {
		cmd := commandPath(root, spec.path)
		build := spec.build(cmd)
		bindCommand(cmd, spec.path, getenv, func(ctx context.Context, args []string, out, _ io.Writer) error {
			invoke, err := build(args)
			if err != nil {
				return err
			}
			return runAPICommand(ctx, invoke, out, getenv, *explicit, d)
		})
	}
	for _, spec := range platformCommands {
		cmd := commandPath(root, spec.path)
		if spec.path == "delete" { // asks between two sessions, outside the time limit of a command
			bindDelete(cmd, getenv, explicit, d)
			continue
		}
		build := spec.build(cmd)
		bindCommand(cmd, spec.path, getenv, func(ctx context.Context, args []string, out, _ io.Writer) error {
			invoke, err := build(args)
			if err != nil {
				return err
			}
			return runPlatformCommand(ctx, invoke, out, getenv, *explicit, d)
		})
	}
	add := func(path string, action commandAction) {
		bindCommand(commandPath(root, path), path, getenv, action)
	}
	add("login", func(ctx context.Context, args []string, out, _ io.Writer) error {
		return loginCommand(ctx, args, out, getenv, *explicit, d)
	})
	add("logout", func(_ context.Context, args []string, out, _ io.Writer) error {
		return logoutCommand(args, out, getenv, *explicit, d)
	})
	add("version", versionCommand(commandPath(root, "version")))
	addContextCommands(root, getenv, explicit)
	dev := commandPath(root, "dev")
	dev.Long = devUsage
	for _, sub := range []string{"up", "down", "status", "doctor"} {
		path := "dev " + sub
		cmd := commandPath(root, path)
		add(path, devCommand(cmd, sub, getenv))
	}
	addTestCommands(root, getenv, explicit, d)
	describeGroups(root)
	removedCommands(commandPath(root, "prompt"), "prompt", "Prompt", "prompt", false)
	removedCommands(commandPath(root, "model"), "model", "Model", "model", false)
	removedCommands(commandPath(root, "skill"), "skill", "Skill", "skill", false)
	removedCommands(commandPath(root, "mcp-server"), "MCP server", "McpServer", "mcp-server", false)
	removedCommands(commandPath(root, "agent"), "agent", "Agent", "agent", false)
	removedCommands(commandPath(root, "persona"), "persona", "Persona", "persona", true)
	return root
}

func describeGroups(root *cobra.Command) {
	descriptions := map[string]string{
		"account":            "Manage accounts, membership, and invitations",
		"agent":              "Manage agent records",
		"channel":            "Manage conversation channels",
		"context":            "Manage connection contexts",
		"dev":                "Run a local Robotelos stack",
		"fleet":              "Manage fleets and account access",
		"invitation":         "Preview or accept an invitation",
		"mcp-server":         "Manage MCP servers",
		"mcp-server binding": "Manage MCP server bindings",
		"mcp-tool":           "Inspect and test MCP tools",
		"mock-user":          "Manage mock users for scenario tests",
		"model":              "Manage AI models and their credentials",
		"persona":            "Manage personas for scenario tests",
		"pool":               "Manage shared runtime pools",
		"prompt":             "Manage prompts",
		"skill":              "Manage skills",
		"test":               "Run and evaluate scenario tests",
		"billing":            "Subscribe, change and cancel the plan of an account",
		"usage":              "Read usage and set allowances",
		"usage budget":       "List, set and clear what a member may use per period (owners set, owners and maintainers read)",
		"usage allowance":    "Show, set and suspend the allowance of an account (platform administrators)",
	}
	for path, description := range descriptions {
		cmd := commandPath(root, path)
		cmd.Short = description
		cmd.Args = cobra.NoArgs
		cmd.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
	}
}

func commandPath(root *cobra.Command, path string) *cobra.Command {
	for name := range strings.FieldsSeq(path) {
		var child *cobra.Command
		for _, candidate := range root.Commands() {
			if candidate.Name() == name {
				child = candidate
				break
			}
		}
		if child == nil {
			child = &cobra.Command{Use: name}
			root.AddCommand(child)
		}
		root = child
	}
	return root
}

func setCommandUsage(cmd *cobra.Command, usage string) {
	parent := strings.TrimPrefix(cmd.Parent().CommandPath()+" ", "robotelos ")
	cmd.Use = strings.TrimPrefix(usage, parent)
	cmd.DisableFlagsInUseLine = true
}

func commandOutput(cmd *cobra.Command, usage string, count int) func() (string, error) {
	setCommandUsage(cmd, usage)
	cmd.Args = cobra.ExactArgs(count)
	format := outputFlag(cmd.Flags())
	return func() (string, error) {
		return *format, validateOutput(*format)
	}
}

func bindCommand(cmd *cobra.Command, path string, getenv func(string) string, action commandAction) {
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		ctx, span := startCommandSpan(cmd.Context(), strings.Fields(path), getenv)
		defer span.End()
		err := action(ctx, args, cmd.OutOrStdout(), cmd.ErrOrStderr())
		finishCommandSpan(span, err)
		return err
	}
}

func addContextCommands(root *cobra.Command, getenv func(string) string, explicit *string) {
	group := commandPath(root, "context")
	group.Long = contextUsage
	list := commandPath(root, "context list")
	list.Aliases = []string{"ls"}
	format := outputFlag(list.Flags())
	set := setContext(commandPath(root, "context set"))
	commandPath(root, "context delete").Aliases = []string{"rm"}
	for _, sub := range []string{"list", "current", "use", "set", "delete"} {
		path := "context " + sub
		bindCommand(commandPath(root, path), path, getenv, func(_ context.Context, args []string, out, _ io.Writer) error {
			file, err := cliconfig.DefaultPath(getenv)
			if err != nil {
				return err
			}
			switch sub {
			case "list":
				if err := validateOutput(*format); err != nil {
					return err
				}
				return listContexts(file, out, *format)
			case "current":
				return currentContext(file, out, getenv, *explicit)
			case "use":
				return useContext(file, args)
			case "set":
				return set(file, args)
			default:
				return deleteContext(file, args, out)
			}
		})
	}
}

const environmentUsage = `Environment:
  ROBOTELOS_CONTEXT          context to use when --context is not given
  ROBOTELOS_CONFIG           config file (default ~/.robotelos/config)
  TRACEPARENT             a W3C trace context to continue: the command's span and its calls to the API
                          join that trace. OTEL_* variables choose where spans are sent.

Database migrations are not a command of this CLI: use robotelos-migrate (up, status, repair, new, roles).
The control epoch is rotated by robotelos-control-plane rotate-epoch --yes.
`
