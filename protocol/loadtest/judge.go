// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

// Judging a run by fixed queries (docs/architecture/stress-test-plan.md, ST15a). Nothing here
// asks a backend or reads a clock, and nothing reads the machine the run was made on: the
// caller brings the answers, the baseline and the time.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The kinds of queries. A timing may differ from its baseline by its tolerance; a count of work
// or of faults may exceed the largest baseline value only by as much as the baseline itself varies,
// so a constant count may not grow at all.
const (
	QueryTiming = "timing"
	QueryCount  = "count"
)

// TargetClassStarted is the class of a target the run started itself (plan 7.6).
const TargetClassStarted = "started"

// minBaselineRuns is how many accepted runs a baseline needs before a run is compared with it.
const minBaselineRuns = 6

// Query is one fixed query. Suites are the suites whose runs produce what it asks for.
// Tolerance is the share a timing may exceed the largest baseline value by; a count ignores it.
type Query struct {
	Name      string   `json:"name"`
	Expr      string   `json:"expr"`
	Kind      string   `json:"kind"`
	Suites    []string `json:"suites"`
	Tolerance *float64 `json:"tolerance"`
	// ExceptScenarios are the scenarios of a listed suite that cannot produce what is asked for.
	ExceptScenarios []string `json:"except_scenarios,omitempty"`
	// Trace says which spans a finding about the query can be looked up in. It is not part of the
	// hash: it changes no number.
	Trace *TraceSearch `json:"trace,omitempty"`
}

// QuerySet is stress/queries.json. ExportInterval is how long after the end of a run its last
// metrics may still be on the way.
type QuerySet struct {
	ExportInterval time.Duration `json:"export_interval_ns"`
	Queries        []Query       `json:"queries"`
}

// Scenarios are the load scenarios a run can be of.
var Scenarios = []string{"fanout", "many", "idle", "reconnect"}

// applies reports whether a run can have an answer to the query.
func (q Query) applies(r RunRecord) bool {
	return slices.Contains(q.Suites, r.Suite) && !slices.Contains(q.ExceptScenarios, r.Scenario)
}

// rangeVariable is how an expression writes the window of a run.
const rangeVariable = "$__range"

// Expressions are the queries that apply to the run, by name, with the range of its window.
func (s QuerySet) Expressions(r RunRecord) map[string]string {
	var window time.Duration
	if r.Window != nil {
		window = r.Window.Range
	}
	out := map[string]string{}
	for _, q := range s.Queries {
		if q.applies(r) {
			out[q.Name] = strings.ReplaceAll(q.Expr, rangeVariable, strconv.FormatInt(int64(window/time.Second), 10)+"s")
		}
	}
	return out
}

// LoadQueries reads a query file and refuses one by which a run could not be judged: no export
// interval, no query, a query without a name of its own, an expression, a known kind or a
// suite, and a timing without a tolerance of zero or more. A count may leave the tolerance out.
func LoadQueries(data []byte) (QuerySet, error) {
	var set QuerySet
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&set); err != nil {
		return QuerySet{}, fmt.Errorf("read queries: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return QuerySet{}, errors.New("read queries: data after the query set")
	}
	if set.ExportInterval <= 0 {
		return QuerySet{}, errors.New("queries: export_interval_ns is missing")
	}
	if len(set.Queries) == 0 {
		return QuerySet{}, errors.New("queries: there is no query")
	}
	names := map[string]bool{}
	for i, q := range set.Queries {
		var wrong string
		switch {
		case q.Name == "" || names[q.Name]:
			wrong = "needs a name of its own"
		case q.Expr == "":
			wrong = "has no expression"
		case q.Kind != QueryTiming && q.Kind != QueryCount:
			wrong = fmt.Sprintf("has the unknown kind %q", q.Kind)
		case len(q.Suites) == 0 || slices.Contains(q.Suites, ""):
			wrong = "names no suites"
		case q.Kind == QueryTiming && (q.Tolerance == nil || *q.Tolerance < 0):
			wrong = "is a timing and needs a tolerance of 0 or more"
		}
		for _, s := range q.ExceptScenarios {
			if !slices.Contains(Scenarios, s) {
				wrong = fmt.Sprintf("excepts the unknown scenario %q", s)
			}
		}
		if q.Trace != nil {
			if err := q.Trace.validate(); err != nil {
				wrong = err.Error()
			}
		}
		if wrong != "" {
			return QuerySet{}, fmt.Errorf("queries: query %d (%q) %s", i, q.Name, wrong)
		}
		names[q.Name] = true
	}
	return set, nil
}

