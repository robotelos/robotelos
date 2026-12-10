// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"strings"
	"testing"
)

// --version prints the build stamp line named robotelos-load, exits 0 and starts no run.
func TestVersionFlagPrintsTheStamp(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := execute([]string{"--version"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if !strings.HasPrefix(out.String(), "robotelos-load ") || !strings.Contains(out.String(), "(commit ") {
		t.Fatalf("stdout %q is not a version line", out.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr %q", errOut.String())
	}
}
