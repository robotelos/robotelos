// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func TestTelephonyActionDoesNotPassMissingOrFailedEvidence(t *testing.T) {
	action := ConfigureTelephony(nil, Config{Name: "robotelos test telephony", Codes: TestCodes})
	for _, tc := range []struct {
		checks string
		code   int
		field  string
	}{
		{`{}`, TestCodes.Incomplete, "missing"},
		{`{"after-human-a-to-b":false}`, TestCodes.Failed, "failed"},
	} {
		path := filepath.Join(t.TempDir(), "evidence.json")
		raw := `{"version":1,"profile":"sip-lab","checks":` + tc.checks + `}`
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		if code := action(t.Context(), []string{path}, &out, &stderr); code != tc.code ||
			!strings.Contains(out.String(), tc.field) || stderr.Len() != 0 {
			t.Fatalf("exit %d, out %q, err %q", code, &out, &stderr)
		}
	}
}

func TestTelephonyActionGradesCompleteEvidenceAndReportsIOErrors(t *testing.T) {
	action := ConfigureTelephony(nil, Config{Name: "robotelos test telephony", Codes: TestCodes})
	dir := t.TempDir()
	good := filepath.Join(dir, "complete.json")
	bad := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(good, []byte(`{"version":1,"profile":"sip-lab","checks":{"before-human-a-to-b":true,"before-human-b-to-a":true,"during-human-a-to-b":true,"during-human-b-to-a":true,"assistant-to-a":true,"assistant-to-b":true,"after-human-a-to-b":true,"after-human-b-to-a":true,"assistant-resource-removed":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte(`{"version":1,"profile":"sip-lab","checks":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		args      []string
		output    io.Writer
		code      int
		wantError string
	}{
		{"missing argument", nil, io.Discard, TestCodes.Usage, "usage:"},
		{"unreadable report", []string{filepath.Join(dir, "missing.json")}, io.Discard, TestCodes.Usage, "missing.json"},
		{"invalid schema", []string{bad}, io.Discard, TestCodes.Usage, "unsupported or incomplete"},
		{"closed output", []string{good}, telephonyBrokenOutput{}, TestCodes.Error, "write telephony result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := action(t.Context(), tc.args, tc.output, &stderr); code != tc.code || !strings.Contains(stderr.String(), tc.wantError) {
				t.Fatalf("exit %d, stderr %q", code, &stderr)
			}
		})
	}
	var out, stderr bytes.Buffer
	if code := action(t.Context(), []string{good}, &out, &stderr); code != TestCodes.Pass ||
		!strings.Contains(out.String(), `"passed":true`) || stderr.Len() != 0 {
		t.Fatalf("exit %d, out %q, err %q", code, &out, &stderr)
	}
}

type telephonyBrokenOutput struct{}

func (telephonyBrokenOutput) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestTelephonyActionMakesIMSPortabilityIncompleteWithoutCoreEvidence(t *testing.T) {
	flags := pflag.NewFlagSet("telephony", pflag.ContinueOnError)
	action := ConfigureTelephony(flags, Config{Name: "robotelos test telephony", Codes: TestCodes})
	path := filepath.Join(t.TempDir(), "first.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"profile":"ims","checks":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := flags.Parse([]string{"--require-ims-portability", path, path}); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := action(t.Context(), flags.Args(), &out, &stderr); code != TestCodes.Incomplete ||
		!strings.Contains(out.String(), "ims-run-metadata") || stderr.Len() != 0 {
		t.Fatalf("exit %d, out %q, err %q", code, &out, &stderr)
	}
}
