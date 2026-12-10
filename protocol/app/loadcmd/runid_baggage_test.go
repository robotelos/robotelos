// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/baggage"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/loadtest"
)

// useRecorder makes the global tracer provider record spans, as newServer(nil) takes the global
// one, and restores it after the test. A test that uses it must not run in parallel.
func useRecorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	return rec
}

// pipeTarget is an in-process server on the pipe, as a run without --url measures.
func pipeTarget(t *testing.T) *target {
	t.Helper()
	tg, code, err := openTarget("pipe", "", "", "")
	if err != nil {
		t.Fatalf("open target: exit %d: %v", code, err)
	}
	t.Cleanup(tg.close)
	return tg
}

// requestSpan is a request span of the server with the run id it carries ("" for none).
type requestSpan struct{ name, runID string }

// settledRequests returns the request spans ended so far, once their number stops changing: a
// server ends a request span after it has answered.
func settledRequests(t *testing.T, rec *tracetest.SpanRecorder) []requestSpan {
	t.Helper()
	read := func() []requestSpan {
		var out []requestSpan
		for _, s := range rec.Ended() {
			if !strings.HasPrefix(s.Name(), "robotelos.request ") {
				continue
			}
			rs := requestSpan{name: s.Name()}
			for _, a := range s.Attributes() {
				if string(a.Key) == protocol.RunIDBaggageKey {
					rs.runID = a.Value.AsString()
				}
			}
			out = append(out, rs)
		}
		return out
	}
	prev := read()
	deadline := time.Now().Add(10 * time.Second)
	for stable := 0; stable < 3 && time.Now().Before(deadline); {
		time.Sleep(30 * time.Millisecond)
		cur := read()
		if len(cur) == len(prev) {
			stable++
		} else {
			stable = 0
		}
		prev = cur
	}
	return prev
}

func smallParams() params {
	return params{
		followers: 2, conversations: 2, events: 4, warmup: 1, before: 2, during: 2,
		interval: time.Millisecond, drain: 200 * time.Millisecond, hold: 30 * time.Millisecond, seed: 1,
	}
}

// Each scenario tags the request spans of a case with the id of that case, and no span carries the
// id of another case run on the same server.
func TestEveryScenarioTagsItsRequestSpansWithItsOwnCaseID(t *testing.T) {
	for _, scenario := range loadtest.Scenarios {
		t.Run(scenario, func(t *testing.T) {
			rec := useRecorder(t)
			tg := pipeTarget(t)
			build, err := newScenario(scenario, smallParams())
			if err != nil {
				t.Fatal(err)
			}
			var warn bytes.Buffer
			ids := []string{"case-alpha.1", "case-beta.2"}
			var spans [2][]requestSpan
			seen := 0
			for i, id := range ids {
				if _, err := measure(context.Background(), tg, build(tg.dial), id, &warn); err != nil {
					t.Fatalf("%s: %v", id, err)
				}
				all := settledRequests(t, rec)
				spans[i], seen = all[seen:], len(all)
			}
			for i, id := range ids {
				if len(spans[i]) == 0 {
					t.Fatalf("%s: no request span", id)
				}
				for _, s := range spans[i] {
					if s.runID != id {
						t.Errorf("case %s: span %q carries run id %q", id, s.name, s.runID)
					}
				}
			}
			if warn.Len() != 0 {
				t.Errorf("a warning for valid ids: %q", warn.String())
			}
		})
	}
}

