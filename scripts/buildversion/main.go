// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command buildversion computes the version of a build from git, by the rules of ADR 0037, decision 14.
// Make, scripts/check.ps1 and the workflows call it, so the rule exists once.
//
//	buildversion                    all values as KEY=value lines
//	buildversion -field KEY         one value
//	buildversion -format make       one line for Make's $(shell ...); spaces in a value are written as commas
//	buildversion -branch NAME       the branch for the image tag main (default: the current branch)
//	buildversion -tag v0.1.0        the version of that tag only; the tag must point at HEAD (two tags on one commit are fine)
//	buildversion -newer-than-tags 0.1.0
//	                                prints nothing; exit 0 only when the version is higher (SemVer precedence) than every
//	                                existing v* tag except v0.1.0 itself
//
// Errors go to standard error and the exit status is not zero: 1 for a failure (git, a tag or version that is not
// Semantic Versioning, a tag that is not on HEAD), 2 for wrong usage, 3 when -newer-than-tags finds a tag that is not
// lower.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, func(ctx context.Context, tag string) (Facts, error) {
		return collectFacts(ctx, "", tag)
	}, func(ctx context.Context) ([]string, error) {
		return listTags(ctx, "")
	}))
}

// exitNotNewer is the exit status of -newer-than-tags when the version is not higher than an existing tag.
const exitNotNewer = 3

// run is main with its inputs injected: collect gets the facts from git (for the tag when the tag is not empty), tags
// lists the v* tags.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, collect func(context.Context, string) (Facts, error), tags func(context.Context) ([]string, error)) int {
	fs := flag.NewFlagSet("buildversion", flag.ContinueOnError)
	fs.SetOutput(stderr)
	field := fs.String("field", "", "print only the value of this key")
	format := fs.String("format", "lines", "lines or make")
	branch := fs.String("branch", "", "branch name for the image tag main (default: the current branch)")
	tag := fs.String("tag", "", "compute the version of this tag (v<version>), which must point at HEAD")
	newer := fs.String("newer-than-tags", "", "exit 0 only if this version is higher than every v* tag except its own")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		say(stderr, "buildversion: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *format != "lines" && *format != "make" {
		say(stderr, "buildversion: unknown -format %q (lines or make)\n", *format)
		return 2
	}
	if *newer != "" {
		if *tag != "" || *field != "" {
			say(stderr, "buildversion: -newer-than-tags cannot be combined with -tag or -field\n")
			return 2
		}
		return runNewerThanTags(ctx, *newer, stderr, tags)
	}
	branchSet := false
	fs.Visit(func(f *flag.Flag) { branchSet = branchSet || f.Name == "branch" })

	facts, err := collect(ctx, *tag)
	if err != nil {
		say(stderr, "buildversion: %v\n", err)
		return 1
	}
	if branchSet {
		facts.Branch = *branch
	}
	result, err := Compute(facts)
	if err != nil {
		say(stderr, "buildversion: %v\n", err)
		return 1
	}
	if *field != "" {
		for _, f := range result.Fields() {
			if f.Key == *field {
				say(stdout, "%s\n", f.Value)
				return 0
			}
		}
		say(stderr, "buildversion: unknown key %q\n", *field)
		return 2
	}
	if *format == "make" {
		say(stdout, "%s", result.MakeWords())
	} else {
		say(stdout, "%s", result.Lines())
	}
	return 0
}

// say writes to a standard stream; a failed write to it has nowhere to be reported.
func say(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format, a...)
}

// runNewerThanTags is the mode -newer-than-tags: nothing is printed on success.
func runNewerThanTags(ctx context.Context, version string, stderr io.Writer, tags func(context.Context) ([]string, error)) int {
	existing, err := tags(ctx)
	if err != nil {
		say(stderr, "buildversion: %v\n", err)
		return 1
	}
	err = checkNewerThanTags(version, existing)
	var notNewer *notNewerError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &notNewer):
		say(stderr, "buildversion: %v\n", err)
		return exitNotNewer
	default:
		say(stderr, "buildversion: %v\n", err)
		return 1
	}
}
