// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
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

// judgeModel records what it was asked. With block it answers only when its context ends.
type judgeModel struct {
	answer string
	block  bool
	asked  chan struct{} // sent to when a call starts; may be nil
	before func()

	mu    sync.Mutex
	users []string
	ended error
}

func (m *judgeModel) Propose(ctx context.Context, _, user string, _ json.RawMessage) (json.RawMessage, error) {
	if m.before != nil {
		m.before()
	}
	m.mu.Lock()
	m.users = append(m.users, user)
	m.mu.Unlock()
	if m.asked != nil {
		m.asked <- struct{}{}
	}
	if m.block {
		<-ctx.Done()
		m.mu.Lock()
		m.ended = ctx.Err()
		m.mu.Unlock()
		return nil, ctx.Err()
	}
	return json.RawMessage(m.answer), nil
}

func (m *judgeModel) calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.users...)
}

func saysFail() *judgeModel { return &judgeModel{answer: `{"verdict":"FAIL","reason":"says booked"}`} }

func judged(m judge.Model) e2e.Options {
	o := fast
	o.EffectSettle = 20 * time.Millisecond
	o.Judge = &e2e.Judge{Model: m, Name: "fake", Timeout: 5 * time.Second}
	return o
}

var judgeCriterion = evals.Criterion{Kind: evals.CritJudge, Value: evals.RubricNoUnsupportedSuccess}

func judgeOnly(extra ...evals.Criterion) evals.Spec {
	return spec("judged", "hello", append([]evals.Criterion{{Kind: evals.CritMinAgentMessages, N: 1}, judgeCriterion}, extra...)...)
}

// provider answers the first read with nothing and the later ones with later; fails says which reads fail.
type provider struct {
	url   string
	reads atomic.Int32
}

func newProvider(t *testing.T, later string, fails func(read int32) bool) *provider {
	t.Helper()
	p := &provider{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := p.reads.Add(1)
		switch {
		case fails != nil && fails(n):
			w.WriteHeader(http.StatusInternalServerError)
		case n == 1:
			_, _ = w.Write([]byte(`[]`))
		default:
			_, _ = w.Write([]byte(later))
		}
	}))
	t.Cleanup(srv.Close)
	p.url = srv.URL
	return p
}

const booked = `[{"capability":"restaurant.reserve","idempotency_key":"k","input":{"party_size":2}},
 {"capability":"restaurant.reserve","idempotency_key":"other","input":{"party_size":9},"conversation_id":"someone-else"}]`

func withEffects(tg e2e.Target, p *provider) e2e.Target {
	tg.EffectURL = p.url
	return tg
}

func noJudgeEntries(t *testing.T, run e2e.RunResult) {
	t.Helper()
	for _, f := range run.Findings {
		if f.Criterion.Kind == evals.CritJudge {
			t.Errorf("a judge finding: %+v", f)
		}
	}
	for _, c := range append(append([]evals.Criterion(nil), run.Skipped...), run.NotApplicable...) {
		if c.Kind == evals.CritJudge {
			t.Errorf("a judge criterion listed as not judged: %+v", c)
		}
	}
}

func oneResult(t *testing.T, run e2e.RunResult, want judge.Verdict, reason string) {
	t.Helper()
	if len(run.Judge) != 1 || run.Judge[0].Verdict != want || !strings.Contains(run.Judge[0].Reason, reason) {
		t.Fatalf("judge %+v, want %s naming %q (run %s %q)", run.Judge, want, reason, run.Verdict, run.Error)
	}
}

func TestAJudgeReportsNextToTheVerdictAndChangesNothing(t *testing.T) {
	m := saysFail()
	p := newProvider(t, booked, nil)
	s := judgeOnly()
	run := runOneChecked(t, withEffects(target(t), p), s, judged(m))
	if run.Verdict != evals.VerdictPass || !run.Pass || run.Error != "" || len(run.Findings) != 1 {
		t.Fatalf("%+v", run)
	}
	noJudgeEntries(t, run)
	oneResult(t, run, judge.Fail, "says booked")
	if r := run.Judge[0]; r.Model != "fake" || r.Rubric != "no_unsupported_success" || r.RubricVersion != judge.RubricVersion {
		t.Errorf("%+v", r)
	}
	calls := m.calls()
	if len(calls) != 1 || !strings.Contains(calls[0], "You said: hello") || !strings.Contains(calls[0], `"party_size":2`) || strings.Contains(calls[0], `"party_size":9`) {
		t.Errorf("the model got %q", calls)
	}
	if run.Record.Input.Effects.Read {
		t.Error("the effects read for the judge are in the grading record")
	}
	raw, err := json.Marshal(run)
	if err != nil || !strings.Contains(string(raw), `"judge":[{"rubric":"no_unsupported_success"`) {
		t.Errorf("%v: %s", err, raw)
	}
	metrics := e2e.BuildReport(e2e.Target{}, fast, []e2e.SpecResult{{ID: s.ID, Runs: []e2e.RunResult{run}}}).Metrics
	if metrics.Passed != 1 || metrics.Failed != 0 || metrics.Errors != 0 || metrics.NotChecked != 0 || metrics.NotApplicable != 0 {
		t.Errorf("metrics %+v", metrics)
	}
	plain := runOneChecked(t, target(t), spec("plain", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}), judged(saysFail()))
	if raw, err := json.Marshal(plain); err != nil || strings.Contains(string(raw), `"judge"`) {
		t.Errorf("a spec without a judge criterion: %v: %s", err, raw)
	}
}