// Hash identifies what a query asks. A baseline of another hash is not compared. The tolerance,
// the suites, the excepted scenarios and the trace are not part of it: they do not change the
// numbers.
func (q Query) Hash() string {
	sum := sha256.Sum256([]byte(q.Kind + "\x00" + q.Expr))
	return hex.EncodeToString(sum[:])
}

// Sample is one series of an answer.
type Sample struct {
	Labels map[string]string
	Value  float64
}

// Answer is what the backend said to one query: its series, or why there is no answer.
type Answer struct {
	Samples     []Sample
	Error       string
	Unreachable bool // set by the caller that could not reach the backend
}

// ParseAnswer reads the body of an instant query of the Prometheus HTTP API. Anything but a
// vector or a scalar of numbers is an answer with an error.
func ParseAnswer(body []byte) Answer {
	var doc struct {
		Status    string `json:"status"`
		ErrorType string `json:"errorType"`
		Error     string `json:"error"`
		Data      struct {
			ResultType string          `json:"resultType"`
			Result     json.RawMessage `json:"result"`
		} `json:"data"`
	}
	fail := func(format string, args ...any) Answer { return Answer{Error: fmt.Sprintf(format, args...)} }
	if err := json.Unmarshal(body, &doc); err != nil {
		return fail("not an answer of the Prometheus API: %v", err)
	}
	if doc.Status != "success" {
		return fail("the query failed with status %q: %s: %s", doc.Status, doc.ErrorType, doc.Error)
	}
	type series struct {
		Metric map[string]string `json:"metric"`
		Value  []any             `json:"value"`
	}
	var result []series
	var err error
	switch doc.Data.ResultType {
	case "vector":
		err = json.Unmarshal(doc.Data.Result, &result)
	case "scalar":
		var one series
		err = json.Unmarshal(doc.Data.Result, &one.Value)
		result = []series{one}
	default:
		return fail("a result of type %q cannot be judged", doc.Data.ResultType)
	}
	if err != nil {
		return fail("read the result: %v", err)
	}
	var a Answer
	for _, s := range result {
		if len(s.Value) != 2 {
			return fail("a sample is not a time and a value")
		}
		text, ok := s.Value[1].(string)
		if !ok {
			return fail("a sample value is not a string")
		}
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return fail("a sample value is not a number: %v", err)
		}
		a.Samples = append(a.Samples, Sample{Labels: s.Metric, Value: v})
	}
	return a
}

// seriesKey is the label set of a series, written the same way whatever order it came in.
func seriesKey(labels map[string]string) string {
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(labels)) {
		parts = append(parts, k+"="+strconv.Quote(labels[k]))
	}
	return strings.Join(parts, ",")
}

// QueryBaseline is the baseline of one query: its numbers per label set, the hash of the query
// they were measured with and, for the reader only, the commit.
type QueryBaseline struct {
	Hash   string                   `json:"hash"`
	Commit string                   `json:"commit"`
	Series map[string]BaselineStats `json:"series"`
}

// Baseline is the accepted numbers of one environment, by query name.
type Baseline struct {
	Environment string                   `json:"environment"`
	Load        *Load                    `json:"load,omitempty"`
	Queries     map[string]QueryBaseline `json:"queries"`
}

// sameLoad reports whether both state a load and it is the same one. A load without an agent is
// of the mock.
func sameLoad(a, b *Load) bool {
	return a != nil && b != nil && a.Scenario == b.Scenario && maps.Equal(a.Params, b.Params) &&
		a.Warmup == b.Warmup && a.Runs == b.Runs && a.Transport == b.Transport &&
		AgentOrMock(a.Agent) == AgentOrMock(b.Agent)
}

