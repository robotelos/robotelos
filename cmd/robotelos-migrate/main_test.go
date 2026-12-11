// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func runMain(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, func(string) string { return "" }, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersionFlagPrintsTheVersionAndNeedsNoDatabase(t *testing.T) {
	code, out, errOut := runMain("--version")
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "robotelos-migrate ") {
		t.Fatalf("code = %d, out = %q, stderr = %q", code, out, errOut)
	}
}

func TestVersionAfterASubcommandIsAnUnknownFlag(t *testing.T) {
	code, out, errOut := runMain("status", "--version")
	if code != 2 || out != "" || !strings.Contains(errOut, "unknown flag: --version") {
		t.Fatalf("status --version: code = %d, out = %q, stderr = %q", code, out, errOut)
	}
}

func TestNoArgumentIsUpAndStillNeedsTheDatabaseURL(t *testing.T) {
	code, out, errOut := runMain()
	if code != 2 || out != "" || !strings.HasPrefix(errOut, "robotelos-migrate: ROBOTELOS_DATABASE_URL is required") {
		t.Fatalf("code = %d, out = %q, stderr = %q", code, out, errOut)
	}
}

func TestHelpGoesToStdoutAndExitsZero(t *testing.T) {
	code, out, errOut := runMain("--help")
	if code != 0 || errOut != "" || !strings.Contains(out, "ROBOTELOS_DATABASE_URL") {
		t.Fatalf("code = %d, out = %q, stderr = %q", code, out, errOut)
	}
}
