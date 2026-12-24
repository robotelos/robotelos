// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/internal/repo"
)

// --report prints a recorded report with the split of the failed fallback runs, and needs no model.
func TestThePlannerTargetPrintsARecordedReportWithTheFallbackSplit(t *testing.T) {
	base := repo.Path(t, "evalkit", "testdata", "baselines", "planner-qwen3-8b.json")
	code, out, errOut := execEnv(t, nil, "planner", "--report", base)
	if code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", code, out, errOut)
	}
	for _, want := range []string{
		"fallback: 18 runs of cases with a set, 18 failed: set refused 0, no usable plan 0, wrong order 0, no set 6, other 12",
		"  no set: alt-table-time-de (2 calls, codes CHAINED_ALTERNATIVE)",
		"  other, from the labels, 6 runs: a question from the labels of a plan with the wanted sets that failed [no-needless-question right-status]",
		"alt-table-held-en (2 calls, codes DUPLICATE_EFFECT)",
		"wrong order cannot be seen",
		"grader right-alternatives",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if code, _, _ := execEnv(t, nil, "planner", "--report", "nope.json"); code != 2 {
		t.Errorf("an unreadable report is an error, exit %d", code)
	}
}

// A report without a case that wants a set prints no split; a recorded code is printed with its run.
func TestTheFallbackSplitPrintsOnlyWhereACaseWantsASet(t *testing.T) {
	var w bytes.Buffer
	printFallbackSplit(&w, evalkit.PlannerReport{})
	if w.Len() != 0 {
		t.Errorf("nothing to split, nothing printed: %q", w.String())
	}
	run := evalkit.PlannerRun{Got: "PLAN", Calls: 2, Feedback: []string{"ALTERNATIVE_OUTCOME"}, Outcome: evals.VerdictFail}
	want := evalkit.PlannerWant{Status: "PLAN", Capability: "taxi.book", Alternatives: []string{"taxi.book|route.walk"}}
	printFallbackSplit(&w, evalkit.PlannerReport{Cases: []evalkit.PlannerCaseResult{{Case: evalkit.PlannerCase{ID: "alt", Want: want}, Runs: []evalkit.PlannerRun{run}}}})
	if !strings.Contains(w.String(), "  set refused: alt (2 calls, codes ALTERNATIVE_OUTCOME)") {
		t.Errorf("the refused set names its run and code:\n%s", w.String())
	}
}
