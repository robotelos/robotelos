// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	lagWS  = `robotelos_transport="ws"`
	lagSSE = `robotelos_transport="sse"`
)

func judgeQueries() QuerySet {
	return QuerySet{ExportInterval: time.Minute, Queries: []Query{
		{Name: "lag-p99", Expr: "lag", Kind: QueryTiming, Suites: []string{"fanout"}, Tolerance: new(0.25)},
		{Name: "events", Expr: "events", Kind: QueryCount, Suites: []string{"fanout"}},
	}}
}

// judgeRun is a clean run of the suite the queries are for, on a stack it started.
func judgeRun() RunRecord {
	r := sampleRun()
	r.Suite = "fanout"
	r.Target = RunTarget{Name: "local", Class: TargetClassStarted}
	r.Load = judgeLoad()
	r.Window = new(NewWindow(r.StartedAt, r.Duration, time.Minute))
	return r
}

func judgeLoad() *Load {
	return &Load{Scenario: "fanout", Params: map[string]string{"followers": "10", "events": "200"}, Warmup: 20, Runs: 1, Transport: "ws"}
}

// judgeBaseline accepts the recorded answers: ws up to 0.4 s (0.5 s with tolerance), sse up to
// 0.2 s, and 120 events.
func judgeBaseline() *Baseline {
	qs := judgeQueries()
	return &Baseline{Environment: "local", Load: judgeLoad(), Queries: map[string]QueryBaseline{
		"lag-p99": {Hash: qs.Queries[0].Hash(), Commit: "0ld", Series: map[string]BaselineStats{
			lagWS:  {Median: 0.3, Min: 0.2, Max: 0.4, N: 6},
			lagSSE: {Median: 0.15, Min: 0.12, Max: 0.2, N: 6},
		}},
		"events": {Hash: qs.Queries[1].Hash(), Commit: "0ld", Series: map[string]BaselineStats{
			"": {Median: 120, Min: 120, Max: 120, N: 6},
		}},
	}}
}

func recorded(t *testing.T, file string) Answer {
	t.Helper()
	return ParseAnswer([]byte(readFile(t, filepath.Join("testdata", "prometheus", file))))
}

func judgeAnswers(t *testing.T) map[string]Answer {
	t.Helper()
	return map[string]Answer{"lag-p99": recorded(t, "lag.json"), "events": recorded(t, "count.json")}
}

