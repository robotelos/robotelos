// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

const budgetFile = `{
  "environments": {
    "local": {"stage_p95_ms": {"recognition_ms": 4000, "first_audio_ms": 6000}, "reply_p95_ms": 10000, "min_pass_rate": 0.8, "max_mean_wer": 0.10, "stage_p95_pct": 50, "reply_p95_pct": 50},
    "stg":   {"stage_p95_ms": {"first_audio_ms": 1500}, "reply_p95_ms": 3000, "min_pass_rate": 1, "max_mean_wer": 0.05, "stage_p95_pct": 20}
  }
}`

// The quality thresholds are a file, one entry per environment: what is good on a laptop's CPU is not what is good on a cloud stage.
func TestBudgetsAreReadPerEnvironmentAndTypingMistakesAreRefused(t *testing.T) {
	bs, err := ParseBudgets([]byte(budgetFile))
	if err != nil {
		t.Fatal(err)
	}
	local, ok := bs.For("local")
	if !ok || local.StageP95MS["recognition_ms"] != 4000 || local.ReplyP95MS != 10000 || local.MinPassRate != 0.8 || local.StageP95Pct != 50 {
		t.Errorf("local: %+v %v", local, ok)
	}
	if _, ok := bs.For("dev"); ok {
		t.Error("an environment without an entry has no budget")
	}
	for name, bad := range map[string]string{
		"an unknown field":       `{"environments":{"local":{"stage_p95":{}}}}`,
		"an unknown environment": `{"environments":{"qa":{"reply_p95_ms":1}}}`,
		"an unknown stage":       `{"environments":{"local":{"stage_p95_ms":{"warp_ms":1}}}}`,
		"a negative ceiling":     `{"environments":{"local":{"reply_p95_ms":-1}}}`,
		"a rate above one":       `{"environments":{"local":{"min_pass_rate":1.5}}}`,
		"not json":               `nope`,
		"trailing data":          `{"environments":{}} {}`,
	} {
		if _, err := ParseBudgets([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func reportWith(passed, runs int, replyP95 int64, wer float64, stages map[string]StageStat) Report {
	var m Metrics
	m.Runs, m.Passed, m.ReplyP95MS, m.Replies = runs, passed, replyP95, 1
	m.MeanWER, m.Utterances, m.Stages = wer, 5, stages
	return Report{Format: ReportFormat, K: 1, Environment: "stg", Metrics: m, Specs: []SpecResult{{ID: "a", Runs: []RunResult{{Verdict: evals.VerdictPass}}}}}
}

// A run is checked against the ceilings of its environment, and each way it is over is said in words with the number and the ceiling.
func TestARunIsCheckedAgainstTheBudgetOfItsEnvironment(t *testing.T) {
	bs, _ := ParseBudgets([]byte(budgetFile))
	stg, _ := bs.For("stg")
	good := reportWith(10, 10, 2500, 0.03, map[string]StageStat{"first_audio_ms": {N: 5, P95MS: 1400}})
	if v := stg.Check(good); len(v) != 0 {
		t.Errorf("a run inside every ceiling: %v", v)
	}
	bad := reportWith(8, 10, 4000, 0.09, map[string]StageStat{"first_audio_ms": {N: 5, P95MS: 3900}})
	v := strings.Join(stg.Check(bad), "\n")
	for _, want := range []string{"first_audio_ms", "3900", "1500", "time to the first answer", "4000", "pass rate", "word error rate"} {
		if !strings.Contains(v, want) {
			t.Errorf("the violations do not say %q:\n%s", want, v)
		}
	}
	// A stage the budget names but the run did not measure (a text run) is no violation: nothing was measured.
	text := reportWith(10, 10, 100, 0, nil)
	text.Metrics.Utterances = 0
	if v := stg.Check(text); len(v) != 0 {
		t.Errorf("a run that measured no stage: %v", v)
	}
}

// The relative tolerances of the budget stand in for the flags that were not given; a flag that was given wins.
func TestTheBudgetsTolerancesFillWhatTheFlagsLeaveOut(t *testing.T) {
	bs, _ := ParseBudgets([]byte(budgetFile))
	local, _ := bs.For("local")
	got := local.Tolerance(Tolerance{Failed: 1})
	if got.StageP95Pct != 50 || got.ReplyP95Pct != 50 || got.Failed != 1 {
		t.Errorf("filled %+v", got)
	}
	if got := local.Tolerance(Tolerance{StageP95Pct: 10}); got.StageP95Pct != 10 || got.ReplyP95Pct != 50 {
		t.Errorf("a flag must win: %+v", got)
	}
}
