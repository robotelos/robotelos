// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"strings"
	"testing"
)

func TestARunWithAFailedRuleIsFAILAndExitsOne(t *testing.T) {
	r := sampleRun()
	r.Oracle = append(r.Oracle, OracleResult{Rule: "CP-A1", Status: StatusFail, Violations: 1, Sample: []string{"agent a1"}})
	got, err := newWriter(t).Finish(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Verdict != VerdictFail || got.ExitCode() != 1 {
		t.Fatalf("verdict %s, exit %d", got.Verdict, got.ExitCode())
	}
	if !strings.Contains(strings.Join(got.Reasons, "\n"), "CP-A1") {
		t.Fatalf("the rule is not named: %v", got.Reasons)
	}
}

func TestTheVerdictAndExitCodeOfARun(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*RunRecord)
		want Verdict
		exit int
	}{
		{"clean", func(*RunRecord) {}, VerdictPass, 0},
		{"a rule not judged", func(r *RunRecord) { r.Oracle[0].Status = StatusNotJudged }, VerdictIncomplete, 3},
		{"an unknown status word", func(r *RunRecord) { r.Oracle[0].Status = "OK" }, VerdictIncomplete, 3},
		{"violations beside a PASS", func(r *RunRecord) { r.Oracle[0].Violations = 1 }, VerdictFail, 1},
		{"not applicable is ignored", func(r *RunRecord) {
			r.Oracle = append(r.Oracle, OracleResult{Rule: "CP-O1", Status: StatusNotApplicable})
		}, VerdictPass, 0},
		{"unusable generator", func(r *RunRecord) { r.Generator.Usable = false }, VerdictIncomplete, 3},
		{"a failed call", func(r *RunRecord) { r.Metrics[0].Failures = 1 }, VerdictFail, 1},
		{"a crasher", func(r *RunRecord) {
			r.Fuzz = []FuzzResult{{Target: "FuzzX", Execs: 5, Crashers: []Crasher{{CorpusPath: "testdata/fuzz/FuzzX/a"}}}}
		}, VerdictFail, 1},
		{"a missed objective", func(r *RunRecord) { r.Objectives.Applied[0].MaxNS = 1 }, VerdictFail, 1},
		{"an objective that is met exactly", func(r *RunRecord) { r.Objectives.Applied[0].MaxNS = 4000000 }, VerdictPass, 0},
		{"an objective without its metric", func(r *RunRecord) { r.Objectives.Applied[0].Op = "GetAgent" }, VerdictIncomplete, 3},
		{"an objective on an unknown quantile", func(r *RunRecord) { r.Objectives.Applied[0].Quantile = "p42" }, VerdictIncomplete, 3},
		{"a leftover", func(r *RunRecord) { r.Cleanup.Leftovers = []string{"account stress-1"} }, VerdictIncomplete, 3},
		{"cleanup not done", func(r *RunRecord) { r.Cleanup.Done = false }, VerdictIncomplete, 3},
		{"nothing was judged", func(r *RunRecord) {
			r.Oracle, r.Metrics, r.Objectives = nil, nil, Objectives{}
		}, VerdictIncomplete, 3},
		{"the run could not be carried out", func(r *RunRecord) { r.Error = "database did not start" }, VerdictTechnicalError, 4},
		{"a failure wins over an error", func(r *RunRecord) {
			r.Error, r.Oracle[0].Status = "later step broke", StatusFail
		}, VerdictFail, 1},
		{"an error wins over incomplete", func(r *RunRecord) { r.Error, r.Generator.Usable = "x", false }, VerdictTechnicalError, 4},
		{"cancelled", func(r *RunRecord) { r.Cancelled = true }, VerdictIncomplete, 5},
		{"cancelled with a failure", func(r *RunRecord) { r.Cancelled, r.Oracle[0].Status = true, StatusFail }, VerdictFail, 5},
	}
	for _, c := range cases {
		r := sampleRun()
		c.mod(&r)
		got := r.Judged()
		if got.Verdict != c.want || got.ExitCode() != c.exit {
			t.Errorf("%s: %s exit %d, want %s exit %d (%v)", c.name, got.Verdict, got.ExitCode(), c.want, c.exit, got.Reasons)
		}
		if got.Verdict != VerdictPass && len(got.Reasons) == 0 {
			t.Errorf("%s: no reason", c.name)
		}
		if len(got.Warnings) != 0 {
			t.Errorf("%s: warnings %v", c.name, got.Warnings)
		}
	}
	if (RunRecord{}).ExitCode() == 0 {
		t.Error("a record that was never judged exits 0")
	}
}

// The same missed objective gives the same verdict wherever the run was made (plan 8.5).
func TestAMissedObjectiveIsFAILOnWindowsAndLinux(t *testing.T) {
	for _, os := range []string{"windows", "linux"} {
		r := sampleRun()
		r.Environment.OS = os
		r.Objectives = Objectives{Applied: []Objective{{Metric: "latency", Op: "ListAgents", Quantile: "p99", MaxNS: 1}}}
		got := r.Judged()
		if got.Verdict != VerdictFail || got.ExitCode() != ExitFail {
			t.Errorf("%s: %s exit %d, want FAIL (%v)", os, got.Verdict, got.ExitCode(), got.Reasons)
		}
		if !strings.Contains(strings.Join(got.Reasons, "\n"), "objective missed") || len(got.Warnings) != 0 {
			t.Errorf("%s: reasons %v, warnings %v", os, got.Reasons, got.Warnings)
		}
	}
}
