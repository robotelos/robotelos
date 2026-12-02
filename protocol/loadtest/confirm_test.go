// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// With judgeBaseline the limit of lag-p99{ws} is 0.4*1.25 = 0.5 and that of events 120.

func answersOf(ws, events float64) map[string]Answer {
	return map[string]Answer{
		"lag-p99": {Samples: []Sample{
			{Labels: map[string]string{"robotelos_transport": "ws"}, Value: ws},
			{Labels: map[string]string{"robotelos_transport": "sse"}, Value: 0.1},
		}},
		"events": {Samples: []Sample{{Value: events}}},
	}
}

// slowRecord is a run whose ws lag of 0.9 is above its limit.
func slowRecord(t *testing.T) RunRecord {
	t.Helper()
	r := judgeCase(t, judgeRun(), answersOf(0.9, 120), judgeBaseline())
	wantVerdict(t, r, VerdictFail)
	return r
}

// repeated is the i-th clean repetition of r, from 1.
func repeated(r RunRecord, i int, answers map[string]Answer) Repeated {
	w := NewWindow(r.Window.Start.Add(time.Duration(i)*time.Hour), time.Second, time.Minute)
	return Repeated{
		Repetition: Repetition{Window: &w, Metrics: slices.Clone(r.Metrics), Generator: Generator{Usable: true}},
		Answers:    answers,
	}
}

func twice(r RunRecord, first, second float64) []Repeated {
	return []Repeated{repeated(r, 1, answersOf(first, 120)), repeated(r, 2, answersOf(second, 120))}
}

