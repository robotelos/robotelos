// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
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

func TestTelephonyActionGradesCompleteIMSRunsAndRejectsSharedCore(t *testing.T) {
	dir := t.TempDir()
	write := func(name, core, image string) string {
		t.Helper()
		digest := func(digit string) string { return "sha256:" + strings.Repeat(digit, 64) }
		record := telephony.NewEvidence(telephony.IMS)
		record.IMSRun = &telephony.IMSRun{
			Core: core, CoreVersion: "1.0", CoreImage: digest(image),
			ASImage: digest("a"), VoiceImage: digest("b"), Fixture: digest("c"),
		}
		for _, check := range []telephony.Check{
			telephony.BeforeAToB, telephony.BeforeBToA, telephony.DuringAToB, telephony.DuringBToA,
			telephony.AssistantToA, telephony.AssistantToB, telephony.AfterAToB, telephony.AfterBToA,
			telephony.AssistantRemoved, telephony.DeniedBeforeConsent, telephony.NoticeToA, telephony.NoticeToB,
			telephony.DuplicateSuppressed, telephony.LeaseRevoked, telephony.IMSOriginating, telephony.IMSTerminating,
			telephony.IMSBypass, telephony.IMSDenied, telephony.IMSHangupCleanup, telephony.IMSFaultIsolated,
		} {
			record.Record(check, true)
		}
		payload, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	first, second := write("first", "core-a", "d"), write("second", "core-b", "e")
	for _, tc := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"one core", []string{"--require-ims", first}, TestCodes.Pass, `"passed":true`},
		{"independent cores", []string{"--require-ims-portability", first, second}, TestCodes.Pass, `"passed":true`},
		{"same core twice", []string{"--require-ims-portability", first, first}, TestCodes.Failed, "independent-cores"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flags := pflag.NewFlagSet("telephony", pflag.ContinueOnError)
			action := ConfigureTelephony(flags, Config{Name: "robotelos test telephony", Codes: TestCodes})
			if err := flags.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			if code := action(t.Context(), flags.Args(), &out, &stderr); code != tc.code ||
				!strings.Contains(out.String(), tc.want) || stderr.Len() != 0 {
				t.Fatalf("exit %d, out %q, err %q", code, &out, &stderr)
			}
		})
	}
}