// The judge's own warm-up (begin) runs outside measure and stays untagged. The warm-up events of
// a scenario run inside measure and carry the id of the case.
func TestJudgeWarmupIsNotTaggedButScenarioWarmupEventsAre(t *testing.T) {
	rec := useRecorder(t)
	tg := pipeTarget(t)
	j := &judging{set: loadtest.QuerySet{ExportInterval: time.Millisecond}, clock: clock{
		now:   func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
		sleep: func(context.Context, time.Time) error { return nil },
	}}
	if _, err := j.begin(context.Background(), tg, "fanout", smallParams()); err != nil {
		t.Fatal(err)
	}
	warm := settledRequests(t, rec)
	if len(warm) == 0 {
		t.Fatal("the judge's warm-up made no request span")
	}
	for _, s := range warm {
		if s.runID != "" {
			t.Errorf("judge warm-up span %q carries run id %q", s.name, s.runID)
		}
	}
	build, err := newScenario("fanout", smallParams()) // warmup: 1 event inside the run
	if err != nil {
		t.Fatal(err)
	}
	if _, err := measure(context.Background(), tg, build(tg.dial), "case-gamma.3", &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	for _, s := range settledRequests(t, rec)[len(warm):] {
		if s.runID != "case-gamma.3" {
			t.Errorf("span %q of the case carries run id %q", s.name, s.runID)
		}
	}
}

// A repetition of a case runs under the record id of the case. A span with any other id fails.
func TestARepetitionUsesTheRecordIDOfItsCase(t *testing.T) {
	rec := useRecorder(t)
	tg := pipeTarget(t)
	j := &judging{set: loadtest.QuerySet{ExportInterval: time.Millisecond}, clock: clock{
		now:   func() time.Time { return time.Now().UTC() },
		sleep: func(context.Context, time.Time) error { return nil },
	}}
	r := loadtest.RunRecord{RunID: "case-delta.4", Suite: "smoke"}
	c := caseRun{scenario: "fanout", p: smallParams(), runs: 2, usable: func([]loadtest.Result) bool { return true }}
	rep, results := j.repeat(context.Background(), tg, connection{}, r, c, &bytes.Buffer{})
	if rep.Error != "" || len(results) != 2 {
		t.Fatalf("repetition: error %q, %d results", rep.Error, len(results))
	}
	tagged := 0
	for _, s := range settledRequests(t, rec) {
		switch s.runID {
		case "": // the judge's warm-up
		case "case-delta.4":
			tagged++
		default:
			t.Errorf("span %q of the repetition carries a second id %q", s.name, s.runID)
		}
	}
	if tagged == 0 {
		t.Error("the repetition tagged no span with the id of its case")
	}
}

// A pair that is not a valid baggage member leaves the context as it was and warns once; a valid
// pair is added next to the baggage the context already has.
func TestTagContextKeepsTheContextOnAnInvalidMemberAndMergesAValidOne(t *testing.T) {
	base := context.Background()
	var warn bytes.Buffer
	got := tagContext(base, "", "x", &warn)
	if baggage.FromContext(got).Len() != 0 {
		t.Errorf("an invalid member changed the baggage: %v", baggage.FromContext(got))
	}
	if s := warn.String(); !strings.HasPrefix(s, "WARNING:") || strings.Count(s, "\n") != 1 {
		t.Errorf("warning %q: want one line", s)
	}

	other, err := baggage.NewMemberRaw("other", "1")
	if err != nil {
		t.Fatal(err)
	}
	b, err := baggage.New(other)
	if err != nil {
		t.Fatal(err)
	}
	warn.Reset()
	got = tagContext(baggage.ContextWithBaggage(base, b), protocol.RunIDBaggageKey, "run-1", &warn)
	bg := baggage.FromContext(got)
	if bg.Member("other").Value() != "1" || bg.Member(protocol.RunIDBaggageKey).Value() != "run-1" {
		t.Errorf("baggage %v: want both members", bg)
	}
	if warn.Len() != 0 {
		t.Errorf("a valid member warned: %q", warn.String())
	}
}

// An id the server would ignore is not tagged. The run completes and says why.
func TestAnInvalidRunIDIsNotTaggedAndTheRunCompletes(t *testing.T) {
	rec := useRecorder(t)
	tg := pipeTarget(t)
	build, err := newScenario("fanout", smallParams())
	if err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	res, err := measure(context.Background(), tg, build(tg.dial), "not valid/ü", &warn)
	if err != nil {
		t.Fatalf("the run must complete: %v", err)
	}
	if res.Steady.Events == 0 {
		t.Error("the run measured nothing")
	}
	spans := settledRequests(t, rec)
	if len(spans) == 0 {
		t.Fatal("no request span")
	}
	for _, s := range spans {
		if s.runID != "" {
			t.Errorf("span %q carries run id %q for an invalid id", s.name, s.runID)
		}
	}
	if got := warn.String(); !strings.HasPrefix(got, "WARNING:") || strings.Count(got, "\n") != 1 || !strings.Contains(got, "run id") {
		t.Errorf("warning %q: want one line", got)
	}
}
