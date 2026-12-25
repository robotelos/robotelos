// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/ims/compat/catalog"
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
	if err := os.WriteFile(bad, []byte(`{"version":1,"profile":"sip-lab","checks":{"unknown":true}}`), 0o600); err != nil {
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
		{"invalid schema", []string{bad}, io.Discard, TestCodes.Usage, "unknown telephony check"},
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

func TestTelephonyActionDoesNotPassEvidenceOfAnotherProfile(t *testing.T) {
	action := ConfigureTelephony(nil, Config{Name: "robotelos test telephony", Codes: TestCodes})
	evidence := telephony.NewEvidence(telephony.IMS)
	for _, check := range []telephony.Check{
		telephony.BeforeAToB, telephony.BeforeBToA, telephony.DuringAToB, telephony.DuringBToA, telephony.AssistantToA,
		telephony.AssistantToB, telephony.AfterAToB, telephony.AfterBToA, telephony.AssistantRemoved,
	} {
		evidence.Record(check, true)
	}
	raw, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ims.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := action(t.Context(), []string{path}, &out, &stderr); code != TestCodes.Incomplete ||
		!strings.Contains(out.String(), "not_applicable") || stderr.Len() != 0 {
		t.Fatalf("exit %d, out %q, err %q", code, &out, &stderr)
	}
}

type telephonyBrokenOutput struct{}

func (telephonyBrokenOutput) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

// compatibilityRun is a run in which every case of the embedded catalog passes.
// It stands for a result file. No Application Server has produced it.
func compatibilityRun(t *testing.T) telephony.Run {
	t.Helper()
	cases, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	run := telephony.NewRun(cases.Version, telephony.Standalone, telephony.RunInfo{
		Commit: strings.Repeat("a", 40), ProgramSHA256: "sha256:" + strings.Repeat("b", 64),
		Driver: "driver-1", Fixture: "fixture-1",
	})
	for _, item := range cases.Cases {
		if err := run.Record(item.ID, telephony.Result{Outcome: telephony.Pass}); err != nil {
			t.Fatal(err)
		}
	}
	return run
}

// labRun is the same run as compatibilityRun, made in the IMS lab. No lab has produced it.
func labRun(t *testing.T) telephony.Run {
	t.Helper()
	run := compatibilityRun(t)
	run.Environment = telephony.IMSLab
	run.IMSRun = &telephony.IMSRun{
		Core: "core-1", CoreCommit: strings.Repeat("c", 40), LabSourcesSHA256: "sha256:" + strings.Repeat("d", 64),
	}
	return run
}

func writeEvidence(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "evidence.json")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeRun(t *testing.T, run telephony.Run) string {
	t.Helper()
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	return writeEvidence(t, string(raw))
}

// telephonyCommand parses args with a real flag set, as both programs do.
func telephonyCommand(t *testing.T, codes ExitCodes, stdout io.Writer, args ...string) (code int, stderr string) {
	t.Helper()
	flags := pflag.NewFlagSet("telephony", pflag.ContinueOnError)
	action := ConfigureTelephony(flags, Config{Name: "telephony", Codes: codes})
	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	code = action(t.Context(), flags.Args(), stdout, &errOut)
	return code, errOut.String()
}

var telephonyCodes = map[string]ExitCodes{"test codes": TestCodes, "legacy codes": LegacyCodes}

func TestTelephonyProfileVerdictDecidesTheExitCode(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(telephony.Run)
		code   func(ExitCodes) int
		status string
		list   string
		ids    []string
	}{
		{"every case passes", func(telephony.Run) {}, func(c ExitCodes) int { return c.Pass }, "pass", "missing", nil},
		{
			"one mandatory case is missing", func(r telephony.Run) { delete(r.Cases, "isc-no-fork") },
			func(c ExitCodes) int { return c.Incomplete }, "incomplete", "missing",
			[]string{"isc-no-fork"},
		},
		{
			"one case failed", func(r telephony.Run) {
				r.Cases["isc-no-fork"] = telephony.Result{Outcome: telephony.Fail, Observation: "sent-twice"}
			},
			func(c ExitCodes) int { return c.Failed }, "failed", "fail",
			[]string{"isc-no-fork"},
		},
	} {
		for name, codes := range telephonyCodes {
			t.Run(tc.name+", "+name, func(t *testing.T) {
				run := compatibilityRun(t)
				tc.change(run)
				var out bytes.Buffer
				code, stderr := telephonyCommand(t, codes, &out, "--profile", "ims-isc-as-proxy", writeRun(t, run))
				if code != tc.code(codes) || stderr != "" {
					t.Fatalf("exit %d, want %d, stderr %q", code, tc.code(codes), stderr)
				}
				var verdict map[string]any
				if err := json.Unmarshal(out.Bytes(), &verdict); err != nil {
					t.Fatalf("stdout is not one JSON value: %v\n%s", err, &out)
				}
				var ids []string
				listed, _ := verdict[tc.list].([]any)
				for _, id := range listed {
					ids = append(ids, id.(string))
				}
				if verdict["status"] != tc.status || verdict["profile"] != "ims-isc-as-proxy" || !slices.Equal(ids, tc.ids) {
					t.Errorf("verdict = %s", &out)
				}
			})
		}
	}
}

