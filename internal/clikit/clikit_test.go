// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package clikit_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
)

// tool is a command like the repository's tools: one required flag, one flag with a default, and positional
// arguments checked by a validator. runE is what the command does once it starts.
func tool(runE func(cmd *cobra.Command, args []string) error) *cobra.Command {
	cmd := clikit.New("tool [flags] FILE...", "Do a thing")
	cmd.Flags().String("name", "", "a required name")
	cmd.Flags().Int("count", 1, "how many")
	if err := cmd.MarkFlagRequired("name"); err != nil {
		panic(err)
	}
	cmd.Args = clikit.MinimumArgs(1, "files")
	cmd.RunE = runE
	return cmd
}

func run(t *testing.T, cmd *cobra.Command, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := clikit.Run(context.Background(), cmd, args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func succeed(*cobra.Command, []string) error { return nil }

func TestASuccessfulRunExitsZeroAndPrintsNothing(t *testing.T) {
	var gotArgs []string
	var gotCount int
	cmd := tool(func(cmd *cobra.Command, args []string) error {
		gotArgs = args
		gotCount, _ = cmd.Flags().GetInt("count")
		return nil
	})
	code, out, errOut := run(t, cmd, "--name", "x", "a", "--count", "3", "b")
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	if strings.Join(gotArgs, ",") != "a,b" || gotCount != 3 {
		t.Fatalf("args %v count %d", gotArgs, gotCount)
	}
}

// Cobra raises these errors before RunE starts: each is a usage mistake (exit 2), printed once with the tool's name
// and a hint, and RunE never runs.
func TestErrorsBeforeRunEAreUsageMistakes(t *testing.T) {
	for name, tt := range map[string]struct {
		args []string
		want string
	}{
		"an unknown flag":         {[]string{"--name", "x", "--nope", "a"}, "unknown flag: --nope"},
		"a single-dash long flag": {[]string{"-name", "x", "a"}, "unknown shorthand flag"},
		"a bad flag value":        {[]string{"--name", "x", "--count", "many", "a"}, "invalid argument"},
		"a flag without value":    {[]string{"a", "--name"}, "flag needs an argument"},
		"a missing required flag": {[]string{"a"}, `required flag(s) "name" not set`},
		"too few positionals":     {[]string{"--name", "x"}, "needs at least 1 files, got 0"},
	} {
		t.Run(name, func(t *testing.T) {
			ran := false
			code, out, errOut := run(t, tool(func(*cobra.Command, []string) error { ran = true; return nil }), tt.args...)
			if code != clikit.ExitUsage || ran || out != "" {
				t.Fatalf("code %d ran %v out %q err %q", code, ran, out, errOut)
			}
			if !strings.HasPrefix(errOut, "tool: ") || !strings.Contains(errOut, tt.want) {
				t.Fatalf("stderr %q, want %q after the tool name", errOut, tt.want)
			}
			if strings.Count(errOut, tt.want) != 1 || strings.Count(errOut, "\n") != 2 ||
				!strings.HasSuffix(errOut, "Run 'tool --help' for usage.\n") {
				t.Fatalf("stderr is not one message and one hint: %q", errOut)
			}
		})
	}
}

// An Args validator that returns a plain error is still a usage mistake: it runs before RunE.
func TestAPlainErrorOfAnArgsValidatorIsAUsageMistake(t *testing.T) {
	cmd := clikit.New("tool", "Do a thing")
	cmd.Args = func(*cobra.Command, []string) error { return errors.New("no") }
	cmd.RunE = succeed
	if code, _, errOut := run(t, cmd, "x"); code != clikit.ExitUsage || errOut != "tool: no\nRun 'tool --help' for usage.\n" {
		t.Fatalf("code %d err %q", code, errOut)
	}
}

func TestNoArgsRefusesAPositionalArgument(t *testing.T) {
	cmd := clikit.New("tool", "Do a thing")
	cmd.Args = clikit.NoArgs
	cmd.RunE = succeed
	if code, _, errOut := run(t, cmd, "extra"); code != clikit.ExitUsage || !strings.Contains(errOut, `tool: unexpected argument "extra"`) {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if code, _, errOut := run(t, cmd); code != 0 || errOut != "" {
		t.Fatalf("without arguments: code %d err %q", code, errOut)
	}
}

func TestAnErrorOfRunEExitsOne(t *testing.T) {
	code, out, errOut := run(t, tool(func(*cobra.Command, []string) error { return errors.New("disk full") }), "--name", "x", "a")
	if code != clikit.ExitFailure || out != "" || errOut != "tool: disk full\n" {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
}

func TestAnExitErrorKeepsItsCode(t *testing.T) {
	for _, tt := range []struct {
		err      error
		wantCode int
		wantErr  string
	}{
		{&clikit.ExitError{Code: 3, Err: errors.New("not higher")}, 3, "tool: not higher\n"},
		{clikit.Usagef("unknown key %q", "K"), 2, "tool: unknown key \"K\"\nRun 'tool --help' for usage.\n"},
		{&clikit.ExitError{Code: 4}, 4, ""}, // the command reported the failure itself
		{&clikit.ExitError{Code: 1, Err: errors.New("plain")}, 1, "tool: plain\n"},
	} {
		code, out, errOut := run(t, tool(func(*cobra.Command, []string) error { return tt.err }), "--name", "x", "a")
		if code != tt.wantCode || out != "" || errOut != tt.wantErr {
			t.Errorf("%v: code %d out %q err %q", tt.err, code, out, errOut)
		}
	}
}

func TestExitErrorUnwrapsAndHasAMessageWithoutAnError(t *testing.T) {
	inner := errors.New("inner")
	if err := clikit.Usage(inner); !errors.Is(err, inner) || err.Error() != "inner" {
		t.Fatalf("Usage(inner) = %v", err)
	}
	if clikit.Usage(nil) != nil {
		t.Fatal("Usage(nil) is not nil")
	}
	if got := (&clikit.ExitError{Code: 5}).Error(); got != "exit status 5" {
		t.Fatalf("Error() = %q", got)
	}
}

func TestHelpExitsZeroOnStdout(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		ran := false
		cmd := tool(func(*cobra.Command, []string) error { ran = true; return nil })
		cmd.Long = "Long description of the tool."
		code, out, errOut := run(t, cmd, flag)
		if code != 0 || ran || errOut != "" {
			t.Fatalf("%s: code %d ran %v err %q", flag, code, ran, errOut)
		}
		for _, want := range []string{"Long description of the tool.", "Usage:", "tool [flags] FILE...", "--name string", "--count int"} {
			if strings.Count(out, want) != 1 {
				t.Fatalf("%s: help has %q %d times:\n%s", flag, want, strings.Count(out, want), out)
			}
		}
		if strings.Contains(out, "completion") {
			t.Fatalf("%s: help offers the completion command:\n%s", flag, out)
		}
	}
}

func TestVersionPrintsTheGivenLine(t *testing.T) {
	cmd := tool(succeed)
	clikit.SetVersion(cmd, "tool 1.2.3 (abc)")
	code, out, errOut := run(t, cmd, "--version")
	if code != 0 || out != "tool 1.2.3 (abc)\n" || errOut != "" {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	if code, _, _ := run(t, tool(succeed), "--version"); code != clikit.ExitUsage {
		t.Fatalf("a tool without SetVersion accepted --version: code %d", code)
	}
}

type key struct{}

func TestTheContextReachesTheCommand(t *testing.T) {
	ctx := context.WithValue(context.Background(), key{}, "value")
	var got any
	cmd := tool(func(cmd *cobra.Command, _ []string) error { got = cmd.Context().Value(key{}); return nil })
	var out, errOut bytes.Buffer
	if code := clikit.Run(ctx, cmd, []string{"--name", "x", "a"}, &out, &errOut); code != 0 || got != "value" {
		t.Fatalf("code %d context value %v err %q", code, got, errOut.String())
	}
}

// A nil argument list means no arguments, never the process's own os.Args.
func TestNilArgumentsAreNoArguments(t *testing.T) {
	cmd := clikit.New("tool", "Do a thing")
	cmd.Args = clikit.NoArgs
	cmd.RunE = succeed
	var out, errOut bytes.Buffer
	if code := clikit.Run(context.Background(), cmd, nil, &out, &errOut); code != 0 {
		t.Fatalf("code %d err %q", code, errOut.String())
	}
}

// A subcommand is tracked like the root: an error before its Run is a usage mistake, an error in it is a failure,
// and the hint names the subcommand.
func TestSubcommandsAreTrackedAndNamedInTheHint(t *testing.T) {
	newRoot := func() *cobra.Command {
		root := clikit.New("tool", "Do things")
		sub := &cobra.Command{Use: "sub", Args: clikit.NoArgs, RunE: func(*cobra.Command, []string) error { return errors.New("broke") }}
		plain := &cobra.Command{Use: "plain", Run: func(*cobra.Command, []string) {}}
		root.AddCommand(sub, plain)
		return root
	}
	if code, _, errOut := run(t, newRoot(), "sub", "x"); code != 2 || !strings.HasSuffix(errOut, "Run 'tool sub --help' for usage.\n") {
		t.Fatalf("bad positional: code %d err %q", code, errOut)
	}
	if code, _, errOut := run(t, newRoot(), "sub", "--nope"); code != 2 || !strings.HasPrefix(errOut, "tool: unknown flag") {
		t.Fatalf("unknown flag on the subcommand: code %d err %q", code, errOut)
	}
	if code, _, errOut := run(t, newRoot(), "sub"); code != 1 || errOut != "tool: broke\n" {
		t.Fatalf("RunE error: code %d err %q", code, errOut)
	}
	if code, _, errOut := run(t, newRoot(), "plain"); code != 0 || errOut != "" {
		t.Fatalf("Run: code %d err %q", code, errOut)
	}
	if code, _, errOut := run(t, newRoot(), "nope"); code != 2 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("unknown command: code %d err %q", code, errOut)
	}
}