func judgeCase(t *testing.T, r RunRecord, answers map[string]Answer, b *Baseline) RunRecord {
	t.Helper()
	got, err := Judge(r, judgeQueries(), answers, b, r.StartedAt.Add(r.Duration+time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func result(t *testing.T, r RunRecord, query, series string) QueryResult {
	t.Helper()
	for _, q := range r.Queries {
		if q.Query == query && q.Series == series {
			return q
		}
	}
	t.Fatalf("no result for %s{%s}: %+v", query, series, r.Queries)
	return QueryResult{}
}

func wantVerdict(t *testing.T, r RunRecord, want Verdict, reasons ...string) {
	t.Helper()
	all := strings.Join(r.Reasons, "\n")
	if r.Verdict != want {
		t.Errorf("verdict %s, want %s: %v", r.Verdict, want, r.Reasons)
	}
	for _, s := range reasons {
		if !strings.Contains(all, s) {
			t.Errorf("reasons lack %q: %v", s, r.Reasons)
		}
	}
}

// onlyQueries leaves nothing but the queries to judge the run by.
func onlyQueries(r RunRecord) RunRecord {
	r.Metrics, r.Oracle, r.Objectives = nil, nil, Objectives{}
	return r
}

func TestARunWithinItsBaselineIsPASSAndAJudgedQueryCounts(t *testing.T) {
	got := judgeCase(t, onlyQueries(judgeRun()), judgeAnswers(t), judgeBaseline())
	wantVerdict(t, got, VerdictPass)
	// 0.5 s is exactly max times 1.25; sse is below its minimum, which passes for a timing.
	ws, sse := result(t, got, "lag-p99", lagWS), result(t, got, "lag-p99", lagSSE)
	if ws.Status != StatusPass || ws.Value == nil || *ws.Value != 0.5 || ws.Baseline == nil || ws.Baseline.Max != 0.4 || sse.Status != StatusPass || sse.Reason != "" {
		t.Errorf("ws %+v, sse %+v", ws, sse)
	}
}

func TestARegressionBeyondToleranceIsFAILWithTheQueryAndBothValues(t *testing.T) {
	b := judgeBaseline()
	b.Queries["lag-p99"].Series[lagWS] = BaselineStats{Median: 0.3, Min: 0.2, Max: 0.39, N: 6}
	for _, env := range []string{"local", "dev", "prod"} {
		r := judgeRun()
		r.Target.StatedEnvironment, b.Environment = env, env
		got := judgeCase(t, r, judgeAnswers(t), b)
		wantVerdict(t, got, VerdictFail, "lag-p99", lagWS, "run 0.5", "median 0.3", "max 0.39")
		if result(t, got, "lag-p99", lagWS).Status != StatusFail || result(t, got, "lag-p99", lagSSE).Status != StatusPass {
			t.Errorf("each label set is judged on its own: %+v", got.Queries)
		}
	}
}

func TestACountAboveTheBaselineIsFAILWhateverTheTolerance(t *testing.T) {
	b := judgeBaseline()
	b.Queries["events"].Series[""] = BaselineStats{Median: 118, Min: 117, Max: 118, N: 6}
	qs := judgeQueries()
	qs.Queries[1].Tolerance = new(10.0)
	r := judgeRun()
	got, err := Judge(r, qs, judgeAnswers(t), b, r.StartedAt.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	wantVerdict(t, got, VerdictFail, "events", "run 120", "max 118", "at most 119")
}

// A count that varies in its baseline may exceed the largest value by the spread of the baseline;
// a constant one may not grow at all. A timing is limited by its tolerance, not by the spread.
func TestTheLimitOfACountIsTheMaximumPlusTheSpreadOfItsBaseline(t *testing.T) {
	count := Query{Kind: QueryCount}
	timing := Query{Kind: QueryTiming, Tolerance: new(0.25)}
	varying := BaselineStats{Median: 141, Min: 139, Max: 144, N: 6}
	constant := BaselineStats{Median: 5, Min: 5, Max: 5, N: 6}
	for _, c := range []struct {
		q     Query
		b     BaselineStats
		value float64
		want  Status
		limit float64
	}{
		{count, varying, 146, StatusPass, 149},
		{count, varying, 149, StatusPass, 149},
		{count, varying, 150, StatusFail, 149},
		{count, constant, 5, StatusPass, 5},
		{count, constant, 6, StatusFail, 5},
		{timing, varying, 180, StatusPass, 180},
		{timing, varying, 181, StatusFail, 180},
	} {
		got := judgedOne(t, c.q, c.b, c.value)
		if got.Status != c.want || got.Limit == nil || *got.Limit != c.limit || (c.want == StatusPass && got.Reason != "") {
			t.Errorf("%s %v against %v..%v: %+v, want %s with limit %v", c.q.Kind, c.value, c.b.Min, c.b.Max, got, c.want, c.limit)
		}
	}
}

// judgedOne judges one value of a query named "one" against a baseline with those stats, through
// the function that judges a run, and returns its only result.
func judgedOne(t *testing.T, q Query, b BaselineStats, value float64) QueryResult {
	t.Helper()
	q.Name, q.Expr = "one", "one"
	return judgedWith(t, q, &b, value)
}

// judgedWith is judgedOne with a baseline that may be absent (nil) and so judges nothing.
func judgedWith(t *testing.T, q Query, b *BaselineStats, value float64) QueryResult {
	t.Helper()
	base := &Baseline{Environment: "local", Load: judgeLoad(), Queries: map[string]QueryBaseline{}}
	if b != nil {
		base.Queries["one"] = QueryBaseline{Hash: q.Hash(), Commit: "0ld", Series: map[string]BaselineStats{"": *b}}
	}
	out := judgeQuery(q, judgeRun(), Answer{Samples: []Sample{{Value: value}}}, base)
	if len(out) != 1 {
		t.Fatalf("%d results: %+v", len(out), out)
	}
	return out[0]
}

func TestAJudgedQueryStatesItsLimitAsANumber(t *testing.T) {
	for name, c := range map[string]struct {
		q      Query
		b      BaselineStats
		value  float64
		status Status
		limit  float64
	}{
		"a varying count":   {Query{Kind: QueryCount}, BaselineStats{Median: 141, Min: 139, Max: 144, N: 6}, 149, StatusPass, 149},
		"a varying count 2": {Query{Kind: QueryCount}, BaselineStats{Median: 141, Min: 139, Max: 144, N: 6}, 150, StatusFail, 149},
		"a constant count":  {Query{Kind: QueryCount}, BaselineStats{Median: 7, Min: 7, Max: 7, N: 6}, 7, StatusPass, 7},
		"a timing passes":   {Query{Kind: QueryTiming, Tolerance: new(0.5)}, BaselineStats{Median: 80, Min: 60, Max: 100, N: 6}, 150, StatusPass, 150},
		"a timing fails":    {Query{Kind: QueryTiming, Tolerance: new(0.5)}, BaselineStats{Median: 80, Min: 60, Max: 100, N: 6}, 151, StatusFail, 150},
	} {
		got := judgedOne(t, c.q, c.b, c.value)
		if got.Status != c.status || got.Limit == nil || *got.Limit != c.limit {
			t.Errorf("%s: %+v, want %s with limit %v", name, got, c.status, c.limit)
		}
		if c.status == StatusFail && !strings.HasSuffix(got.Reason, "at most "+strconv.FormatFloat(c.limit, 'g', -1, 64)) {
			t.Errorf("%s: the reason does not end with the limit: %q", name, got.Reason)
		}
	}
}

func TestAQueryThatWasNotComparedHasNoLimit(t *testing.T) {
	count := Query{Name: "one", Expr: "one", Kind: QueryCount}
	small := BaselineStats{Median: 5, Min: 5, Max: 5, N: minBaselineRuns - 1}
	for name, got := range map[string]QueryResult{
		"no data":       judgeQuery(count, judgeRun(), Answer{}, judgeBaseline())[0],
		"no baseline":   judgedWith(t, count, nil, 5),
		"baseline few":  judgedWith(t, count, &small, 5),
		"unreachable":   judgeQuery(count, judgeRun(), Answer{Unreachable: true, Error: "x"}, judgeBaseline())[0],
		"no NaN number": judgeQuery(count, judgeRun(), Answer{Samples: []Sample{{Value: math.NaN()}}}, judgeBaseline())[0],
	} {
		if got.Limit != nil {
			t.Errorf("%s: limit %v for %+v", name, *got.Limit, got)
		}
	}
}

func TestACountBelowTheBaselinePassesAndIsNotedAsAnImprovement(t *testing.T) {
	b := judgeBaseline()
	b.Queries["events"].Series[""] = BaselineStats{Median: 130, Min: 125, Max: 140, N: 6}
	got := judgeCase(t, judgeRun(), judgeAnswers(t), b)
	wantVerdict(t, got, VerdictPass)
	q := result(t, got, "events", "")
	if q.Status != StatusPass || !strings.Contains(q.Reason, "improvement") || len(got.Reasons) != 0 {
		t.Errorf("%+v, reasons %v", q, got.Reasons)
	}
}

func TestAQueryWithoutDataIsINCOMPLETE(t *testing.T) {
	for _, file := range []string{"empty.json", "nan.json"} {
		answers := judgeAnswers(t)
		answers["lag-p99"] = recorded(t, file)
		got := judgeCase(t, judgeRun(), answers, judgeBaseline())
		wantVerdict(t, got, VerdictIncomplete, "lag-p99", "no data")
		for _, q := range got.Queries {
			if q.Query == "lag-p99" && (q.Value != nil || q.Status != StatusNotJudged) {
				t.Errorf("%s: %+v", file, q)
			}
		}
	}
	answers := judgeAnswers(t)
	delete(answers, "events")
	wantVerdict(t, judgeCase(t, judgeRun(), answers, judgeBaseline()), VerdictIncomplete, "events", "no data")
}

func TestAMissingSeriesIsINCOMPLETEAndNamed(t *testing.T) {
	b := judgeBaseline()
	delete(b.Queries["lag-p99"].Series, lagSSE)
	wantVerdict(t, judgeCase(t, judgeRun(), judgeAnswers(t), b), VerdictIncomplete, lagSSE, "missing from the baseline")
	b = judgeBaseline()
	b.Queries["lag-p99"].Series[`robotelos_transport="grpc"`] = BaselineStats{Median: 1, Min: 1, Max: 1, N: 6}
	wantVerdict(t, judgeCase(t, judgeRun(), judgeAnswers(t), b), VerdictIncomplete, `robotelos_transport="grpc"`, "missing from the run")
}

func TestARunWithoutAUsableBaselineIsINCOMPLETE(t *testing.T) {
	wantVerdict(t, judgeCase(t, judgeRun(), judgeAnswers(t), nil), VerdictIncomplete, "no baseline")
	b := judgeBaseline()
	delete(b.Queries, "events")
	wantVerdict(t, judgeCase(t, judgeRun(), judgeAnswers(t), b), VerdictIncomplete, "events", "no baseline")
}

func TestABaselineOfFewerThanSixRunsIsINCOMPLETE(t *testing.T) {
	b := judgeBaseline()
	b.Queries["events"].Series[""] = BaselineStats{Median: 1, Min: 1, Max: 1, N: 5}
	wantVerdict(t, judgeCase(t, judgeRun(), judgeAnswers(t), b), VerdictIncomplete, "events", "5 runs")
}

func TestAChangedQueryIsNotComparedButAnotherCommitIs(t *testing.T) {
	b := judgeBaseline()
	e := b.Queries["events"]
	e.Hash = Query{Expr: "other", Kind: QueryCount}.Hash()
	b.Queries["events"] = e
	wantVerdict(t, judgeCase(t, judgeRun(), judgeAnswers(t), b), VerdictIncomplete, "events", "query changed")

	q := judgeQueries().Queries[0]
	same, other := q, q
	same.Tolerance, same.Suites = new(9.0), []string{"x"}
	other.Kind = QueryCount
	if len(q.Hash()) != 64 || q.Hash() != same.Hash() || q.Hash() == other.Hash() {
		t.Errorf("the hash is of expression and kind: %q %q %q", q.Hash(), same.Hash(), other.Hash())
	}
	// judgeBaseline states the commit "0ld", the run another one.
	wantVerdict(t, judgeCase(t, judgeRun(), judgeAnswers(t), judgeBaseline()), VerdictPass)
}

func TestRunsOfDifferentEnvironmentsAreNotCompared(t *testing.T) {
	b := judgeBaseline()
	b.Environment = "dev"
	got := judgeCase(t, judgeRun(), judgeAnswers(t), b)
	wantVerdict(t, got, VerdictIncomplete, "not compared", "dev", "local")
	if q := result(t, got, "events", ""); q.Baseline != nil {
		t.Errorf("another environment's numbers are in the result: %+v", q)
	}

	r := judgeRun()
	r.Target.Class = "non-production"
	wantVerdict(t, judgeCase(t, r, judgeAnswers(t), judgeBaseline()), VerdictIncomplete, "no environment stated")

	for _, c := range []struct {
		target RunTarget
		key    string
		ok     bool
	}{
		{RunTarget{Class: TargetClassStarted}, "local", true},
		{RunTarget{Class: TargetClassStarted, StatedEnvironment: "dev"}, "dev", true},
		{RunTarget{StatedEnvironment: "perf-7"}, "perf-7", true},
		{RunTarget{Name: "host-1"}, "", false},
	} {
		if key, ok := BaselineKey(c.target); key != c.key || ok != c.ok {
			t.Errorf("%+v: %q %v", c.target, key, ok)
		}
	}
}

func TestARunOfAnotherLoadThanTheBaselinesIsNotCompared(t *testing.T) {
	for name, change := range map[string]func(*RunRecord, *Baseline){
		"scenario":              func(r *RunRecord, _ *Baseline) { r.Load.Scenario = "many" },
		"params":                func(r *RunRecord, _ *Baseline) { r.Load.Params["events"] = "201" },
		"one more param":        func(r *RunRecord, _ *Baseline) { r.Load.Params["hold"] = "1s" },
		"warm-up":               func(r *RunRecord, _ *Baseline) { r.Load.Warmup = 21 },
		"runs":                  func(r *RunRecord, _ *Baseline) { r.Load.Runs = 2 },
		"transport":             func(r *RunRecord, _ *Baseline) { r.Load.Transport = "grpc" },
		"a run without load":    func(r *RunRecord, _ *Baseline) { r.Load = nil },
		"a baseline without it": func(_ *RunRecord, b *Baseline) { b.Load = nil },
	} {
		r, b := judgeRun(), judgeBaseline()
		change(&r, b)
		got := judgeCase(t, r, judgeAnswers(t), b)
		if got.Verdict != VerdictIncomplete || !strings.Contains(strings.Join(got.Reasons, "\n"), "load") {
			t.Errorf("%s: %s %v", name, got.Verdict, got.Reasons)
		}
		if q := result(t, got, "events", ""); q.Baseline != nil || q.Value == nil || q.Status != StatusNotJudged {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

// agentRun is judgeRun of the agent.
func agentRun(agent string) RunRecord {
	r := judgeRun()
	r.Load.Agent = agent
	return r
}

// The agent is part of the load; the judge names both agents when they differ. A missing agent
// is the mock, on either side.
func TestARunOfAnotherAgentThanTheBaselinesIsNotCompared(t *testing.T) {
	for name, c := range map[string]struct {
		run, base string
		want      string
	}{
		"concierge against mock":         {"concierge", "mock", "not compared: the baseline is of agent mock, the run of concierge"},
		"concierge against an old file":  {"concierge", "", "not compared: the baseline is of agent mock, the run of concierge"},
		"mock against concierge":         {"mock", "concierge", "not compared: the baseline is of agent concierge, the run of mock"},
		"an old run against concierge":   {"", "concierge", "not compared: the baseline is of agent concierge, the run of mock"},
		"two agents that are not mocked": {"concierge", "other", "not compared: the baseline is of agent other, the run of concierge"},
	} {
		b := judgeBaseline()
		b.Load.Agent = c.base
		got := judgeCase(t, agentRun(c.run), judgeAnswers(t), b)
		wantVerdict(t, got, VerdictIncomplete, c.want)
		if q := result(t, got, "events", ""); q.Baseline != nil || q.Value == nil || q.Status != StatusNotJudged || q.Reason != c.want {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

func TestEveryQueryResultHoldsTheHashOfItsUnfilledQuery(t *testing.T) {
	qs := judgeQueries()
	qs.Queries[1].Expr = "events[$__range]"
	qs.Queries = append(qs.Queries, Query{Name: "other", Expr: "o[$__range]", Kind: QueryCount, Suites: []string{"smoke"}})
	r := judgeRun()
	if qs.Expressions(r)["events"] == qs.Queries[1].Expr {
		t.Fatal("the expression was not filled in")
	}
	got, err := Judge(r, qs, judgeAnswers(t), judgeBaseline(), r.Window.Evaluate)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"lag-p99": qs.Queries[0].Hash(), "events": qs.Queries[1].Hash(), "other": qs.Queries[2].Hash()}
	if len(got.Queries) != 4 {
		t.Fatalf("%+v", got.Queries)
	}
	for _, q := range got.Queries {
		if q.Hash != want[q.Query] {
			t.Errorf("%s{%s}: hash %q, want %q", q.Query, q.Series, q.Hash, want[q.Query])
		}
	}
}

func TestAQueryForASignalTheSuiteDoesNotProduceIsNotApplied(t *testing.T) {
	r := judgeRun()
	r.Suite = "cp-load-api"
	got := judgeCase(t, r, nil, nil)
	wantVerdict(t, got, VerdictPass)
	if len(got.Queries) != 2 || got.Queries[0].Status != StatusNotApplicable || got.Queries[1].Status != StatusNotApplicable {
		t.Errorf("%+v", got.Queries)
	}
	// It is not counted as judged either.
	wantVerdict(t, judgeCase(t, onlyQueries(r), nil, nil), VerdictIncomplete, "nothing was measured or judged")
}

func TestABackendThatCannotBeAskedIsATechnicalError(t *testing.T) {
	for name, a := range map[string]Answer{
		"unreachable":    {Unreachable: true},
		"refused":        {Error: "401 Unauthorized"},
		"query error":    recorded(t, "error.json"),
		"not an answer":  ParseAnswer([]byte("<html>")),
		"a range answer": ParseAnswer([]byte(`{"status":"success","data":{"resultType":"matrix","result":[]}}`)),
	} {
		answers := judgeAnswers(t)
		answers["events"] = a
		got := judgeCase(t, judgeRun(), answers, judgeBaseline())
		if got.Verdict != VerdictTechnicalError || !strings.Contains(strings.Join(got.Reasons, "\n"), "events") {
			t.Errorf("%s: %s %v", name, got.Verdict, got.Reasons)
		}
		// A failure still wins.
		b := judgeBaseline()
		b.Queries["lag-p99"].Series[lagWS] = BaselineStats{Median: 0.1, Min: 0.1, Max: 0.1, N: 6}
		wantVerdict(t, judgeCase(t, judgeRun(), answers, b), VerdictFail)
	}
}

func TestJudgingWaitsOneExportIntervalAfterTheEnd(t *testing.T) {
	r := judgeRun()
	retry := r.StartedAt.Add(r.Duration + time.Minute)
	got, err := Judge(r, judgeQueries(), judgeAnswers(t), judgeBaseline(), retry.Add(-time.Nanosecond))
	if err == nil || !strings.Contains(err.Error(), retry.UTC().Format(time.RFC3339)) {
		t.Fatalf("err = %v, want one that says to retry at %s", err, retry.UTC().Format(time.RFC3339))
	}
	if got.Verdict != "" || got.Queries != nil {
		t.Errorf("a verdict was recorded: %+v", got)
	}
	if got, err = Judge(r, judgeQueries(), judgeAnswers(t), judgeBaseline(), retry); err != nil || got.Verdict != VerdictPass {
		t.Fatalf("at %s: %s %v", retry, got.Verdict, err)
	}
}

func TestAWindowsAndALinuxRunAreJudgedTheSame(t *testing.T) {
	b := judgeBaseline()
	b.Queries["events"].Series[""] = BaselineStats{Median: 100, Min: 100, Max: 100, N: 6}
	var verdicts []string
	for _, os := range []string{"windows", "linux"} {
		r := judgeRun()
		r.Environment.OS, r.Environment.Name = os, os+"-host"
		got := judgeCase(t, r, judgeAnswers(t), b)
		wantVerdict(t, got, VerdictFail)
		verdicts = append(verdicts, strings.Join(got.Reasons, "\n"))
	}
	if verdicts[0] != verdicts[1] {
		t.Errorf("windows %q, linux %q", verdicts[0], verdicts[1])
	}
}

func TestAnswersOfPrometheusAreRead(t *testing.T) {
	a := recorded(t, "lag.json")
	if a.Error != "" || len(a.Samples) != 2 || a.Samples[0].Labels["robotelos_transport"] != "ws" || a.Samples[0].Value != 0.5 {
		t.Errorf("vector %+v", a)
	}
	if a := recorded(t, "scalar.json"); len(a.Samples) != 1 || a.Samples[0].Value != 7 {
		t.Errorf("scalar %+v", a)
	}
	if a := recorded(t, "error.json"); !strings.Contains(a.Error, "bad_data") || !strings.Contains(a.Error, "parse error") {
		t.Errorf("error %+v", a)
	}
	if a := ParseAnswer([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1,"x"]}]}}`)); a.Error == "" {
		t.Error("a value that is no number was accepted")
	}
}

func TestTheReportDerivesFindingsFromTheQueryResults(t *testing.T) {
	b := judgeBaseline()
	b.Queries["lag-p99"].Series[lagWS] = BaselineStats{Median: 0.3, Min: 0.2, Max: 0.39, N: 6}
	b.Queries["events"].Series[""] = BaselineStats{Median: 130, Min: 125, Max: 140, N: 6}
	w := newWriter(t)
	r := judgeCase(t, judgeRun(), judgeAnswers(t), b)
	r.RunID = ""
	if _, err := w.Finish(r); err != nil {
		t.Fatal(err)
	}
	text := readFile(t, filepath.Join(w.Dir(), "report.md"))
	_, findings, ok := strings.Cut(text, "\n## Findings\n\n")
	findings, _, _ = strings.Cut(findings, "\n## ")
	if !ok || strings.Count(findings, "\n- ")+1 != 2 || !strings.Contains(findings, "run 0.5") || !strings.Contains(findings, "improvement") || strings.Contains(findings, "http") {
		t.Errorf("findings:\n%s", text)
	}
}

func TestLoadingTheQueriesRefusesWhatCannotBeJudged(t *testing.T) {
	const ok = `{"export_interval_ns":60000000000,"queries":[{"name":"a","expr":"x","kind":"timing","suites":["s"],"tolerance":0.1}]}`
	qs, err := LoadQueries([]byte(ok))
	if err != nil || qs.ExportInterval != time.Minute || len(qs.Queries) != 1 || *qs.Queries[0].Tolerance != 0.1 {
		t.Fatalf("%+v %v", qs, err)
	}
	// A count query needs no tolerance, and one it states is accepted and ignored.
	for _, s := range []string{
		strings.Replace(ok, `"timing","suites":["s"],"tolerance":0.1`, `"count","suites":["s"]`, 1),
		strings.Replace(ok, `"timing"`, `"count"`, 1),
	} {
		if _, err := LoadQueries([]byte(s)); err != nil {
			t.Errorf("count query refused: %v", err)
		}
	}
	for name, c := range map[string][2]string{
		"no suites":          {`"suites":["s"],`, ``},
		"empty suites":       {`["s"]`, `[]`},
		"empty suite name":   {`["s"]`, `[""]`},
		"unknown kind":       {`"timing"`, `"rate"`},
		"no tolerance":       {`,"tolerance":0.1`, ``},
		"negative tolerance": {`0.1`, `-0.1`},
		"no export interval": {`"export_interval_ns":60000000000,`, ``},
		"no name":            {`"name":"a",`, ``},
		"no expression":      {`"expr":"x",`, ``},
		"an unknown field":   {`"expr"`, `"threshold":1,"expr"`},
		"a name twice":       {`"queries":[`, `"queries":[{"name":"a","expr":"y","kind":"count","suites":["s"]},`},
		"no queries":         {`[{"name":"a","expr":"x","kind":"timing","suites":["s"],"tolerance":0.1}]`, `[]`},
		"trailing data":      {`}]}`, `}]}{}`},
	} {
		if _, err := LoadQueries([]byte(strings.Replace(ok, c[0], c[1], 1))); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
