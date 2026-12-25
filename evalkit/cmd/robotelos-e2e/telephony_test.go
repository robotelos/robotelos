// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/ims/compat/catalog"
	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

func TestE2ETelephonyGradesAProfileWithItsOwnExitCodes(t *testing.T) {
	cases, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	evidence := telephony.NewRun(cases.Version, telephony.Standalone, telephony.RunInfo{
		Commit: strings.Repeat("a", 40), ProgramSHA256: "sha256:" + strings.Repeat("b", 64),
		Driver: "driver-1", Fixture: "fixture-1",
	})
	for _, item := range cases.Cases {
		evidence.Cases[item.ID] = telephony.Result{Outcome: telephony.Pass}
	}
	path := filepath.Join(t.TempDir(), "evidence.json")
	for _, tc := range []struct {
		name   string
		change func()
		code   int
		want   string
	}{
		{"complete", func() {}, 0, `"status":"pass"`},
		{"missing case", func() { delete(evidence.Cases, "isc-no-fork") }, 1, `"missing":["isc-no-fork"]`},
		{"failed case", func() {
			evidence.Cases["isc-no-fork"] = telephony.Result{Outcome: telephony.Fail, Observation: "sent-twice"}
		}, 1, `"fail":["isc-no-fork"]`},
		{"open case", func() {
			evidence.Cases["isc-no-fork"] = telephony.Result{Outcome: telephony.Open, Reason: "no rule yet"}
		}, 1, `"incomplete_because":["open"]`},
		{"unknown case", func() { evidence.Cases["isc-none"] = telephony.Result{Outcome: telephony.Pass} }, 2, `unknown case "isc-none"`},
	} {
		tc.change()
		raw, err := json.Marshal(evidence)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := runCLI(t, "telephony", path, "--profile", "ims-isc-as-proxy")
		out += errOut
		if code != tc.code || !strings.Contains(out, tc.want) {
			t.Errorf("%s: exit %d, want %d:\n%s", tc.name, code, tc.code, out)
		}
	}
}

func TestE2ETelephonyHelpNamesTheProfileFlag(t *testing.T) {
	code, out, errOut := runCLI(t, "telephony", "--help")
	if code != 0 || errOut != "" || !strings.Contains(out, "--profile ID") || !strings.Contains(out, "1 failed or incomplete") {
		t.Errorf("exit %d, stderr %q:\n%s", code, errOut, out)
	}
}
