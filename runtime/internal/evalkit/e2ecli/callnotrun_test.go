// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func TestAReportSaysThatTheCallPartWasNotRun(t *testing.T) {
	for _, notRun := range []bool{true, false} {
		var out bytes.Buffer
		printReport(&out, e2e.Report{Specs: []e2e.SpecResult{{ID: "phone", Runs: []e2e.RunResult{{Verdict: evals.VerdictPass, Pass: true, CallNotRun: notRun}}}}})
		if got := strings.Contains(out.String(), "the call part of the spec was not run"); got != notRun {
			t.Errorf("said %t, want %t:\n%s", got, notRun, out.String())
		}
	}
}
