// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package version

import (
	"bytes"
	"testing"
)

func TestServerMain(t *testing.T) {
	withVars(t, "1.2.3", "abcdef0123", "clean", "2026-01-02T03:04:05Z")
	const envDoc = "The variables are documented in package x."
	help := "srv takes no arguments; it is configured by environment variables.\n" + envDoc + "\n"
	refusal := func(arg string) string {
		return `srv: unexpected argument "` + arg + `"; srv takes no arguments, it is configured by environment variables. Run 'srv --help' for where they are documented.` + "\n"
	}
	cases := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
		wantStart  int
	}{
		{name: "no arguments start the server", args: nil, wantCode: 7, wantStart: 1},
		{name: "empty argument list starts the server", args: []string{}, wantCode: 7, wantStart: 1},
		{name: "version", args: []string{"--version"}, wantCode: 0, wantStdout: Get().String("srv") + "\n"},
		{name: "long help", args: []string{"--help"}, wantCode: 0, wantStdout: help},
		{name: "short help", args: []string{"-h"}, wantCode: 0, wantStdout: help},
		{name: "unknown flag", args: []string{"--verbose"}, wantCode: 2, wantStderr: refusal("--verbose")},
		{name: "positional argument", args: []string{"serve"}, wantCode: 2, wantStderr: refusal("serve")},
		{name: "version with a value", args: []string{"--version", "x"}, wantCode: 2, wantStderr: refusal("--version")},
		{name: "help with another argument", args: []string{"--help", "x"}, wantCode: 2, wantStderr: refusal("--help")},
		{name: "single-dash version", args: []string{"-version"}, wantCode: 2, wantStderr: refusal("-version")},
		{name: "empty string argument", args: []string{""}, wantCode: 2, wantStderr: refusal("")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			started := 0
			code := ServerMain("srv", envDoc, tc.args, &stdout, &stderr, func() int {
				started++
				return 7
			})
			if code != tc.wantCode {
				t.Errorf("exit code %d, want %d", code, tc.wantCode)
			}
			if started != tc.wantStart {
				t.Errorf("start called %d times, want %d", started, tc.wantStart)
			}
			if stdout.String() != tc.wantStdout {
				t.Errorf("stdout %q, want %q", stdout.String(), tc.wantStdout)
			}
			if stderr.String() != tc.wantStderr {
				t.Errorf("stderr %q, want %q", stderr.String(), tc.wantStderr)
			}
		})
	}
}
