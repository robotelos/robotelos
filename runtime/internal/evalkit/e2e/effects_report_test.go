// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// The provider lists its effects by capability and key, so list position is not creation order. The taxi was booked first, the table
// second and the second taxi last; the record lists them taxi a, taxi b, table. The report lists them by applied_at, and only those the
// run owns: an effect another conversation caused stays out, and so do the result, the trace and the idempotency key.
const providerRecord = `[
 {"capability":"restaurant.reserve","idempotency_key":"key-r","input":{"party_size":2},"result":{"secret":"r"},"traceparent":"00-trace-r","applied_at":"2026-12-14T10:00:02Z"},
 {"capability":"restaurant.reserve","idempotency_key":"key-x","input":{"party_size":9},"result":{},"conversation_id":"conv_someone_else","applied_at":"2026-12-14T09:59:59Z"},
 {"capability":"taxi.book","idempotency_key":"key-a","input":{"at":"19:00"},"result":{"secret":"a"},"applied_at":"2026-12-14T10:00:03Z"},
 {"capability":"taxi.book","idempotency_key":"key-b","input":{"at":"18:00"},"result":{"secret":"b"},"applied_at":"2026-12-14T10:00:01Z"}
]`

func TestTheReportListsTheRunsOwnEffectsInTheOrderTheyWereApplied(t *testing.T) {
	tg := target(t)
	tg.EffectURL = emptyThen(t, 1, func() string { return providerRecord })
	s := spec("effects-listed", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "taxi.book", Count: 2}, {Capability: "restaurant.reserve", Count: 1}}
	o := fast
	o.EffectSettle = 20 * time.Millisecond
	run := runOneChecked(t, tg, s, o)
	if !run.Pass {
		t.Fatalf("the run with the expected effects passes: %s %q %+v", run.Verdict, run.Error, run.Findings)
	}
	var got []string
	for _, e := range run.Effects {
		got = append(got, e.Capability+" "+string(e.Input)+" "+e.AppliedAt)
	}
	want := []string{
		`taxi.book {"at":"18:00"} 2026-12-14T10:00:01Z`,
		`restaurant.reserve {"party_size":2} 2026-12-14T10:00:02Z`,
		`taxi.book {"at":"19:00"} 2026-12-14T10:00:03Z`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("effects in the report:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"secret", "00-trace", "key-a", "key-b", "key-r", "key-x", "conv_someone_else", `"party_size":9`, "idempotency_key", `"result"`} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the written run contains %q: %s", leak, raw)
		}
	}
	if !strings.Contains(string(raw), `"effects":[{"capability":"taxi.book","input":{"at":"18:00"},"applied_at":"2026-12-14T10:00:01Z"}`) {
		t.Errorf("the written run does not list the effects as capability, input and applied_at: %s", raw)
	}
}

// A spec without expected effects reads no effects, so the report lists none, whatever the provider holds.
func TestARunWithoutExpectedEffectsListsNoEffects(t *testing.T) {
	tg := target(t)
	tg.EffectURL = emptyThen(t, 0, func() string { return providerRecord })
	run := runOneChecked(t, tg, spec("no-effects", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}), fast)
	if !run.Pass || run.Effects != nil {
		t.Fatalf("run %s, effects %+v", run.Verdict, run.Effects)
	}
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"effects"`) {
		t.Errorf("an empty list is left out of the written run: %s", raw)
	}
}

// A written report with the list is read back as it was.
func TestAReportWithEffectsReadsBack(t *testing.T) {
	r := e2e.BuildReport(e2e.Target{URL: "u", Agent: "a"}, e2e.Options{K: 1}, []e2e.SpecResult{
		{ID: "a", Runs: []e2e.RunResult{{Verdict: evals.VerdictPass, Pass: true, Effects: []e2e.ReportedEffect{{Capability: "taxi.book", Input: json.RawMessage(`{"at":"18:00"}`), AppliedAt: "2026-12-14T10:00:01Z"}}}}},
	})
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	back, err := e2e.DecodeReport(raw) // the reader of e2e reports; the agreement command reads them with it too
	if err != nil {
		t.Fatal(err)
	}
	if got := back.Specs[0].Runs[0].Effects; len(got) != 1 || got[0].AppliedAt != "2026-12-14T10:00:01Z" || string(got[0].Input) != `{"at":"18:00"}` {
		t.Fatalf("read back %+v", got)
	}
}