func TestTelephonyGradesOrdinaryCalls(t *testing.T) {
	const answered, restarted = "call-answered-originating-caller-hangs-up", "call-as-restarted-while-ringing"
	set := func(id string, result telephony.Result) func(telephony.Run) {
		return func(r telephony.Run) { r.Cases[id] = result }
	}
	missing := func(r telephony.Run) { delete(r.Cases, answered) }
	failed := set(answered, telephony.Result{Outcome: telephony.Fail, Observation: "phone-not-reached"})
	blocked := set(answered, telephony.Result{Outcome: telephony.Blocked, Reason: "no capture"})
	open := set(restarted, telephony.Result{Outcome: telephony.Open, Reason: "no rule yet"})
	pass := func(c ExitCodes) int { return c.Pass }
	incomplete := func(c ExitCodes) int { return c.Incomplete }
	for _, tc := range []struct {
		name    string
		changes []func(telephony.Run)
		code    func(ExitCodes) int
		status  string
		because []any
	}{
		{"every call passes", nil, pass, "pass", nil},
		{"one missing", []func(telephony.Run){missing}, incomplete, "incomplete", []any{"missing"}},
		{"one blocked", []func(telephony.Run){blocked}, incomplete, "incomplete", []any{"blocked"}},
		{"one open", []func(telephony.Run){open}, incomplete, "incomplete", []any{"open"}},
		{"open and missing", []func(telephony.Run){open, missing}, incomplete, "incomplete", []any{"open", "missing"}},
		{"one failed", []func(telephony.Run){failed}, func(c ExitCodes) int { return c.Failed }, "failed", nil},
		{"open and failed", []func(telephony.Run){open, failed}, func(c ExitCodes) int { return c.Failed }, "failed", nil},
	} {
		for name, codes := range telephonyCodes {
			t.Run(tc.name+", "+name, func(t *testing.T) {
				run := labRun(t)
				for _, change := range tc.changes {
					change(run)
				}
				var out bytes.Buffer
				code, stderr := telephonyCommand(t, codes, &out, "--profile", "ims-ordinary-calls", writeRun(t, run))
				if code != tc.code(codes) || stderr != "" {
					t.Fatalf("exit %d, want %d, stderr %q", code, tc.code(codes), stderr)
				}
				var verdict struct {
					Status     string `json:"status"`
					Restricted bool   `json:"restricted"`
					Because    []any  `json:"incomplete_because"`
					Declared   struct {
						IMSRun map[string]string `json:"ims_run"`
					} `json:"declared"`
				}
				if err := json.Unmarshal(out.Bytes(), &verdict); err != nil {
					t.Fatalf("stdout is not one JSON value: %v\n%s", err, &out)
				}
				if verdict.Status != tc.status || !verdict.Restricted || !slices.Equal(verdict.Because, tc.because) {
					t.Errorf("verdict = %s", &out)
				}
				want := map[string]string{
					"core": "core-1", "core_commit": strings.Repeat("c", 40), "lab_sources_sha256": "sha256:" + strings.Repeat("d", 64),
				}
				if !maps.Equal(verdict.Declared.IMSRun, want) {
					t.Errorf("declared ims_run = %v, want %v", verdict.Declared.IMSRun, want)
				}
			})
		}
	}
}

