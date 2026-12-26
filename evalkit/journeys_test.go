// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
)

// The report of the live lane groups the runs by model and prompt versions and counts the judge only where it judged
// (robotelos/robotelos#974).
func TestTheJourneyReportGroupsByModelAndPrompts(t *testing.T) {
	lines := `{"spec":"a","model":"m1","prompts":{"planner":"21","narrator":"51"},"criteria":3,"calls":{"planner":2,"narrator":3},"seconds":10,` +
		`"judged":[{"rubric":"serves_the_request","verdict":"PASS"},{"rubric":"no_unsupported_success","verdict":"NOT_JUDGED"}]}
{"spec":"a","model":"m1","prompts":{"narrator":"51","planner":"21"},"criteria":3,"failed":["agent_said x : missing"],"calls":{"planner":4},"seconds":30,` +
		`"judged":[{"rubric":"serves_the_request","verdict":"FAIL"}]}

{"spec":"b","model":"m2","prompts":{"planner":"21"},"criteria":1,"error":"model down","calls":{},"seconds":1}
`
	runs, err := evalkit.ReadJourneyRuns(strings.NewReader(lines))
	if err != nil || len(runs) != 3 {
		t.Fatalf("%d runs: %v", len(runs), err)
	}
	if !runs[0].Passed() || runs[1].Passed() || runs[2].Passed() {
		t.Errorf("passed: %v %v %v", runs[0].Passed(), runs[1].Passed(), runs[2].Passed())
	}
	var b strings.Builder
	if err := evalkit.SummarizeJourneys(&b, runs); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"## m1", "Prompts: narrator@51 planner@21", "| a | 2 | 1/2 | not judged | 1/2 | 4.5 | 20 |", "Criteria held in 1 of 2 runs.",
		"## m2", "| b | 1 | 0/1 | 0.0 | 1 |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if _, err := evalkit.ReadJourneyRuns(strings.NewReader("{not json")); err == nil {
		t.Error("a broken line was read")
	}
}
