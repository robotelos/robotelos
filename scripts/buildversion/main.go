// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command buildversion computes the version of a build from git, by the rules of ADR 0037, decision 14.
// Make, scripts/check.ps1 and the workflows call it, so the rule exists once.
//
//	buildversion                    all values as KEY=value lines
//	buildversion -field KEY         one value
//	buildversion -format make       one line for Make's $(shell ...); spaces in a value are written as commas
//	buildversion -branch NAME       the branch for the image tag main (default: the current branch)
//
// Errors go to standard error and the exit status is not zero.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, func(ctx context.Context) (Facts, error) {
		return collectFacts(ctx, "")
	}))
}

// run is main with its inputs injected: collect gets the facts from git.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, collect func(context.Context) (Facts, error)) int {
	fs := flag.NewFlagSet("buildversion", flag.ContinueOnError)
	fs.SetOutput(stderr)
	field := fs.String("field", "", "print only the value of this key")
	format := fs.String("format", "lines", "lines or make")
	branch := fs.String("branch", "", "branch name for the image tag main (default: the current branch)")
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
	branchSet := false
	fs.Visit(func(f *flag.Flag) { branchSet = branchSet || f.Name == "branch" })

	facts, err := collect(ctx)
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
