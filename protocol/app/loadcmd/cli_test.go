// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/internal/clikit"
)

const usageHint = "Run 'robotelos-load --help' for usage.\n"

// -h and --help print the help on stdout and exit 0. Every flag is shown with two dashes, and no
// long flag is written with one.
func TestHelpExitsZeroAndNamesEveryFlagWithTwoDashes(t *testing.T) {
	singleDash := regexp.MustCompile(`(^|[\s(,"'])-[a-z][a-z0-9-]+`)
	for _, arg := range []string{"-h", "--help"} {
		var out, errb bytes.Buffer
		if code := run([]string{arg}, &out, &errb); code != 0 || errb.Len() != 0 {
			t.Fatalf("%s: exit %d, stderr %q", arg, code, errb.String())
		}
		help := out.String()
		n := 0
		newCommand(wallClock()).Flags().VisitAll(func(f *pflag.Flag) {
			n++
			if !strings.Contains(help, "--"+f.Name+" ") {
				t.Errorf("%s: the help does not show --%s", arg, f.Name)
			}
		})
		if n != 33 {
			t.Errorf("%d flags, want 33", n)
		}
		if m := singleDash.FindAllString(help, -1); len(m) > 0 {
			t.Errorf("%s: the help names a long flag with one dash: %q", arg, m)
		}
		for _, want := range []string{"two dashes", "--version", "Exit status"} {
			if !strings.Contains(help, want) {
				t.Errorf("%s: the help lacks %q", arg, want)
			}
		}
	}
}

// A usage mistake is printed once, with the name of the tool, followed by the hint.
func TestAUsageMistakeIsPrintedOnceWithTheHint(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"--runs", "3"}, &out, &errb); code != 2 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if want := "robotelos-load: --runs belongs to --suite\n" + usageHint; errb.String() != want || out.Len() != 0 {
		t.Fatalf("stderr %q, stdout %q, want stderr %q", errb.String(), out.String(), want)
	}
}

// A run takes no positional argument: a stray one is refused, also before a flag, which is then
// not read as one.
func TestARunRefusesAPositionalArgument(t *testing.T) {
	for _, args := range [][]string{
		{"--scenario", "fanout", "stray"},
		{"stray", "--followers", "3"},
	} {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != 2 || !strings.Contains(errb.String(), `robotelos-load: unexpected argument "stray"`) || out.Len() != 0 {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), errb.String())
		}
	}
}

// A long flag with one dash, the form of the old command line, is refused with the form it needs.
func TestALongFlagWithOneDashNamesTheTwoDashForm(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-scenario", "x"}, "robotelos-load: unknown flag -scenario: use --scenario (every flag takes two dashes)\n"},
		{[]string{"-hold", "5s"}, "robotelos-load: unknown flag -hold: use --hold (every flag takes two dashes)\n"},
		{[]string{"-out=dir"}, "robotelos-load: unknown flag -out: use --out (every flag takes two dashes)\n"},
		{[]string{"-bogus"}, "robotelos-load: unknown shorthand flag: 'b' in -bogus (every flag takes two dashes)\n"},
		{[]string{"--followers", "x"}, `robotelos-load: invalid argument "x" for "--followers" flag`},
	} {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != 2 || !strings.Contains(errb.String(), c.want) || !strings.HasSuffix(errb.String(), usageHint) {
			t.Errorf("%v: exit %d, stderr %q, want %q", c.args, code, errb.String(), c.want)
		}
	}
}

// The exit status of a run that was carried out passes through unchanged, and nothing more is
// printed: the run has already said why.
func TestExitStatusPassesThrough(t *testing.T) {
	for _, code := range []int{0, 1, 3, 4, 5} {
		cmd := clikit.New("robotelos-load", "test")
		cmd.RunE = func(*cobra.Command, []string) error { return exitStatus(code) }
		var out, errb bytes.Buffer
		if got := clikit.Run(context.Background(), cmd, nil, &out, &errb); got != code || errb.Len() != 0 {
			t.Errorf("exit %d, want %d; stderr %q", got, code, errb.String())
		}
	}
}
