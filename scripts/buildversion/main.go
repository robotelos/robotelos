// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command buildversion computes the version of a build from git, by the rules of ADR 0037, decision 14.
// Make, scripts/check.ps1 and the workflows call it, so the rule exists once.
//
//	buildversion                     all values as KEY=value lines
//	buildversion --field KEY         one value
//	buildversion --format make       one line for Make's $(shell ...); spaces in a value are written as commas
//	buildversion --branch NAME       the branch for the image tag main (default: the current branch)
//	buildversion --tag v0.1.0        the version of that tag only; the tag must point at HEAD (two tags on one commit are fine)
//	buildversion --newer-than-tags 0.1.0
//	                                 prints nothing; exit 0 only when the version is higher (SemVer precedence) than every
//	                                 existing v* tag except v0.1.0 itself
//
// Errors go to standard error and the exit status is not zero: 1 for a failure (git, a tag or version that is not
// Semantic Versioning, a tag that is not on HEAD), 2 for wrong usage, 3 when --newer-than-tags finds a tag that is not
// lower.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, func(ctx context.Context, tag string) (Facts, error) {
		return collectFacts(ctx, "", tag)
	}, func(ctx context.Context) ([]string, error) {
		return listTags(ctx, "")
	}))
}

// exitNotNewer is the exit status of --newer-than-tags when the version is not higher than an existing tag.
const exitNotNewer = 3

// run is main with its inputs injected: collect gets the facts from git (for the tag when the tag is not empty), tags
// lists the v* tags.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, collect func(context.Context, string) (Facts, error), tags func(context.Context) ([]string, error)) int {
	return clikit.Run(ctx, newCommand(collect, tags), args, stdout, stderr)
}

// newCommand builds the buildversion command.
func newCommand(collect func(context.Context, string) (Facts, error), tags func(context.Context) ([]string, error)) *cobra.Command {
	cmd := clikit.New("buildversion [flags]", "Compute the version of a build from git")
	cmd.Long = `Compute the version of a build from the git tags and the working tree (ADR 0037, decision 14).

Without flags it prints every value as a KEY=value line: VERSION, COMMIT, TREE_STATE, DATE, IMAGE_TAGS,
CHART_VERSION and the others. Make, scripts/check.ps1, the release scripts and the workflows call it, so the rule
exists once. A shallow clone has no tags and fails: fetch the full history (fetch-depth: 0).

Exit status: 0 on success, 1 for a failure (git, a tag or version that is not Semantic Versioning, a tag that is not
on HEAD), 2 for wrong usage, 3 when --newer-than-tags finds a tag that is not lower.`
	cmd.Example = `  buildversion
  buildversion --field VERSION
  buildversion --format make
  buildversion --tag v0.1.0
  buildversion --newer-than-tags 0.1.0`
	flags := cmd.Flags()
	field := flags.String("field", "", "print only the value of this key, for example VERSION")
	format := flags.String("format", "lines", "the output format: lines (KEY=value lines) or make (one line for Make; spaces in a value become commas)")
	branch := flags.String("branch", "", "the branch name for the image tag main (default: the current branch)")
	tag := flags.String("tag", "", "compute the version of this tag (v<version>), which must point at HEAD")
	newer := flags.String("newer-than-tags", "", "print nothing and exit 0 only if this version is higher than every v* tag except its own")
	cmd.Args = clikit.NoArgs
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if *format != "lines" && *format != "make" {
			return clikit.Usagef("unknown --format %q (lines or make)", *format)
		}
		if *newer != "" {
			if *tag != "" || *field != "" {
				return clikit.Usagef("--newer-than-tags cannot be combined with --tag or --field")
			}
			return newerThanTags(cmd.Context(), *newer, tags)
		}
		facts, err := collect(cmd.Context(), *tag)
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("branch") {
			facts.Branch = *branch
		}
		result, err := Compute(facts)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if *field != "" {
			for _, f := range result.Fields() {
				if f.Key == *field {
					say(out, "%s\n", f.Value)
					return nil
				}
			}
			return clikit.Usagef("unknown key %q", *field)
		}
		if *format == "make" {
			say(out, "%s", result.MakeWords())
		} else {
			say(out, "%s", result.Lines())
		}
		return nil
	}
	return cmd
}

// say writes to a standard stream; a failed write to it has nowhere to be reported.
func say(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format, a...)
}

// newerThanTags is the mode --newer-than-tags: nothing is printed on success.
func newerThanTags(ctx context.Context, version string, tags func(context.Context) ([]string, error)) error {
	existing, err := tags(ctx)
	if err != nil {
		return err
	}
	err = checkNewerThanTags(version, existing)
	if notNewer, ok := errors.AsType[*notNewerError](err); ok {
		return &clikit.ExitError{Code: exitNotNewer, Err: notNewer}
	}
	return err
}