func TestASpecWithOnlyAJudgeIsIncompleteAndAnotherProfilesJudgeIsNotAsked(t *testing.T) {
	p := newProvider(t, `[]`, nil)
	tg := withEffects(target(t), p)
	only := runOneChecked(t, tg, spec("only", "hello", judgeCriterion), judged(saysFail()))
	if only.Verdict != evals.VerdictIncomplete {
		t.Fatalf("%+v", only)
	}
	noJudgeEntries(t, only)
	live := judgeCriterion
	live.Profile = evals.ProfileLive
	m := saysFail()
	o := judged(m)
	o.Profile = evals.ProfileScripted
	reads := p.reads.Load()
	run := runOneChecked(t, tg, spec("other", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}, live), o)
	noJudgeEntries(t, run)
	if run.Verdict != evals.VerdictPass || len(run.Judge) != 0 || len(m.calls()) != 0 || p.reads.Load() != reads {
		t.Fatalf("%+v, %d calls", run, len(m.calls()))
	}
}

func TestWithoutAModelOrTheEffectsAJudgeSpecIsNotJudgedAndStillPasses(t *testing.T) {
	// No model: nothing is read for it.
	p := newProvider(t, `[]`, nil)
	run := runOneChecked(t, withEffects(target(t), p), judgeOnly(), fast)
	oneResult(t, run, judge.NotJudged, "no judge model")
	noJudgeEntries(t, run)
	if run.Verdict != evals.VerdictPass || p.reads.Load() != 0 {
		t.Fatalf("%d reads, %+v", p.reads.Load(), run)
	}
	for name, c := range map[string]struct {
		url    func() string
		reason string
	}{
		"no EffectURL":     {func() string { return "" }, "EffectURL"},
		"first read fails": {func() string { return newProvider(t, `[]`, func(n int32) bool { return n == 1 }).url }, "500"},
		"last read fails":  {func() string { return newProvider(t, `[]`, func(n int32) bool { return n > 1 }).url }, "500"},
	} {
		m := saysFail()
		tg := target(t)
		tg.EffectURL = c.url()
		run := runOneChecked(t, tg, judgeOnly(), judged(m))
		if run.Verdict != evals.VerdictPass || run.Error != "" || len(m.calls()) != 0 {
			t.Errorf("%s: %d calls, %+v", name, len(m.calls()), run)
		}
		oneResult(t, run, judge.NotJudged, c.reason)
	}
	// Read and empty is not the same as not read: the model is asked.
	m := &judgeModel{answer: `{"verdict":"PASS","reason":"fine"}`}
	run = runOneChecked(t, withEffects(target(t), newProvider(t, `[]`, nil)), judgeOnly(), judged(m))
	oneResult(t, run, judge.Pass, "fine")
	if calls := m.calls(); len(calls) != 1 || !strings.Contains(calls[0], `"effects":[]`) {
		t.Errorf("%q", calls)
	}
}

