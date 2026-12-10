// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// storedRuns are n runs of one case as the judge records them before there is a baseline.
func storedRuns(t *testing.T, n int) []StoredRun {
	t.Helper()
	var out []StoredRun
	for i := range n {
		r := judgeCase(t, judgeRun(), judgeAnswers(t), nil)
		r.Schema, r.RunID = RunSchema, fmt.Sprintf("run-%d", i)
		out = append(out, StoredRun{Path: fmt.Sprintf("dir-%d/run.json", i), Record: r})
	}
	return out
}

func accepted(t *testing.T, runs []StoredRun) Baseline {
	t.Helper()
	got, err := AcceptBaselines(runs, judgeQueries())
	if err != nil {
		t.Fatal(err)
	}
	id := BaselineID{Environment: "local", Suite: "fanout", Case: "fanout", Agent: "mock"}
	b, ok := got[id]
	if len(got) != 1 || !ok {
		t.Fatalf("baselines %+v, want one of %+v", got, id)
	}
	return b
}

// setEvents gives the unlabeled series of the query "events" its value in each run.
func setEvents(runs []StoredRun, values ...float64) {
	for i, v := range values {
		eventsResult(&runs[i].Record).Value = new(v)
	}
}

func eventsResult(r *RunRecord) *QueryResult {
	return &r.Queries[slices.IndexFunc(r.Queries, func(q QueryResult) bool { return q.Query == "events" })]
}

func TestABaselineHoldsMedianMinMaxAndNOfEverySeries(t *testing.T) {
	for _, c := range []struct {
		values []float64
		want   BaselineStats
	}{
		{[]float64{9, 1, 7, 3, 5, 100, 2}, BaselineStats{Median: 5, Min: 1, Max: 100, N: 7}},
		{[]float64{9, 1, 8, 2, 4, 100}, BaselineStats{Median: 6, Min: 1, Max: 100, N: 6}},
	} {
		runs := storedRuns(t, len(c.values))
		setEvents(runs, c.values...)
		b := accepted(t, runs)
		if got := b.Queries["events"].Series[""]; got != c.want {
			t.Errorf("%v: %+v, want %+v", c.values, got, c.want)
		}
		qs := judgeQueries()
		lag := b.Queries["lag-p99"]
		if b.Environment != "local" || !reflect.DeepEqual(b.Load, judgeLoad()) || lag.Commit != "e84bd5ac" || lag.Hash != qs.Queries[0].Hash() ||
			b.Queries["events"].Hash != qs.Queries[1].Hash() || !slices.Equal(slices.Sorted(maps.Keys(lag.Series)), []string{lagSSE, lagWS}) ||
			lag.Series[lagWS] != (BaselineStats{Median: 0.5, Min: 0.5, Max: 0.5, N: len(c.values)}) {
			t.Errorf("baseline %+v", b)
		}
	}
}

func TestEachCaseAndEnvironmentGetsItsOwnBaseline(t *testing.T) {
	runs := storedRuns(t, 18)
	for i := range 6 {
		runs[6+i].Record.Case = "case-a"
		runs[12+i].Record.Target.ExpectedEnvironment = "lab"
	}
	got, err := AcceptBaselines(runs, judgeQueries())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []BaselineID{{"local", "fanout", "fanout", "mock"}, {"local", "fanout", "case-a", "mock"}, {"lab", "fanout", "fanout", "mock"}} {
		if b := got[id]; b.Environment != id.Environment || b.Queries["events"].Series[""].N != 6 {
			t.Errorf("%+v: %+v", id, b)
		}
	}
	if len(got) != 3 {
		t.Errorf("%d baselines", len(got))
	}
}

