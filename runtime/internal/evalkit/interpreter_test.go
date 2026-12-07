// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

// scripted answers by turn text; a missing turn is an unavailable model; delay is added per call.
type scripted struct {
	answers map[string]string
	delay   time.Duration
	calls   int
}

func (s *scripted) Infer(_ context.Context, r interaction.Request) (json.RawMessage, error) {
	s.calls++
	time.Sleep(s.delay)
	a, ok := s.answers[r.TurnText]
	if !ok {
		return nil, errors.New("unavailable")
	}
	return json.RawMessage(a), nil
}

const (
	workJSON  = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"x"}]}`
	thanksJ   = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ACKNOWLEDGEMENT"},{"key":"b","kind":"REQUEST_WORK","objective":"x"}]}`
	chatJSON  = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`
	askJSON   = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"QUESTION","question":"q"}]}`
	silentJ   = `{"format":"interaction-v1","disposition":"SILENT","acts":[]}`
	garbageJS = `{"format":"nope"}`
)

func cases() []evalkit.Case {
	return []evalkit.Case{
		{ID: "c1", Say: "book it", Want: evalkit.Work},
		{ID: "c2", Say: "thanks, and book", Want: evalkit.ThanksAndWork},
		{ID: "c3", Say: "hi there", Want: evalkit.Chat},
		{ID: "c4", Say: "what can you do", Want: evalkit.Question},
		{ID: "c5", Say: "see you, Bob", Want: evalkit.Silent},
		{ID: "c6", Say: "remind me", Want: evalkit.Work},      // the model will miss this one
		{ID: "c7", Say: "lovely day", Want: evalkit.Chat},     // the model will invent work here
		{ID: "c8", Say: "no answer", Want: evalkit.Chat},      // unusable
		{ID: "c9", Say: "bad format", Want: evalkit.Question}, // unusable
	}
}

func model() *scripted {
	return &scripted{answers: map[string]string{
		"book it": workJSON, "thanks, and book": thanksJ, "hi there": chatJSON, "what can you do": askJSON,
		"see you, Bob": silentJ, "remind me": chatJSON, "lovely day": workJSON, "bad format": garbageJS,
	}}
}

func TestTheReportCountsWhatTheModelGotRightAndWrong(t *testing.T) {
	r := evalkit.RunInterpreter(context.Background(), model(), cases(), evalkit.Options{K: 1, Model: "m", Prompt: "p"})
	m := r.Metrics
	if m.Runs != 9 || m.Exact != 5 || m.Unusable != 2 {
		t.Fatalf("runs %d exact %d unusable %d, want 9, 5, 2", m.Runs, m.Exact, m.Unusable)
	}
	// The work decision is what creates a run; its errors are counted apart.
	if m.Work.TP != 2 || m.Work.FN != 1 || m.Work.FP != 1 || m.Work.TN != 3 {
		t.Errorf("work confusion %+v, want TP 2, FN 1 (remind me), FP 1 (lovely day), TN 3", m.Work)
	}
	if m.Matrix[evalkit.Work][evalkit.Chat] != 1 || m.Matrix[evalkit.Chat][evalkit.Work] != 1 {
		t.Errorf("the matrix lost the two mistakes: %v", m.Matrix)
	}
	if m.Matrix[evalkit.Chat][evalkit.Unusable] != 1 || m.Matrix[evalkit.Question][evalkit.Unusable] != 1 {
		t.Errorf("an unusable answer belongs in the matrix as its own column: %v", m.Matrix)
	}
	if r.Model != "m" || r.Prompt != "p" || r.Target != "interpreter" || r.Format != evalkit.ReportFormat {
		t.Errorf("the report must say what was measured: %+v", r)
	}
}

func TestEveryRunOfACaseMustPassForPassPowerK(t *testing.T) {
	// A model that is right the first time and wrong the second.
	flip := &flaky{}
	r := evalkit.RunInterpreter(context.Background(), flip, []evalkit.Case{{ID: "x", Say: "s", Want: evalkit.Chat}}, evalkit.Options{K: 2})
	if r.Metrics.Runs != 2 || r.Metrics.Exact != 1 || r.Metrics.PassK != 0 {
		t.Fatalf("runs %d exact %d pass^k %d: one wrong run in two fails the case", r.Metrics.Runs, r.Metrics.Exact, r.Metrics.PassK)
	}
}

type flaky struct{ n int }

func (f *flaky) Infer(context.Context, interaction.Request) (json.RawMessage, error) {
	f.n++
	if f.n == 1 {
		return json.RawMessage(chatJSON), nil
	}
	return json.RawMessage(workJSON), nil
}

func TestLatencyIsMeasuredPerCall(t *testing.T) {
	m := model()
	m.delay = 20 * time.Millisecond
	r := evalkit.RunInterpreter(context.Background(), m, cases()[:3], evalkit.Options{K: 1})
	if r.Metrics.LatencyP50 < 20 || r.Metrics.LatencyMax < r.Metrics.LatencyP90 || r.Metrics.LatencyP90 < r.Metrics.LatencyP50 {
		t.Errorf("latency p50 %d p90 %d max %d ms", r.Metrics.LatencyP50, r.Metrics.LatencyP90, r.Metrics.LatencyMax)
	}
}

func TestACancelledContextStopsTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := model()
	r := evalkit.RunInterpreter(ctx, m, cases(), evalkit.Options{K: 1})
	if m.calls != 0 || r.Metrics.Runs != 0 {
		t.Errorf("a cancelled run must not call the model: %d calls, %d runs", m.calls, r.Metrics.Runs)
	}
}

// A wrong value is only worth looking into when the report says what the model wrote: above all whether it put a day nobody said
// beside the time.
func TestAWrongValueKeepsWhatTheModelWrote(t *testing.T) {
	const said = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"at","value":"half past seven","day":{"in_days":0},"time":"07:30"}]}]}`
	c := evalkit.Case{
		ID: "w", Say: "at half past seven", Want: evalkit.Answer,
		OpenFields: []interaction.OpenField{{Field: "at", Format: "local-date-time"}},
		WantWhen:   map[string]evalkit.WantWhen{"at": {Time: "19:30"}},
	}
	r := evalkit.RunInterpreter(context.Background(), &scripted{answers: map[string]string{"at half past seven": said}}, []evalkit.Case{c}, evalkit.Options{K: 1})
	b, err := evalkit.EncodeReport(r)
	if err != nil {
		t.Fatal(err)
	}
	back, err := evalkit.DecodeReport(b)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(back.Cases[0].Runs[0].Said)
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"field":"at","value":"half past seven","day":{"in_days":0},"time":"07:30"}]`; string(got) != want {
		t.Errorf("said %s, want %s", got, want)
	}
	c.WantWhen = map[string]evalkit.WantWhen{"at": {Day: &taskplanner.DaySpec{InDays: new(int)}, Time: "07:30"}}
	right := evalkit.RunInterpreter(context.Background(), &scripted{answers: map[string]string{"at half past seven": said}}, []evalkit.Case{c}, evalkit.Options{K: 1})
	if right.Cases[0].Runs[0].Said != nil {
		t.Errorf("a run that is right keeps nothing: %v", right.Cases[0].Runs[0].Said)
	}
}