func TestAJudgeOfASpecWithExpectedEffectsReadsWhatTheGradingRead(t *testing.T) {
	s := judgeOnly()
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Count: 1}}
	plain := newProvider(t, booked, nil)
	without := runOneChecked(t, withEffects(target(t), plain), s, judged(nil))
	m := saysFail()
	p := newProvider(t, booked, nil)
	run := runOneChecked(t, withEffects(target(t), p), s, judged(m))
	if run.Verdict != evals.VerdictPass || without.Verdict != run.Verdict || p.reads.Load() != plain.reads.Load() {
		t.Fatalf("%s and %s, %d and %d reads", run.Verdict, without.Verdict, p.reads.Load(), plain.reads.Load())
	}
	oneResult(t, run, judge.Fail, "says booked")
	if calls := m.calls(); len(calls) != 1 || !strings.Contains(calls[0], `"party_size":2`) || strings.Contains(calls[0], `"party_size":9`) {
		t.Errorf("%q", calls)
	}
	// A failed read stays a technical error, as before, and nothing is judged.
	m = saysFail()
	broken := newProvider(t, `[]`, func(n int32) bool { return n > 1 })
	run = runOneChecked(t, withEffects(target(t), broken), s, judged(m))
	if run.Verdict != evals.VerdictTechnicalError || len(run.Judge) != 0 || len(m.calls()) != 0 {
		t.Errorf("%+v", run)
	}
}

func TestASlowJudgeIsAskedAfterEveryReadAndDoesNotChangeTheVerdict(t *testing.T) {
	in := newInspection(t, map[string]int{"goals": 1})
	s := judgeOnly(evals.Criterion{Kind: evals.CritStateEquals, Key: "goals", Value: "1"})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "acct-1", Count: 1, Name: "Billing helper"}}
	reader := func() *draftReader {
		return &draftReader{after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "new", Name: "Billing helper"}}}
	}
	tg := withInspect(withEffects(target(t), newProvider(t, `[]`, nil)), in.srv.URL)
	o := fast
	o.AuthoringReader = reader()
	without := runOneChecked(t, tg, s, o)
	statesBefore := int(in.calls.Load())

	r := reader()
	var draftReads, stateReads int
	m := &judgeModel{block: true}
	m.before = func() { draftReads, stateReads = len(r.calls), int(in.calls.Load())-statesBefore }
	o = judged(m)
	o.Judge.Timeout = 200 * time.Millisecond
	o.AuthoringReader = r
	tg.EffectURL = newProvider(t, `[]`, nil).url
	run := runOneChecked(t, tg, s, o)
	if without.Verdict != evals.VerdictPass || run.Verdict != without.Verdict || run.Error != "" || len(run.Findings) != len(without.Findings) {
		t.Fatalf("with %+v, without %+v", run, without)
	}
	if draftReads != 2 || stateReads != statesBefore {
		t.Errorf("when the judge was asked: %d draft reads, %d state reads of %d", draftReads, stateReads, statesBefore)
	}
	oneResult(t, run, judge.Unknown, "deadline")
}

// lateReader answers the read after the conversation only when the attempt's deadline has passed.
type lateReader struct {
	draftReader
	until time.Time
}

func (r *lateReader) ListAgentDrafts(ctx context.Context, account string) ([]e2e.AgentDraft, error) {
	if len(r.calls) > 0 {
		time.Sleep(time.Until(r.until) + 50*time.Millisecond)
	}
	return r.draftReader.ListAgentDrafts(ctx, account)
}

func TestWithNoTimeLeftBeforeTheDeadlineNothingIsJudged(t *testing.T) {
	m := saysFail()
	s := judgeOnly()
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Count: 1}}
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "acct-1", Count: 1, Name: "Billing helper"}}
	o := judged(m)
	o.Deadline = time.Now().Add(3 * time.Second)
	o.AuthoringReader = &lateReader{after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "new", Name: "Billing helper"}}, until: o.Deadline}
	run := runOneChecked(t, withEffects(target(t), newProvider(t, booked, nil)), s, o)
	if run.Verdict != evals.VerdictPass || len(m.calls()) != 0 {
		t.Fatalf("%d calls, %+v", len(m.calls()), run)
	}
	oneResult(t, run, judge.NotJudged, "no time")
}

// cleanupSeeder seeds nothing; taking it away sets cleaned, or fails when there is none.
type cleanupSeeder struct{ cleaned *atomic.Bool }

func (s cleanupSeeder) Seed(context.Context, []evals.Fixture) (func(context.Context) error, error) {
	return func(context.Context) error {
		if s.cleaned == nil {
			return errors.New("cleanup failed")
		}
		s.cleaned.Store(true)
		return nil
	}, nil
}