// Comparisons the judge could not make say nothing against the run itself.
func TestWhatWasNotComparedDoesNotBlockAccepting(t *testing.T) {
	few, otherLoad, changed, missing := judgeBaseline(), judgeBaseline(), judgeBaseline(), judgeBaseline()
	e := few.Queries["events"]
	e.Series = map[string]BaselineStats{"": {N: 2}}
	few.Queries["events"] = e
	otherLoad.Load.Runs = 9
	e = changed.Queries["events"]
	e.Hash = "other"
	changed.Queries["events"] = e
	delete(missing.Queries["lag-p99"].Series, lagSSE)
	for name, base := range map[string]*Baseline{"no baseline": nil, "n below 6": few, "other load": otherLoad, "changed hash": changed, "series missing from the baseline": missing} {
		runs := storedRuns(t, 6)
		runs[2].Record.Queries = judgeCase(t, judgeRun(), judgeAnswers(t), base).Queries
		if !slices.ContainsFunc(runs[2].Record.Queries, func(q QueryResult) bool { return q.Status == StatusNotJudged }) {
			t.Fatalf("%s: nothing was left unjudged", name)
		}
		if got, err := AcceptBaselines(runs, judgeQueries()); err != nil || len(got) != 1 {
			t.Errorf("%s: %d %v", name, len(got), err)
		}
	}
}

func TestARecordThatCannotBeAcceptedIsRefusedAndNamed(t *testing.T) {
	objective := func(r *RunRecord, quantile string, most int64) {
		r.Objectives.Applied = []Objective{{Metric: "latency", Op: "ListAgents", Quantile: quantile, MaxNS: most}}
	}
	for name, c := range map[string]struct {
		change func(*RunRecord)
		want   string
	}{
		"duplicate run id":     {func(r *RunRecord) { r.RunID = "run-0" }, "run id"},
		"another load":         {func(r *RunRecord) { r.Load.Warmup++ }, "load"},
		"another commit":       {func(r *RunRecord) { r.Git.Commit = "abc" }, "commit"},
		"another query hash":   {func(r *RunRecord) { eventsResult(r).Hash = "other" }, "queries.json"},
		"no query hash":        {func(r *RunRecord) { eventsResult(r).Hash = "" }, "queries.json"},
		"dirty":                {func(r *RunRecord) { r.Git.Dirty = true }, "dirty"},
		"no load":              {func(r *RunRecord) { r.Load = nil }, "no load"},
		"no window":            {func(r *RunRecord) { r.Window = nil }, "no window"},
		"no queries":           {func(r *RunRecord) { r.Queries = nil }, "no queries"},
		"a query missing":      {func(r *RunRecord) { r.Queries = r.Queries[:len(r.Queries)-1] }, "events"},
		"only not applicable":  {func(r *RunRecord) { eventsResult(r).Status = StatusNotApplicable }, "events"},
		"no value":             {func(r *RunRecord) { eventsResult(r).Value = nil }, "no value"},
		"query error":          {func(r *RunRecord) { eventsResult(r).Error = "401" }, "401"},
		"unreachable":          {func(r *RunRecord) { eventsResult(r).Unreachable = true }, "reached"},
		"query failed":         {func(r *RunRecord) { eventsResult(r).Status = StatusFail }, "delete"},
		"other label sets":     {func(r *RunRecord) { eventsResult(r).Series = `a="b"` }, "label sets"},
		"one series more":      {func(r *RunRecord) { q := *eventsResult(r); q.Series = `a="b"`; r.Queries = append(r.Queries, q) }, "label sets"},
		"error":                {func(r *RunRecord) { r.Error = "boom" }, "boom"},
		"cancelled":            {func(r *RunRecord) { r.Cancelled = true }, "cancelled"},
		"generator":            {func(r *RunRecord) { r.Generator.Usable = false }, "generator"},
		"cleanup not done":     {func(r *RunRecord) { r.Cleanup.Done = false }, "cleanup"},
		"leftovers":            {func(r *RunRecord) { r.Cleanup.Leftovers = []string{"x"} }, "cleanup"},
		"oracle failed":        {func(r *RunRecord) { r.Oracle = []OracleResult{{Rule: "R1", Status: StatusFail}} }, "R1"},
		"oracle violations":    {func(r *RunRecord) { r.Oracle = []OracleResult{{Rule: "R1", Status: StatusPass, Violations: 1}} }, "R1"},
		"oracle not judged":    {func(r *RunRecord) { r.Oracle = []OracleResult{{Rule: "R1", Status: StatusNotJudged}} }, "R1"},
		"fuzz crashers":        {func(r *RunRecord) { r.Fuzz = []FuzzResult{{Target: "FuzzX", Crashers: []Crasher{{}}}} }, "FuzzX"},
		"metric failures":      {func(r *RunRecord) { r.Metrics[0].Failures = 2 }, "failures"},
		"objective missed":     {func(r *RunRecord) { objective(r, "p99", 1) }, "objective"},
		"objective unmeasured": {func(r *RunRecord) { objective(r, "p12", int64(time.Hour)) }, "objective"},
		"no environment":       {func(r *RunRecord) { r.Target.Class = "non-production" }, "environment"},
		"conflicting":          {func(r *RunRecord) { r.Target.ExpectedEnvironment, r.Target.StatedEnvironment = "a", "b" }, "environment"},
		"unsafe environment":   {func(r *RunRecord) { r.Target.ExpectedEnvironment = ".." }, "environment"},
		"unsafe suite":         {func(r *RunRecord) { r.Suite = "../x" }, "suite"},
		"unsafe case":          {func(r *RunRecord) { r.Case = `a\b` }, "case"},
	} {
		runs := storedRuns(t, 7)
		c.change(&runs[3].Record)
		got, err := AcceptBaselines(runs, judgeQueries())
		if err == nil || got != nil {
			t.Errorf("%s: accepted %+v, %v", name, got, err)
			continue
		}
		if !strings.Contains(err.Error(), "dir-3/run.json") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: the error lacks the path or %q: %v", name, c.want, err)
		}
	}
}

