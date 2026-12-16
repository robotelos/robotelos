// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package clikit is the small shared base of the repository's Cobra command-line tools.
//
// New builds a root command with the settings every tool shares: Cobra prints neither usage nor errors on its own,
// there is no generated completion command, and a flag error is a usage error. Run executes a command with injected
// arguments, streams and context and maps the result to an exit status:
//
//   - 0 when the command succeeded, and for -h/--help (help is written to standard output);
//   - the Code of an ExitError;
//   - 2 (ExitUsage) for a usage mistake: an error made with Usage or Usagef, and any error Cobra raises before the
//     command's RunE starts (an unknown flag, a bad flag value, a missing required flag, an Args validator, and
//     also an error of a PreRun hook, which is why the tools put their work in RunE);
//   - 1 (ExitFailure) for any other error.
//
// The error is printed once, as "name: message" on standard error, where name is the name of the root command.
// A usage error is followed by a hint to run the command with --help.
//
// The package keeps no global state and imports no other package of this module, so any component may use it.
package clikit

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// Exit statuses of a tool.
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitUsage   = 2
)

// ExitError ends a command with the exit status Code. Run prints Err after the command name; a nil Err prints
// nothing, for a command that has already reported the failure itself.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit status %d", e.Code)
	}
	return e.Err.Error()
}

func (e *ExitError) Unwrap() error { return e.Err }

// Usage marks err as a usage mistake: Run exits with ExitUsage. A nil err stays nil.
func Usage(err error) error {
	if err == nil {
		return nil
	}
	return &ExitError{Code: ExitUsage, Err: err}
}

// Usagef is Usage with a formatted message.
func Usagef(format string, a ...any) error {
	return Usage(fmt.Errorf(format, a...))
}

// New returns a root command with the shared settings. The caller sets Long, Example, Args, RunE and the flags.
func New(use, short string) *cobra.Command {
	cmd := &cobra.Command{
		Use:           use,
		Short:         short,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return Usage(err) })
	return cmd
}

// SetVersion gives cmd a --version flag that prints line and a newline. The caller builds the line, so this package
// does not depend on how a binary learns its version.
func SetVersion(cmd *cobra.Command, line string) {
	cmd.Version = line
	cmd.SetVersionTemplate("{{.Version}}\n")
}

// NoArgs is an Args validator that refuses every positional argument as a usage mistake.
func NoArgs(_ *cobra.Command, args []string) error {
	if len(args) > 0 {
		return Usagef("unexpected argument %q", args[0])
	}
	return nil
}

// MinimumArgs is an Args validator that needs at least n positional arguments; what names them in the message.
func MinimumArgs(n int, what string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) < n {
			return Usagef("needs at least %d %s, got %d", n, what, len(args))
		}
		return nil
	}
}

// Run executes cmd with args (never os.Args: a nil args means no arguments), writes to stdout and stderr, passes ctx
// to the command, and returns the exit status. It wraps the Run and RunE functions of cmd and its subcommands to
// know whether a command started, so an error before that start counts as a usage mistake.
func Run(ctx context.Context, cmd *cobra.Command, args []string, stdout, stderr io.Writer) int {
	if args == nil {
		args = []string{}
	}
	reached := false
	markReached(cmd, &reached)
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	executed, err := cmd.ExecuteContextC(ctx)
	if err == nil {
		return ExitOK
	}
	if executed == nil {
		executed = cmd
	}
	code := ExitFailure
	if !reached {
		code = ExitUsage
	}
	var exit *ExitError
	if errors.As(err, &exit) {
		code = exit.Code
	}
	name := cmd.Name()
	if exit == nil || exit.Err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", name, err)
	}
	if code == ExitUsage {
		_, _ = fmt.Fprintf(stderr, "Run '%s --help' for usage.\n", executed.CommandPath())
	}
	return code
}

// markReached wraps the Run and RunE functions of cmd and its subcommands so that they set *reached when they start.
func markReached(cmd *cobra.Command, reached *bool) {
	if runE := cmd.RunE; runE != nil {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			*reached = true
			return runE(c, args)
		}
	} else if run := cmd.Run; run != nil {
		cmd.Run = func(c *cobra.Command, args []string) {
			*reached = true
			run(c, args)
		}
	}
	for _, sub := range cmd.Commands() {
		markReached(sub, reached)
	}
}
