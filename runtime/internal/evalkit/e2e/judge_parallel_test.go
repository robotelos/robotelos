// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
)

// The effect reads that only the judge needs are not part of the run's duration: the judge is advisory and changes no metric.
func TestTheDurationLeavesOutTheEffectReadsOnlyTheJudgeNeeds(t *testing.T) {
	const slow = 1500 * time.Millisecond
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if reads.Add(1) == 1 {
			time.Sleep(slow) // the read before the conversation
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	tg := target(t)
	tg.EffectURL = srv.URL
	o := judged(saysFail())
	o.EffectSettle = slow // the read after it
	started := time.Now()
	run := e2e.RunOne(t.Context(), tg, judgeOnly(), o)
	took := time.Since(started)
	oneResult(t, run, judge.Fail, "says booked")
	if reads.Load() != 3 || took < 2*slow {
		t.Fatalf("%d reads in %v: the judge's reads were not made", reads.Load(), took)
	}
	if got := time.Duration(run.DurationMS) * time.Millisecond; got <= 0 || got >= slow {
		t.Errorf("duration %v includes a read only the judge needs (the run took %v)", got, took)
	}
}

// A read the grading needs stays in the duration, also when the judge shares it.
func TestTheDurationKeepsTheEffectReadsTheGradingNeeds(t *testing.T) {
	s := judgeOnly()
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Count: 1}}
	o := judged(saysFail())
	o.EffectSettle = time.Second
	run := e2e.RunOne(t.Context(), withEffects(target(t), newProvider(t, booked, nil)), s, o)
	if len(run.Judge) != 1 || run.DurationMS < o.EffectSettle.Milliseconds() {
		t.Errorf("duration %d ms, judge %+v", run.DurationMS, run.Judge)
	}
}

const notAttributable = "runs were under way in parallel and a new effect cannot be attributed to one conversation: the effect or the run names no conversation id"

// emptyThen answers the first empty reads with nothing and the later ones with what later returns.
func emptyThen(t *testing.T, empty int, later func() string) string {
	t.Helper()
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if int(reads.Add(1)) <= empty {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(later()))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

const unnamed = `[{"capability":"restaurant.reserve","idempotency_key":"k","input":{"party_size":2}}]`

func TestWithRunsInParallelAnEffectThatNamesNoConversationIsNotJudged(t *testing.T) {
	expected := judgeOnly()
	expected.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Count: 1}}
	for name, c := range map[string]struct {
		spec               evals.Spec
		k, parallel, empty int // empty: the reads before the conversations
		notJudged          bool
	}{
		"the judge's own read":              {judgeOnly(), 2, 2, 2, true},
		"the effects the grading read":      {expected, 2, 2, 2, true},
		"one run in all":                    {judgeOnly(), 1, 4, 1, false},
		"one run in all, expected effects":  {expected, 1, 4, 1, false},
		"one run at a time":                 {judgeOnly(), 1, 1, 1, false},
		"one run at a time, effects shared": {expected, 1, 0, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := saysFail()
			o := judged(m)
			o.K, o.Parallel = c.k, c.parallel
			tg := target(t)
			tg.EffectURL = emptyThen(t, c.empty, func() string { return unnamed })
			rep := e2e.Run(t.Context(), tg, []evals.Spec{c.spec}, o)
			if len(rep.Specs[0].Runs) != c.k {
				t.Fatalf("%+v", rep.Specs[0].Runs)
			}
			for _, run := range rep.Specs[0].Runs {
				if !c.notJudged {
					oneResult(t, run, judge.Fail, "says booked")
				} else if len(run.Judge) != 1 || run.Judge[0].Verdict != judge.NotJudged || run.Judge[0].Reason != notAttributable {
					t.Errorf("judge %+v (run %s %q)", run.Judge, run.Verdict, run.Error)
				}
				if run.Verdict != evals.VerdictPass {
					t.Errorf("the grading changed: %s %q", run.Verdict, run.Error)
				}
			}
			want := c.k
			if c.notJudged {
				want = 0
			}
			if len(m.calls()) != want {
				t.Errorf("%d calls of the judge model, want %d", len(m.calls()), want)
			}
		})
	}
}

func TestWithRunsInParallelEffectsThatNameTheirConversationAreJudged(t *testing.T) {
	var mu sync.Mutex
	var ids []string
	m := saysFail()
	o := judged(m)
	o.K, o.Parallel = 2, 2
	o.OnConversation = func(id string) error {
		mu.Lock()
		defer mu.Unlock()
		ids = append(ids, id)
		return nil
	}
	tg := target(t)
	tg.EffectURL = emptyThen(t, 2, func() string {
		mu.Lock()
		defer mu.Unlock()
		var out []string
		for _, id := range ids {
			out = append(out, `{"capability":"restaurant.reserve","idempotency_key":"`+id+`","input":{},"conversation_id":"`+id+`"}`)
		}
		return "[" + strings.Join(out, ",") + "]"
	})
	rep := e2e.Run(t.Context(), tg, []evals.Spec{judgeOnly()}, o)
	for _, run := range rep.Specs[0].Runs {
		oneResult(t, run, judge.Fail, "says booked")
	}
	for _, user := range m.calls() {
		if strings.Count(user, "restaurant.reserve") != 1 {
			t.Errorf("not the effect of the run's own conversation alone: %s", user)
		}
	}
}
