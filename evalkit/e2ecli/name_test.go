// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestTheProgramNameIsTheOneTheCallerGives(t *testing.T) {
	for _, tc := range []struct{ name, other string }{
		{"robotelos test run", "robotelos-e2e"},
		{"robotelos-e2e", "robotelos test run"},
	} {
		var out, errb bytes.Buffer
		code := Run(context.Background(), []string{"--bogus"}, &out, &errb, Config{Name: tc.name, Codes: LegacyCodes})
		if code != 2 {
			t.Errorf("%s: exit code %d, want 2", tc.name, code)
		}
		if !strings.Contains(errb.String(), tc.name) {
			t.Errorf("%s: the usage does not name the program: %q", tc.name, errb.String())
		}
		if strings.Contains(errb.String(), tc.other) {
			t.Errorf("%s: the usage names %q: %q", tc.name, tc.other, errb.String())
		}
	}
	var out, errb bytes.Buffer
	code := Run(context.Background(), nil, &out, &errb, Config{Name: "robotelos test run", Codes: LegacyCodes})
	if code != 2 || !strings.HasPrefix(errb.String(), "robotelos test run: ") || strings.Contains(errb.String(), "robotelos-e2e") {
		t.Errorf("a usage error: code %d, %q", code, errb.String())
	}
}

// The exit codes are the caller's: a different set changes what Run returns, not only the legacy one.
func TestTheExitCodesAreTheOnesTheCallerGives(t *testing.T) {
	var out, errb bytes.Buffer
	code := Run(context.Background(), []string{"--bogus"}, &out, &errb, Config{Name: "x", Codes: ExitCodes{Pass: 10, Failed: 11, Usage: 12}})
	if code != 12 {
		t.Errorf("a usage error with Usage 12: exit code %d, want 12", code)
	}
}
