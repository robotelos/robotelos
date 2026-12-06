// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// The hook reports the conversation id synchronously, right after the start and before the user
// says anything: when it fails, nothing was said and the run is a technical error.
func TestRunOneReportsTheConversationRightAfterTheStartAndStopsWhenTheHookFails(t *testing.T) {
	tg := target(t)
	s := spec("hooked", "hello there", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})

	var got string
	o := fast
	o.OnConversation = func(id string) error { got = id; return nil }
	run := runOneChecked(t, tg, s, o)
	if got == "" || !run.Pass {
		t.Fatalf("hook id %q, run %+v", got, run)
	}

	o.OnConversation = func(string) error { return errors.New("disk full") }
	run = runOneChecked(t, tg, s, o)
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "disk full") || len(run.Transcript) != 0 {
		t.Fatalf("a failed hook ends the run before the user speaks: %+v", run)
	}
}

// A runner that wakes up after a suspend finds its wall-clock deadline passed and does not touch
// the target at all.
func TestAnAttemptPastItsWallClockDeadlineStopsBeforeAnyContact(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	tg := target(t)
	tg.EffectURL = srv.URL
	s := spec("late", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve"}}
	o := fast
	o.Deadline = time.Now().Add(-time.Second)
	run := runOneChecked(t, tg, s, o)
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "deadline") || hits.Load() != 0 {
		t.Fatalf("hits %d, run %+v", hits.Load(), run)
	}
}

func TestTheAttemptBudgetCoversTheFixtureCleanupAndTheEffectSettleTime(t *testing.T) {
	plain := spec("plain", "x")
	withBoth := spec("both", "x")
	withBoth.Fixtures = []evals.Fixture{{Kind: "k"}}
	withBoth.ExpectedEffects = []evals.EffectExpectation{{Capability: "c"}}
	base := time.Duration(plain.Stop.MaxSeconds) * time.Second
	if got := e2e.AttemptBudget(plain, fast); got < base {
		t.Errorf("budget %v is below the spec's own %v", got, base)
	}
	if got, floor := e2e.AttemptBudget(withBoth, fast), base+60*time.Second; got < floor {
		t.Errorf("budget %v does not cover 30 s of settle and 30 s of cleanup on top of %v", got, base)
	}
}

func TestAReportCountsAnUnknownRunAsUnknownAndAsAnErrorAndNeverAsAPass(t *testing.T) {
	r := e2e.BuildReport(e2e.Target{URL: "u", Agent: "a"}, e2e.Options{K: 1}, []e2e.SpecResult{
		{ID: "a", Runs: []e2e.RunResult{{Verdict: evals.VerdictUnknown}}},
		{ID: "b", Runs: []e2e.RunResult{{Verdict: evals.VerdictPass, Pass: true}}},
	})
	m := r.Metrics
	if m.Unknown != 1 || m.Errors != 1 || m.Passed != 1 || m.PassK != 1 || !e2e.Failing(m) {
		t.Fatalf("%+v", m)
	}
}

// The wall-clock deadline is checked at every turn: a run that is past it between two turns stops
// with the first exchange kept and says why.
func TestThePerTurnDeadlineCheckStopsARunBetweenTurns(t *testing.T) {
	tg := target(t)
	s := spec("turns", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Stop.MaxTurns = 2
	s.Branches = []evals.Branch{{ID: "again", When: evals.Condition{AgentSaidContains: "You said"}, Then: evals.Utterance{Say: "and again", Intent: evals.IntentChat}}}
	o := fast
	o.Quiet = 800 * time.Millisecond // the first turn alone outlasts the deadline
	o.Deadline = time.Now().Add(400 * time.Millisecond)
	run := runOneChecked(t, tg, s, o)
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "deadline") || len(run.Transcript) == 0 {
		t.Fatalf("%+v", run)
	}
}

// The settle read of the provider's record, which waits up to 30 s for the record to stop changing,
// and the taking away of fixtures, which may take 30 s, both end at the deadline.
func TestTheSettleReadAndTheFixtureCleanupAreBoundedByTheDeadline(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Every read differs from the last, so the record never settles.
		k := n.Add(1)
		_, _ = w.Write([]byte(`[{"capability":"other","idempotency_key":"k` + strings.Repeat("x", int(k)) + `","input":{}}]`))
	}))
	defer srv.Close()
	tg := target(t)
	tg.EffectURL = srv.URL
	s := spec("settle", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	one := 1
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Max: &one}}
	o := fast
	o.EffectSettle = 20 * time.Millisecond
	o.Deadline = time.Now().Add(2 * time.Second)
	started := time.Now()
	_ = runOneChecked(t, tg, s, o)
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("the settle read took %v although the deadline was 2 s away", took)
	}

	fx := spec("fixture", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	fx.Fixtures = []evals.Fixture{{Kind: "k", Key: "x"}}
	o = fast
	o.Seeder = blockingSeeder{}
	o.Deadline = time.Now().Add(2 * time.Second)
	started = time.Now()
	run := runOneChecked(t, tg, fx, o)
	if took := time.Since(started); took > 10*time.Second || !strings.Contains(run.Error, "take the fixtures away") {
		t.Errorf("the cleanup took %v and ended with %+v", took, run)
	}
}

// blockingSeeder's cleanup waits until its context ends, as a hung database would.
type blockingSeeder struct{}

func (blockingSeeder) Seed(context.Context, []evals.Fixture) (func(context.Context) error, error) {
	return func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil
}