func confirmed(t *testing.T, r RunRecord, reps []Repeated) RunRecord {
	t.Helper()
	got, err := Confirm(r, judgeQueries(), reps, r.Window.Start.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func confirmation(c *Confirmation) string {
	if c == nil {
		return "none"
	}
	text := func(v *float64) string {
		if v == nil {
			return "null"
		}
		return fmt.Sprint(*v)
	}
	var parts []string
	for _, v := range c.Values {
		parts = append(parts, text(v))
	}
	return strings.Join(parts, " ") + " median " + text(c.Median)
}

func TestOnlyATimingAboveItsLimitIsSlow(t *testing.T) {
	for name, c := range map[string]struct {
		ws, events float64
		want       bool
	}{
		"nothing":       {0.4, 120, false},
		"a count only":  {0.4, 121, false},
		"a timing":      {0.9, 120, true},
		"both of these": {0.9, 121, true},
	} {
		r := judgeCase(t, judgeRun(), answersOf(c.ws, c.events), judgeBaseline())
		if got := HasSlowTiming(r, judgeQueries()); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestTheMedianOfThreeValuesDecidesASlowTiming(t *testing.T) {
	for name, c := range map[string]struct {
		first, second float64
		status        Status
		verdict       Verdict
		want          string
	}{
		"not confirmed":               {0.3, 0.4, StatusPass, VerdictPass, "0.3 0.4 median 0.4"},
		"confirmed":                   {0.8, 0.3, StatusFail, VerdictFail, "0.8 0.3 median 0.8"},
		"median exactly at the limit": {0.5, 0.1, StatusPass, VerdictPass, "0.5 0.1 median 0.5"},
	} {
		r := slowRecord(t)
		reps := twice(r, c.first, c.second)
		got := confirmed(t, r, reps)
		q := result(t, got, "lag-p99", lagWS)
		if q.Status != c.status || got.Verdict != c.verdict || confirmation(q.Confirmation) != c.want || q.Value == nil || *q.Value != 0.9 {
			t.Errorf("%s: %s %s %s value %v: %v", name, q.Status, got.Verdict, confirmation(q.Confirmation), q.Value, got.Reasons)
		}
		if len(got.Repetitions) != 2 || *got.Repetitions[1].Window != *reps[1].Repetition.Window {
			t.Errorf("%s: repetitions %+v", name, got.Repetitions)
		}
		if other := result(t, got, "lag-p99", lagSSE); other.Confirmation != nil || other.Status != StatusPass {
			t.Errorf("%s: another series was re-judged: %+v", name, other)
		}
		if c.status == StatusPass {
			for _, want := range []string{"above the limit once, not confirmed", "0.9", fmt.Sprint(c.first), fmt.Sprint(c.second)} {
				if !strings.Contains(q.Reason, want) {
					t.Errorf("%s: the reason lacks %q: %q", name, want, q.Reason)
				}
			}
		}
		if before := result(t, r, "lag-p99", lagWS); before.Status != StatusFail || before.Confirmation != nil {
			t.Errorf("%s: the record given was changed: %+v", name, before)
		}
	}
}

func TestOnlyTheSlowTimingsAreReEvaluated(t *testing.T) {
	r := judgeCase(t, judgeRun(), answersOf(0.9, 121), judgeBaseline())
	got := confirmed(t, r, twice(r, 0.1, 0.1))
	q := result(t, got, "events", "")
	if q.Status != StatusFail || q.Confirmation != nil || *q.Value != 121 {
		t.Errorf("the count was re-judged: %+v", q)
	}
	wantVerdict(t, got, VerdictFail, "events")
}

func TestARepetitionWithoutAValueLeavesTheTimingNotJudged(t *testing.T) {
	for name, answer := range map[string]Answer{
		"no sample":      {},
		"NaN":            {Samples: []Sample{{Labels: map[string]string{"robotelos_transport": "ws"}, Value: math.NaN()}}},
		"series missing": {Samples: []Sample{{Labels: map[string]string{"robotelos_transport": "sse"}, Value: 0.1}}},
	} {
		r := slowRecord(t)
		reps := twice(r, 0.9, 0.9)
		reps[1].Answers["lag-p99"] = answer
		got := confirmed(t, r, reps)
		q := result(t, got, "lag-p99", lagWS)
		if q.Status != StatusNotJudged || got.Verdict != VerdictIncomplete || confirmation(q.Confirmation) != "0.9 null median null" {
			t.Errorf("%s: %s %s %s: %v", name, q.Status, got.Verdict, confirmation(q.Confirmation), got.Reasons)
		}
	}
}

func TestAQueryThatCannotBeAskedInARepetitionIsATechnicalError(t *testing.T) {
	for name, answer := range map[string]Answer{
		"error":       {Error: "boom"},
		"unreachable": {Unreachable: true, Error: "boom"},
	} {
		r := slowRecord(t)
		reps := twice(r, 0.9, 0.9)
		reps[0].Answers["lag-p99"] = answer
		got := confirmed(t, r, reps)
		q := result(t, got, "lag-p99", lagWS)
		if q.Status != StatusNotJudged || got.Verdict != VerdictTechnicalError || q.Error != "boom" || q.Unreachable != answer.Unreachable {
			t.Errorf("%s: %+v %s: %v", name, q, got.Verdict, got.Reasons)
		}
	}
}

func TestWhatARepetitionDidCountsInTheVerdict(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Repetition)
		want   Verdict
		reason string
	}{
		"lost messages": {func(p *Repetition) { p.Metrics[0].Failures = 3 }, VerdictFail, "3 failures"},
		"generator":     {func(p *Repetition) { p.Generator.Usable = false }, VerdictIncomplete, "generator"},
		"error":         {func(p *Repetition) { p.Error = "boom" }, VerdictTechnicalError, "boom"},
		"cancelled":     {func(p *Repetition) { p.Cancelled = true }, VerdictIncomplete, "cancelled"},
		"objective":     {func(p *Repetition) { p.Metrics[0].P99 = float64(time.Hour) }, VerdictFail, "objective missed"},
	} {
		r := slowRecord(t)
		r.Objectives.Applied = []Objective{{Metric: r.Metrics[0].Name, Op: r.Metrics[0].Op, Quantile: "p99", MaxNS: int64(time.Minute)}}
		reps := twice(r, 0.1, 0.1)
		c.change(&reps[1].Repetition)
		got := confirmed(t, r, reps)
		t.Log(name)
		wantVerdict(t, got, c.want, "repetition 2: ", c.reason)
	}
}

func TestConfirmingWaitsOneExportIntervalAfterEveryRepetition(t *testing.T) {
	r := slowRecord(t)
	reps := twice(r, 0.1, 0.1)
	for i := range reps {
		retry := reps[i].Repetition.Window.End.Add(time.Minute)
		got, err := Confirm(r, judgeQueries(), reps, retry.Add(-time.Nanosecond))
		if err == nil || !strings.Contains(err.Error(), "retry") || got.Verdict != "" {
			t.Errorf("repetition %d: %v %q", i+1, err, got.Verdict)
		}
	}
	if _, err := Confirm(r, judgeQueries(), reps, reps[1].Repetition.Window.End.Add(time.Minute)); err != nil {
		t.Errorf("after the interval: %v", err)
	}
	later := r.Window.Start.Add(24 * time.Hour)
	if _, err := Confirm(r, judgeQueries(), reps[:1], later); err == nil {
		t.Error("one repetition was enough")
	}
	reps[0].Repetition.Window = nil
	if _, err := Confirm(r, judgeQueries(), reps, later); err == nil {
		t.Error("a repetition without a window was judged")
	}
}

func TestATimingThatCouldNotBeConfirmedIsNotJudgedAndNeverFAIL(t *testing.T) {
	r := slowRecord(t)
	got := Unconfirmed(r, judgeQueries(), []Repetition{{Error: "boom"}}, "a repetition could not be carried out")
	q := result(t, got, "lag-p99", lagWS)
	if q.Status != StatusNotJudged || q.Confirmation == nil || len(q.Confirmation.Values) != 0 || q.Confirmation.Median != nil ||
		!strings.Contains(q.Reason, "not confirmed: a repetition could not be carried out") || *q.Value != 0.9 {
		t.Errorf("%+v", q)
	}
	wantVerdict(t, got, VerdictTechnicalError, "repetition 1: ", "boom")
	got = Unconfirmed(r, judgeQueries(), nil, "the suite ended early")
	wantVerdict(t, got, VerdictIncomplete, "the suite ended early")
}

func TestConfirmingAndNotConfirmingKeepTheLimit(t *testing.T) {
	r := slowRecord(t)
	if q := result(t, r, "lag-p99", lagWS); q.Limit == nil || *q.Limit != 0.5 {
		t.Fatalf("the judged result has no limit: %+v", q)
	}
	confirmedFail := result(t, confirmed(t, r, twice(r, 0.8, 0.8)), "lag-p99", lagWS)
	notConfirmed := result(t, confirmed(t, r, twice(r, 0.3, 0.3)), "lag-p99", lagWS)
	notJudged := result(t, confirmed(t, r, []Repeated{repeated(r, 1, map[string]Answer{}), repeated(r, 2, map[string]Answer{})}), "lag-p99", lagWS)
	unconfirmed := result(t, Unconfirmed(r, judgeQueries(), nil, "the suite ended early"), "lag-p99", lagWS)
	for name, q := range map[string]QueryResult{"confirmed": confirmedFail, "pass": notConfirmed, "no data": notJudged, "unconfirmed": unconfirmed} {
		if q.Limit == nil || *q.Limit != 0.5 {
			t.Errorf("%s: %+v", name, q)
		}
	}
	if notJudged.Status != StatusNotJudged || unconfirmed.Status != StatusNotJudged || confirmedFail.Status != StatusFail || notConfirmed.Status != StatusPass {
		t.Errorf("statuses %s %s %s %s", notJudged.Status, unconfirmed.Status, confirmedFail.Status, notConfirmed.Status)
	}
}

// slowOnce is a stored run whose slow timing was not confirmed; second, when it has samples, is
// the answer about the timing in the second repetition.
func slowOnce(t *testing.T, runID string, second Answer) RunRecord {
	t.Helper()
	r := slowRecord(t)
	r.Schema, r.RunID = RunSchema, runID
	reps := twice(r, 0.3, 0.4)
	if second.Samples != nil {
		reps[1].Answers["lag-p99"] = second
	}
	return confirmed(t, r, reps)
}

func TestABaselineTakesOnlyTheFirstValueOfAnUnconfirmedTiming(t *testing.T) {
	runs := storedRuns(t, 6)
	// All of the series of slowRecord, so that the label sets agree.
	for i := 1; i < 6; i++ {
		r := judgeCase(t, judgeRun(), answersOf(0.2, 120), nil)
		r.Schema, r.RunID = RunSchema, runs[i].Record.RunID
		runs[i].Record = r
	}
	runs[0].Record = slowOnce(t, "run-0", Answer{})
	b := accepted(t, runs)
	if s := b.Queries["lag-p99"].Series[lagWS]; s != (BaselineStats{Median: 0.2, Min: 0.2, Max: 0.9, N: 6}) {
		t.Errorf("%+v", s)
	}
}

func TestAcceptingRefusesWhatARepetitionLeftOpen(t *testing.T) {
	missing := Answer{Samples: []Sample{{Labels: map[string]string{"robotelos_transport": "sse"}, Value: 0.1}}}
	for name, c := range map[string]struct {
		record func(t *testing.T) RunRecord
		want   string
	}{
		"a repetition lacked a sample": {func(t *testing.T) RunRecord { t.Helper(); return slowOnce(t, "run-3", missing) }, "was not confirmed"},
		"a confirmed FAIL": {func(t *testing.T) RunRecord {
			t.Helper()
			r := slowRecord(t)
			r.Schema, r.RunID = RunSchema, "run-3"
			return confirmed(t, r, twice(r, 0.9, 0.9))
		}, "failed"},
		"never confirmed": {func(t *testing.T) RunRecord {
			t.Helper()
			r := Unconfirmed(slowRecord(t), judgeQueries(), nil, "the suite ended early")
			r.Schema, r.RunID = RunSchema, "run-3"
			return r
		}, "was not confirmed"},
		"a repetition lost messages": {func(t *testing.T) RunRecord {
			t.Helper()
			r := slowOnce(t, "run-3", Answer{})
			r.Repetitions[0].Metrics[0].Failures = 1
			return r
		}, "repetition 1: "},
	} {
		runs := storedRuns(t, 6)
		runs[3].Record = c.record(t)
		got, err := AcceptBaselines(runs, judgeQueries())
		if err == nil || got != nil || !strings.Contains(err.Error(), "dir-3/run.json") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: accepted %v, %v", name, got != nil, err)
		}
	}
}