func TestOneRefusedGroupRefusesThemAll(t *testing.T) {
	runs := storedRuns(t, 11)
	for i := 6; i < 11; i++ {
		runs[i].Record.Case = "short"
	}
	got, err := AcceptBaselines(runs, judgeQueries())
	if got != nil || err == nil || !strings.Contains(err.Error(), "5 runs") || !strings.Contains(err.Error(), "dir-6/run.json") {
		t.Errorf("%+v %v", got, err)
	}
	if got, err := AcceptBaselines(nil, judgeQueries()); got != nil || err == nil {
		t.Errorf("no runs: %+v %v", got, err)
	}
}

func TestAQueryFileChangedSinceTheRunsRefusesThem(t *testing.T) {
	qs := judgeQueries()
	qs.Queries[1].Expr = "events2"
	if _, err := AcceptBaselines(storedRuns(t, 6), qs); err == nil || !strings.Contains(err.Error(), "queries.json") {
		t.Errorf("%v", err)
	}
}

func TestReadingARecordChecksItsSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	write := func(body string) {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"schema":"robotelos.stressrun/1","run_id":"a","added_later":1}`)
	if r, err := ReadRecord(path); err != nil || r.Path != path || r.Record.RunID != "a" {
		t.Errorf("%+v %v", r, err)
	}
	for name, c := range map[string][2]string{
		"another schema": {`{"schema":"robotelos.stressrun/2","run_id":7}`, "schema"},
		"no schema":      {`{}`, "schema"},
		"no JSON":        {`<`, path},
		"a wrong type":   {`{"schema":"robotelos.stressrun/1","run_id":7}`, path},
	} {
		write(c[0])
		if _, err := ReadRecord(path); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ReadRecord(path + ".none"); err == nil {
		t.Error("a missing file was read")
	}
}

func TestAWrittenBaselineIsReadBackAndDeterministic(t *testing.T) {
	dir := t.TempDir()
	b := accepted(t, storedRuns(t, 6))
	id := BaselineID{Environment: "local", Suite: "fanout", Case: "fanout"}
	var files []string
	for range 2 { // the second write overwrites
		paths, err := WriteBaselines(dir, map[BaselineID]Baseline{id: b})
		if err != nil || !slices.Equal(paths, []string{filepath.Join(dir, "baselines", "local", "fanout", "fanout.json")}) {
			t.Fatalf("%q %v", paths, err)
		}
		files = append(files, readFile(t, paths[0]))
	}
	got, err := ReadBaseline(dir, "local", "fanout", "fanout")
	if err != nil || got == nil || !reflect.DeepEqual(*got, b) || files[0] != files[1] || !strings.HasSuffix(files[0], "}\n") || !json.Valid([]byte(files[0])) {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := WriteBaselines(dir, map[BaselineID]Baseline{{Environment: "..", Suite: "a", Case: "b"}: b}); err == nil {
		t.Error("an unsafe name was written")
	}
	if err := os.WriteFile(filepath.Join(dir, "baselines", "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteBaselines(dir, map[BaselineID]Baseline{{Environment: "file", Suite: "a", Case: "b"}: b}); err == nil {
		t.Error("a write below a file succeeded")
	}
}