func TestTelephonyProfileUsageErrorsPrintNoVerdict(t *testing.T) {
	const profile, calls = "ims-isc-as-proxy", "ims-ordinary-calls"
	complete := writeRun(t, compatibilityRun(t))
	version1 := writeEvidence(t, `{"version":1,"profile":"sip-lab","checks":{}}`)
	unknown := compatibilityRun(t)
	unknown.Cases["isc-none"] = telephony.Result{Outcome: telephony.Pass}
	lab := writeRun(t, labRun(t))
	labWith := func(change func(*telephony.Run)) string {
		run := labRun(t)
		change(&run)
		return writeRun(t, run)
	}
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"empty profile", []string{"--profile=", complete}, []string{`unknown profile ""`, profile}},
		{"empty profile with version 1 file", []string{"--profile=", version1}, []string{`unknown profile ""`, profile}},
		{"unknown profile", []string{"--profile", "none", complete}, []string{`unknown profile "none"`, profile}},
		{"version 1 file with a profile", []string{"--profile", profile, version1}, []string{"read telephony run"}},
		{"version 2 file without a profile", []string{complete}, []string{"telephony evidence"}},
		{"admission and profile", []string{"--require-admission", "--profile", profile, complete}, []string{"--require-admission", "--profile"}},
		{"admission and empty profile", []string{"--require-admission", "--profile=", version1}, []string{"--require-admission", "--profile"}},
		{"unknown case", []string{"--profile", profile, writeRun(t, unknown)}, []string{`unknown case "isc-none"`}},
		{"lab file for the ISC profile", []string{"--profile", profile, lab}, []string{`does not allow the environment "ims-lab"`}},
		{"lab file for the SIP profile", []string{"--profile", "sip-stateless-proxy", lab}, []string{`does not allow the environment "ims-lab"`}},
		{"standalone file for ordinary calls", []string{"--profile", calls, complete}, []string{`does not allow the environment "standalone"`}},
		{"no ims_run", []string{"--profile", calls, labWith(func(r *telephony.Run) { r.IMSRun = nil })}, []string{"needs ims_run"}},
		{"core is latest", []string{"--profile", calls, labWith(func(r *telephony.Run) { r.IMSRun.CoreCommit = "latest" })}, []string{`core_commit "latest"`}},
		{"short commit of the core", []string{"--profile", calls, labWith(func(r *telephony.Run) { r.IMSRun.CoreCommit = "ccccccc" })}, []string{`core_commit "ccccccc"`}},
		{"ims_run of a standalone run", []string{"--profile", calls, labWith(func(r *telephony.Run) { r.Environment = telephony.Standalone })}, []string{"must not have ims_run"}},
		{"no file name", []string{"--profile", profile}, []string{"usage:", "--profile"}},
		{"unreadable file", []string{"--profile", profile, filepath.Join(t.TempDir(), "none.json")}, []string{"none.json"}},
	} {
		for name, codes := range telephonyCodes {
			t.Run(tc.name+", "+name, func(t *testing.T) {
				var out bytes.Buffer
				code, stderr := telephonyCommand(t, codes, &out, tc.args...)
				if code != codes.Usage || out.Len() != 0 {
					t.Errorf("exit %d, want %d, stdout %q", code, codes.Usage, &out)
				}
				for _, want := range tc.want {
					if !strings.Contains(stderr, want) {
						t.Errorf("stderr = %q, want %q in it", stderr, want)
					}
				}
			})
		}
	}
}

func TestTelephonyAdmissionAloneStillGradesVersion1(t *testing.T) {
	path := writeEvidence(t, `{"version":1,"profile":"sip-lab","checks":{}}`)
	var out bytes.Buffer
	code, stderr := telephonyCommand(t, TestCodes, &out, "--require-admission", path)
	if code != TestCodes.Incomplete || stderr != "" || !strings.Contains(out.String(), string(telephony.LeaseRevoked)) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, &out, stderr)
	}
}

func TestTelephonyProfileReportsAClosedOutput(t *testing.T) {
	path := writeRun(t, compatibilityRun(t))
	code, stderr := telephonyCommand(t, TestCodes, telephonyBrokenOutput{}, "--profile", "ims-isc-as-proxy", path)
	if code != TestCodes.Error || !strings.Contains(stderr, "write telephony result") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestTelephonyProfileWithABrokenCatalogIsAnError(t *testing.T) {
	broken := func() (telephony.Catalog, error) { return telephony.Catalog{}, errors.New("broken catalog") }
	var out, stderr bytes.Buffer
	code := gradeProfile(writeRun(t, compatibilityRun(t)), "ims-isc-as-proxy", broken, TestCodes, &out, &stderr)
	if code != TestCodes.Error || out.Len() != 0 || !strings.Contains(stderr.String(), "broken catalog") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, &out, &stderr)
	}
}
