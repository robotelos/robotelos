// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/ims/compat/catalog"
	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

func TestRobotelosTelephonyGradesAProfileWithItsOwnExitCodes(t *testing.T) {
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
		{"missing case", func() { delete(evidence.Cases, "isc-no-fork") }, 3, `"missing":["isc-no-fork"]`},
		{"failed case", func() {
			evidence.Cases["isc-no-fork"] = telephony.Result{Outcome: telephony.Fail, Observation: "sent-twice"}
		}, 1, `"fail":["isc-no-fork"]`},
		{"open case", func() {
			evidence.Cases["isc-no-fork"] = telephony.Result{Outcome: telephony.Open, Reason: "no rule yet"}
		}, 3, `"incomplete_because":["open"]`},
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
		code, out := testRun(t, "test", "telephony", path, "--profile", "ims-isc-as-proxy")
		if code != tc.code || !strings.Contains(out, tc.want) {
			t.Errorf("%s: exit %d, want %d:\n%s", tc.name, code, tc.code, out)
		}
	}
}

func TestRobotelosTelephonyHelpNamesTheProfileFlag(t *testing.T) {
	code, out := testRun(t, "test", "telephony", "--help")
	if code != 0 || !strings.Contains(out, "--profile ID") || !strings.Contains(out, "3 incomplete") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}
