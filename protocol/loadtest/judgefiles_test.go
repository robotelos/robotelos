// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/repo"
)

func TestTheWindowOfARunIsAtLeastAMinuteAndEvaluatedOneExportIntervalLater(t *testing.T) {
	s := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	const e = 15 * time.Second
	w := NewWindow(s, 20*time.Second, e)
	if w.Start != s || w.End != s.Add(time.Minute) || w.Evaluate != s.Add(75*time.Second) || w.Range != 90*time.Second {
		t.Errorf("short run: %+v", w)
	}
	w = NewWindow(s, 100*time.Second+time.Millisecond, e)
	if w.End != s.Add(100*time.Second+time.Millisecond) || w.Range != 131*time.Second {
		t.Errorf("long run, range rounded up to seconds: %+v", w)
	}
}

func TestJudgingWaitsForTheEndOfTheWindow(t *testing.T) {
	r := judgeRun()
	r.Window = new(NewWindow(r.StartedAt, time.Second, time.Minute))
	r.Duration = time.Second
	ready := r.Window.End.Add(time.Minute)
	if _, err := Judge(r, judgeQueries(), judgeAnswers(t), judgeBaseline(), ready.Add(-time.Nanosecond)); err == nil {
		t.Error("judged before the end of the window plus an export interval")
	}
	if _, err := Judge(r, judgeQueries(), judgeAnswers(t), judgeBaseline(), ready); err != nil {
		t.Error(err)
	}
}

func TestExpressionsAreAskedOverTheRangeOfTheRunAndOnlyWhereTheyApply(t *testing.T) {
	set := QuerySet{ExportInterval: time.Second, Queries: []Query{
		{Name: "a", Expr: "x[$__range] / y[$__range]", Kind: QueryCount, Suites: []string{"fanout"}},
		{Name: "lag", Expr: "z[$__range]", Kind: QueryCount, Suites: []string{"fanout"}, ExceptScenarios: []string{"idle"}},
		{Name: "other", Expr: "o", Kind: QueryCount, Suites: []string{"smoke"}},
	}}
	r := judgeRun()
	r.Scenario, r.Window = "idle", &Window{Range: 90 * time.Second}
	got := set.Expressions(r)
	if len(got) != 1 || got["a"] != "x[90s] / y[90s]" {
		t.Errorf("%v", got)
	}
	r.Window = nil
	judged, err := Judge(r, set, nil, nil, r.StartedAt.Add(r.Duration+time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if q := result(t, judged, "lag", ""); q.Status != StatusNotApplicable {
		t.Errorf("an excluded scenario: %+v", q)
	}
	with, without := set.Queries[1], set.Queries[1]
	without.ExceptScenarios = nil
	if with.Hash() != without.Hash() {
		t.Error("the excluded scenarios changed the hash")
	}
}

func TestAnUnknownExceptedScenarioIsRefused(t *testing.T) {
	const s = `{"export_interval_ns":1,"queries":[{"name":"a","expr":"x","kind":"count","suites":["s"],"except_scenarios":["idle"]}]}`
	if _, err := LoadQueries([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadQueries([]byte(strings.Replace(s, `"idle"`, `"idel"`, 1))); err == nil || !strings.Contains(err.Error(), "idel") {
		t.Errorf("%v", err)
	}
}

func TestTheCommittedQueries(t *testing.T) {
	set, err := LoadQueries([]byte(readFile(t, repo.Path(t, "stress", "queries.json"))))
	if err != nil {
		t.Fatal(err)
	}
	if set.ExportInterval != 15*time.Second {
		t.Errorf("export interval %v", set.ExportInterval)
	}
	for _, q := range set.Queries {
		for _, scenario := range Scenarios {
			if !slices.Contains(q.Suites, scenario) {
				t.Errorf("%s: a single %s run is not judged by it", q.Name, scenario)
			}
		}
		if q.Kind == QueryCount {
			for _, want := range []string{"max_over_time(", "min_over_time(", "unless on() (sum(resets("} {
				if !strings.Contains(q.Expr, want) {
					t.Errorf("%s: no %s", q.Name, want)
				}
			}
			if strings.Contains(q.Expr, "increase(") {
				t.Errorf("%s: increase extrapolates", q.Name)
			}
		}
		if q.Name == "store-operations" {
			// claim_turn is the idle poll of a worker: its count grows with time, not with load.
			const metric = "robotelos_store_operation_duration_seconds_count"
			all := strings.Count(q.Expr, metric)
			without := strings.Count(q.Expr, metric+`{robotelos_store_operation!="claim_turn"}`)
			if all < 3 || without != all {
				t.Errorf("%s: %d of %d selectors exclude claim_turn, want all of at least 3", q.Name, without, all)
			}
		}
		if excluded := len(q.ExceptScenarios) > 0; excluded != (q.Name == "delivery-lag-p99") {
			t.Errorf("%s: except_scenarios %v", q.Name, q.ExceptScenarios)
		}
	}
}

func TestABaselineIsReadByEnvironmentSuiteAndCase(t *testing.T) {
	dir := t.TempDir()
	if b, err := ReadBaseline(dir, "local", "smoke", "case-1"); b != nil || err != nil {
		t.Fatalf("none: %v %v", b, err)
	}
	path := filepath.Join(dir, "baselines", "local", "smoke")
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(path, "case-1.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"environment":"local","queries":{}}`)
	if b, err := ReadBaseline(dir, "local", "smoke", "case-1"); err != nil || b == nil || b.Environment != "local" {
		t.Fatalf("%v %v", b, err)
	}
	write(`{"environment":"local","querys":{}}`)
	if _, err := ReadBaseline(dir, "local", "smoke", "case-1"); err == nil {
		t.Error("an unknown key was accepted")
	}
	for _, bad := range [][3]string{{"..", "smoke", "c"}, {"local", "a/b", "c"}, {"local", "smoke", `..\c`}, {"local", "smoke", ""}} {
		if _, err := ReadBaseline(dir, bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