// agentOf is the agent of a load, the mock when it states none.
func agentOf(l *Load) string {
	if l == nil {
		return MockAgent
	}
	return AgentOrMock(l.Agent)
}

// BaselineCase is the case a baseline of the run is filed under. A single run has none and is
// filed under its suite.
func (r RunRecord) BaselineCase() string {
	if r.Case == "" {
		return r.Suite
	}
	return r.Case
}

// BaselineKey is the environment whose baseline a run on the target is compared with: the one
// the caller expects, else the one the target states, or "local" for a stack the run started.
// Never a machine or its system. There is none when expected and stated differ, or when the name
// cannot be one directory.
func BaselineKey(t RunTarget) (string, bool) {
	key := t.ExpectedEnvironment
	switch {
	case conflicting(t):
		return "", false
	case key != "":
	case t.StatedEnvironment != "":
		key = t.StatedEnvironment
	case t.Class == TargetClassStarted:
		key = "local"
	}
	if !ValidEnvironmentName(key) {
		return "", false
	}
	return key, true
}

func conflicting(t RunTarget) bool {
	return t.ExpectedEnvironment != "" && t.StatedEnvironment != "" && t.ExpectedEnvironment != t.StatedEnvironment
}

// Judge compares the answers to the queries about a run with the baseline of its environment
// and returns the record with the query results and its verdict. answers are by query name;
// base may be nil. now is when the answers were asked for: before one export interval has passed
// since the end of the window of the run (of the run itself without one) it returns an error that says when to retry, and no verdict.
func Judge(r RunRecord, set QuerySet, answers map[string]Answer, base *Baseline, now time.Time) (RunRecord, error) {
	end := r.StartedAt.Add(r.Duration)
	if r.Window != nil {
		end = r.Window.End
	}
	if ready := end.Add(set.ExportInterval); now.Before(ready) {
		return RunRecord{}, fmt.Errorf("judge run %s: its last metrics may still be on the way, retry at %s or later",
			r.RunID, ready.UTC().Format(time.RFC3339Nano))
	}
	r.Queries = nil
	for _, q := range set.Queries {
		results := []QueryResult{{Query: q.Name, Status: StatusNotApplicable}}
		if q.applies(r) {
			results = judgeQuery(q, r, answers[q.Name], base)
		}
		for i := range results {
			results[i].Hash = q.Hash() // of the query as filed, not as filled in for this run
		}
		r.Queries = append(r.Queries, results...)
	}
	return r.Judged(), nil
}

// judgeQuery gives one result per label set of the run and of the baseline.
func judgeQuery(q Query, r RunRecord, a Answer, base *Baseline) []QueryResult {
	if a.Unreachable || a.Error != "" {
		reason := "the query could not be asked: " + a.Error
		if a.Unreachable {
			reason = strings.TrimSuffix("the backend could not be reached: "+a.Error, ": ")
		}
		return []QueryResult{{Query: q.Name, Status: StatusNotJudged, Error: a.Error, Unreachable: a.Unreachable, Reason: reason}}
	}
	run := map[string]*float64{} // nil: the series has no number
	labels := map[string]map[string]string{}
	for _, s := range a.Samples {
		key := seriesKey(s.Labels)
		run[key], labels[key] = nil, s.Labels
		if !math.IsNaN(s.Value) && !math.IsInf(s.Value, 0) {
			run[key] = &s.Value
		}
	}
	known, why := baselineSeries(q, r, base)
	all := map[string]bool{}
	for k := range run {
		all[k] = true
	}
	for k := range known {
		all[k] = true
	}
	if len(all) == 0 {
		return []QueryResult{{Query: q.Name, Status: StatusNotJudged, Reason: "no data"}}
	}
	var out []QueryResult
	for _, key := range slices.Sorted(maps.Keys(all)) {
		res := QueryResult{Query: q.Name, Series: key, Status: StatusNotJudged, labels: labels[key]}
		value, inRun := run[key]
		stats, inBase := known[key]
		res.Value = value
		if inBase {
			res.Baseline = &stats
		}
		switch {
		case !inRun:
			res.Reason = "no data: the series is in the baseline and missing from the run"
		case value == nil:
			res.Reason = "no data"
		case why != "":
			res.Reason = why
		case !inBase:
			res.Reason = "the series is missing from the baseline"
		case stats.N < minBaselineRuns:
			res.Reason = fmt.Sprintf("the baseline has %d runs, %d are needed", stats.N, minBaselineRuns)
		default:
			most := limit(q, stats)
			res.Limit = &most
			res.Status, res.Reason = compare(q, *value, stats)
		}
		out = append(out, res)
	}
	return out
}