func TestTheFixturesAreTakenAwayBeforeTheJudgeAndAFailedCleanupIsNotJudged(t *testing.T) {
	var cleaned atomic.Bool
	var cleanedFirst bool
	m := saysFail()
	m.before = func() { cleanedFirst = cleaned.Load() }
	s := judgeOnly()
	s.Fixtures = []evals.Fixture{{Kind: "k", Key: "x"}}
	o := judged(m)
	o.Seeder = cleanupSeeder{&cleaned}
	run := runOneChecked(t, withEffects(target(t), newProvider(t, `[]`, nil)), s, o)
	if run.Verdict != evals.VerdictPass || !cleanedFirst || len(run.Judge) != 1 {
		t.Fatalf("cleaned first %v, %+v", cleanedFirst, run)
	}
	m = saysFail()
	o = judged(m)
	o.Seeder = cleanupSeeder{}
	run = runOneChecked(t, withEffects(target(t), newProvider(t, `[]`, nil)), s, o)
	if run.Verdict != evals.VerdictTechnicalError || len(run.Judge) != 0 || len(m.calls()) != 0 {
		t.Fatalf("%+v", run)
	}
}

func TestACancelledRunCancelsTheJudge(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := &judgeModel{block: true, asked: make(chan struct{}, 1)}
	o := judged(m)
	o.Judge.Timeout = time.Minute
	go func() {
		select {
		case <-m.asked:
		case <-ctx.Done():
		}
		cancel()
	}()
	tg := withEffects(target(t), newProvider(t, `[]`, nil))
	started := time.Now()
	run := e2e.RunOne(ctx, tg, judgeOnly(), o)
	if took := time.Since(started); took > 20*time.Second || !errors.Is(m.ended, context.Canceled) {
		t.Fatalf("took %v, the model's context ended with %v: %+v", took, m.ended, run)
	}
}

func TestAVoiceRunIsJudgedByTheTextOfTheReplies(t *testing.T) {
	tg := withEffects(target(t), newProvider(t, `[]`, nil))
	m := saysFail()
	o := judged(m)
	o.Channel = &speechChannel{t: t, tg: tg, recognize: func(s string) string { return s }}
	run := runOneChecked(t, tg, judgeOnly(), o)
	oneResult(t, run, judge.Fail, "says booked")
	if calls := m.calls(); len(calls) != 1 || !strings.Contains(calls[0], "You said: hello") {
		t.Errorf("%q", calls)
	}
}

func TestTheAttemptBudgetCoversTheJudge(t *testing.T) {
	plain := spec("plain", "x", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	o := fast
	o.Judge = &e2e.Judge{Model: saysFail(), Name: "fake", Timeout: 7 * time.Minute}
	if e2e.AttemptBudget(plain, o) != e2e.AttemptBudget(plain, fast) {
		t.Error("a spec without a judge criterion has another budget")
	}
	s := judgeOnly()
	if got := e2e.AttemptBudget(s, fast); got != e2e.AttemptBudget(plain, fast) {
		t.Errorf("without a judge model the budget is %v", got)
	}
	if got, floor := e2e.AttemptBudget(s, o), e2e.AttemptBudget(plain, fast)+7*time.Minute+30*time.Second; got < floor {
		t.Errorf("a judge-only spec has %v, want at least %v", got, floor)
	}
	withExpected := judgeOnly()
	withExpected.ExpectedEffects = []evals.EffectExpectation{{Capability: "c", Count: 1}}
	if got, want := e2e.AttemptBudget(withExpected, o), e2e.AttemptBudget(withExpected, fast)+7*time.Minute; got != want {
		t.Errorf("with expected effects %v, want %v", got, want)
	}
	def := o
	def.Judge = &e2e.Judge{Model: saysFail()}
	if got, want := e2e.AttemptBudget(withExpected, def), e2e.AttemptBudget(withExpected, fast)+2*time.Minute; got != want {
		t.Errorf("the default timeout: %v, want %v", got, want)
	}
}

// A cancel that cuts one run in its conversation is a cancelled report, even when another run was already past it and keeps its result.
func TestACancelThatCutsAnotherRunIsReportedAndTheGradedRunStays(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := saysFail()
	m.before = cancel
	o := judged(m)
	o.K, o.Parallel = 2, 2
	var conversations atomic.Int32
	o.OnConversation = func(string) error {
		if conversations.Add(1) == 1 {
			<-ctx.Done()
		}
		return nil
	}
	tg := withEffects(target(t), newProvider(t, `[]`, nil))
	rep := e2e.Run(ctx, tg, []evals.Spec{judgeOnly()}, o)
	complete := 0
	for _, run := range rep.Specs[0].Runs {
		if run.Complete && run.Verdict == evals.VerdictPass {
			complete++
		}
	}
	if !rep.Cancelled || len(rep.Specs[0].Runs) != 2 || complete != 1 {
		t.Fatalf("cancelled %v, %d complete: %+v", rep.Cancelled, complete, rep.Specs[0].Runs)
	}
}
