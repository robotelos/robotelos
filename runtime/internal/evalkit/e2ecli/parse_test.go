// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func runParse(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Run(context.Background(), args, &out, &errb, Config{Name: "robotelos-e2e", Codes: ExitCodes{Pass: 10, Failed: 11, Usage: 12}})
	return code, out.String(), errb.String()
}

// A parse error is printed once, with the program's name, and nothing else is printed.
func TestAParseErrorIsPrintedOnceWithTheProgramName(t *testing.T) {
	code, out, errb := runParse("--bogus")
	if code != 12 || out != "" || errb != "robotelos-e2e: unknown flag: --bogus\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errb)
	}
}

// The options are parsed as the Cobra command parses them: a long option with one dash is not one.
func TestALongOptionWithOneDashIsRefused(t *testing.T) {
	code, out, errb := runParse("-url", "ws://127.0.0.1:1/v1/ws", "--agent", "mock", "--specs", t.TempDir())
	if code != 12 || out != "" || !strings.HasPrefix(errb, "robotelos-e2e: ") || !strings.Contains(errb, "-url") ||
		strings.Count(errb, "\n") != 1 {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errb)
	}
}

// --help prints the options to stderr and is a usage exit, as it was with the standard flag package.
func TestHelpPrintsTheOptionsAndIsAUsageExit(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		code, out, errb := runParse(arg)
		if code != 12 || out != "" || !strings.Contains(errb, "--url") || !strings.Contains(errb, "--specs") ||
			strings.Contains(errb, "robotelos-e2e: ") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", arg, code, out, errb)
		}
	}
}

// A stray argument is refused, and the options after it are not run: the standard flag package stopped
// at it, pflag would go on parsing.
func TestAStrayArgumentIsRefused(t *testing.T) {
	code, out, errb := runParse("specs", "--url", "ws://127.0.0.1:1/v1/ws")
	if code != 12 || out != "" || errb != "robotelos-e2e: unexpected argument \"specs\": give every option as --name value and the specs as --specs or --catalog\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errb)
	}
}

// Resume lets a flag of its allow-list through by name, also with one dash; Run's parser refuses
// the one-dash spelling, so the job is not continued.
func TestResumeRefusesAnAllowedFlagWithOneDash(t *testing.T) {
	dir, _, _ := startJob(t)
	var out, errb bytes.Buffer
	code := Resume(context.Background(), []string{dir, "-parallel", "3"}, &out, &errb, Config{Name: "robotelos test resume", Codes: TestCodes, VerifyTarget: true})
	want := "robotelos test resume: unknown shorthand flag: 'p' in -parallel\n"
	if code != TestCodes.Usage || out.String() != "" || errb.String() != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, out.String(), errb.String(), want)
	}
	if code, all := execResume(t, dir, "--parallel", "3"); code != 0 {
		t.Errorf("--parallel: exit %d\n%s", code, all)
	}
}