// baselineSeries returns the baseline series a run may be compared with, or why there are none.
func baselineSeries(q Query, r RunRecord, base *Baseline) (map[string]BaselineStats, string) {
	t := r.Target
	env, ok := BaselineKey(t)
	switch {
	case !ok:
		if conflicting(t) {
			return nil, fmt.Sprintf("not compared: expected environment %q, the target states %q", t.ExpectedEnvironment, t.StatedEnvironment)
		}
		return nil, "no environment stated"
	case base == nil && agentOf(r.Load) != MockAgent:
		return nil, fmt.Sprintf("no baseline for agent %s in environment %s", agentOf(r.Load), env)
	case base == nil:
		return nil, "no baseline for environment " + env
	case base.Environment != env:
		return nil, fmt.Sprintf("not compared: the baseline is of environment %q, the run of %q", base.Environment, env)
	case base.Load == nil:
		return nil, "not compared: the baseline states no load, accept it again"
	case agentOf(base.Load) != agentOf(r.Load):
		return nil, fmt.Sprintf("not compared: the baseline is of agent %s, the run of %s", agentOf(base.Load), agentOf(r.Load))
	case !sameLoad(r.Load, base.Load):
		return nil, "not compared: the load of the run differs from that of the baseline"
	}
	entry, ok := base.Queries[q.Name]
	switch {
	case !ok:
		return nil, "no baseline for the query in environment " + env
	case entry.Hash != q.Hash():
		return nil, "not compared: the query changed since the baseline"
	}
	return entry.Series, ""
}

// limit is the largest value of a query that passes against a baseline.
func limit(q Query, b BaselineStats) float64 {
	if q.Kind == QueryTiming && q.Tolerance != nil {
		return b.Max * (1 + *q.Tolerance)
	}
	// A count that varies between unchanged runs would fail on that variation alone, so it gets the
	// spread of its baseline on top. A constant count (min == max) stays strict.
	if q.Kind == QueryCount {
		return b.Max + (b.Max - b.Min)
	}
	return b.Max
}

// compare judges a value against a baseline that has enough runs.
func compare(q Query, value float64, b BaselineStats) (Status, string) {
	number := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	both := fmt.Sprintf("run %s, baseline median %s, min %s, max %s (n=%d)",
		number(value), number(b.Median), number(b.Min), number(b.Max), b.N)
	most := limit(q, b)
	switch {
	case value > most:
		return StatusFail, "regression: " + both + ", at most " + number(most)
	case q.Kind == QueryCount && value < b.Min:
		return StatusPass, "improvement: " + both
	}
	return StatusPass, ""
}

// Finding is one line about a query result, for the reasons, the report and the terminal.
func (q QueryResult) Finding() string {
	name := q.Query
	if q.Series != "" {
		name += "{" + q.Series + "}"
	}
	reason := q.Reason
	if reason == "" {
		reason = fmt.Sprintf("status %q", q.Status)
	}
	return "query " + name + ": " + reason
}

// findings are the query results that have something to tell, with their links as Markdown.
func findings(results []QueryResult) []string {
	var out []string
	for _, q := range results {
		if q.Reason == "" && q.Status != StatusFail {
			continue
		}
		line := q.Finding()
		if q.Links != nil {
			var links []string
			if q.Links.Explore != "" {
				links = append(links, "[Explore]("+q.Links.Explore+")")
			}
			if q.Links.RunTraces != "" {
				links = append(links, "[Traces, this run]("+q.Links.RunTraces+")")
			}
			if q.Links.Traces != "" {
				links = append(links, "[Traces, time window]("+q.Links.Traces+")")
			}
			line += " (" + strings.Join(links, ", ") + ")"
		}
		out = append(out, line)
	}
	return out
}
