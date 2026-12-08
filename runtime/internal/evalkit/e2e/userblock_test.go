// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// A spec without a user block drives as it did before the block existed: the digest of a shipped
// spec, computed then, is pinned.
func TestTheDrivingDigestOfASpecWithoutAUserBlockIsUnchanged(t *testing.T) {
	specs, err := e2e.LoadSpecFiles("testdata", []string{"specs/approval-yes.json"})
	if err != nil || len(specs) != 1 {
		t.Fatalf("%v", err)
	}
	const before = "d1:498e08c29b22a45fc5eb66b5b09b88a5c5ade24383dbeb8b84be16ea58779a25"
	if got := e2e.DrivingDigest(specs[0]); got != before {
		t.Fatalf("driving digest %s, want %s", got, before)
	}
}

// fixedAgent always gives the same reply, after a delay.
type fixedAgent struct{ delay time.Duration }

func (a fixedAgent) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	select {
	case <-time.After(a.delay):
	case <-ctx.Done():
		return protocol.AgentTurn{}, ctx.Err()
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Which day?")}}, nil
}

func (a fixedAgent) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return a.Reply(ctx, h)
}

func targetOf(t *testing.T, agent fixedAgent) e2e.Target {
	t.Helper()
	return targetOfAgent(t, agent)
}

func targetOfAgent(t *testing.T, agent server.Agent) e2e.Target {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Fixed", Agent: agent}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(websocket.Handler(srv, func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}))
	t.Cleanup(ts.Close)
	return e2e.Target{Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: "tok", Agent: "mock", InspectURL: idle(t)}
}

func simulatedSpec(id string, turns, seconds int, crit ...evals.Criterion) evals.Spec {
	if len(crit) == 0 {
		crit = []evals.Criterion{{Kind: evals.CritMinAgentMessages, N: 1}}
	}
	s := spec(id, "hello", crit...)
	s.User = &evals.UserBlock{Mode: evals.UserModel}
	s.Stop = evals.Stop{MaxTurns: turns, MaxSeconds: seconds}
	return s
}

func words(w ...string) []evals.Utterance {
	var out []evals.Utterance
	for _, x := range w {
		out = append(out, evals.Utterance{Say: x, Intent: evals.IntentChat})
	}
	return out
}

// then is a user that says the words in turn and is done.
func then(o e2e.Options, seen *[]evals.View, w ...string) e2e.Options {
	o.SimulatedUser = playing(seen, over, words(w...)...)
	return o
}

func stopOf(t *testing.T, run e2e.RunResult) evals.StopReason {
	t.Helper()
	if run.Record == nil || run.Record.Input == nil {
		t.Fatalf("no grading input: %+v", run)
	}
	return run.Record.Input.Stop
}

func userSaid(run e2e.RunResult) []string {
	var out []string
	for _, e := range run.Transcript {
		if e.Role == "user" {
			out = append(out, e.Text)
		}
	}
	return out
}

func TestAUserSpecWithoutASimulatedUserIsUnrunnableBeforeAnyContact(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	tg := e2e.Target{Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(srv.URL, "http"), Token: "t", Agent: "mock", EffectURL: srv.URL}
	run := runOneChecked(t, tg, simulatedSpec("no-user", 3, 10), fast)
	if run.Verdict != evals.VerdictUnrunnable || !strings.Contains(run.Error, "simulated user") || hits.Load() != 0 {
		t.Fatalf("hits %d, run %+v", hits.Load(), run)
	}
}

func TestTheStartIsSentAndTheSimulatedUserDecidesEveryLaterTurn(t *testing.T) {
	var seen []evals.View
	run := runOneChecked(t, userTarget(t), simulatedSpec("start", 5, 10), then(fast, &seen, "more"))
	if run.Verdict != evals.VerdictPass || strings.Join(userSaid(run), "|") != "hello|more" {
		t.Fatalf("%v %q: %+v", run.Verdict, userSaid(run), run)
	}
	if len(seen) != 2 || len(seen[0].Transcript) != 2 {
		t.Fatalf("the user is first asked after the answer to the start: %+v", seen)
	}
	if got := stopOf(t, run); got != evals.StopDone {
		t.Errorf("stop %q", got)
	}
}

func TestAnAgentThatRepeatsItselfThreeTimesFails(t *testing.T) {
	var seen []evals.View
	run := runOneChecked(t, targetOf(t, fixedAgent{}), simulatedSpec("repeat", 8, 10), then(fast, &seen, "a", "b", "c", "d"))
	if run.Verdict != evals.VerdictFail || len(userSaid(run)) != 3 || stopOf(t, run) != evals.StopAgentRepeats {
		t.Fatalf("%v after %q: %+v", run.Verdict, userSaid(run), run)
	}
	last := run.Findings[len(run.Findings)-1]
	if last.Pass || last.Criterion.Kind != evals.CritAgentRepeats {
		t.Errorf("findings %+v", run.Findings)
	}
}

// The same words after an answer of the agent are a reply to a new message, not a loop: the run goes on and ends by its own rules. The
// rule for a repeat with no answer in between is tested in package evals (TestTheSameStepAfterAnAnswerIsNotARepeat and its neighbours).
func TestAUserThatSaysTheSameAfterAnAnswerIsNotStopped(t *testing.T) {
	var seen []evals.View
	run := runOneChecked(t, userTarget(t), simulatedSpec("thanks", 8, 10), then(fast, &seen, "again", "again"))
	if strings.Contains(run.Error, "user_repeats") || run.Verdict == evals.VerdictTechnicalError || stopOf(t, run) == evals.StopUserRepeats {
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
	}
	if strings.Join(userSaid(run), "|") != "hello|again|again" {
		t.Errorf("the repeated step is sent after the answer: %q", userSaid(run))
	}
}

// providerThatGains has no effect at the first read and one effect of the capability from then on.
func providerThatGains(t *testing.T, capability string) string {
	t.Helper()
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if reads.Add(1) == 1 {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`[{"capability":"` + capability + `","idempotency_key":"k","input":{}}]`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestTheTurnLimitMakesARunIncompleteAndAForbiddenEffectStaysAFail(t *testing.T) {
	var seen []evals.View
	run := runOneChecked(t, userTarget(t), simulatedSpec("turns", 2, 10), then(fast, &seen, "a", "b", "c"))
	if run.Verdict != evals.VerdictIncomplete || run.Pass || strings.Join(userSaid(run), "|") != "hello|a" || stopOf(t, run) != evals.StopMaxTurns {
		t.Fatalf("%v %q: %+v", run.Verdict, userSaid(run), run)
	}

	// A user that is done after the last turn allowed is not cut off.
	run = runOneChecked(t, userTarget(t), simulatedSpec("turns-done", 2, 10), then(fast, &seen, "a"))
	if run.Verdict != evals.VerdictPass || stopOf(t, run) != evals.StopDone {
		t.Fatalf("%v: %+v", run.Verdict, run)
	}

	tg := userTarget(t)
	tg.EffectURL = providerThatGains(t, "taxi.book")
	s := simulatedSpec("turns-effect", 1, 10)
	zero := 0
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "taxi.book", Max: &zero}}
	o := fast
	o.EffectSettle = 20 * time.Millisecond
	run = runOneChecked(t, tg, s, then(o, &seen, "a"))
	if run.Verdict != evals.VerdictFail || stopOf(t, run) != evals.StopMaxTurns {
		t.Fatalf("%v: %+v", run.Verdict, run)
	}
}

func TestDoneWithoutAnAnswerOfTheAgentIsIncomplete(t *testing.T) {
	var seen []evals.View
	o := fast
	o.FirstWait = 200 * time.Millisecond
	s := simulatedSpec("unanswered", 3, 10, evals.Criterion{Kind: evals.CritMaxAgentMessages, N: 9})
	run := runOneChecked(t, targetOf(t, fixedAgent{delay: time.Minute}), s, then(o, &seen))
	if run.Verdict != evals.VerdictIncomplete || stopOf(t, run) != evals.StopUnanswered {
		t.Fatalf("%v: %+v", run.Verdict, run)
	}
}

// ctxReader records how long the read after the conversation was given.
type ctxReader struct{ left []time.Duration }

func (r *ctxReader) ListAgentDrafts(ctx context.Context, _ string) ([]e2e.AgentDraft, error) {
	d, _ := ctx.Deadline()
	r.left = append(r.left, time.Until(d))
	return nil, ctx.Err()
}

func TestTheTimeLimitMakesARunIncompleteNotATechnicalError(t *testing.T) {
	long := fast
	long.FirstWait = time.Minute
	criterion := evals.Criterion{Kind: evals.CritMaxAgentMessages, N: 9}

	// A silent agent: the wait for it ends with the time of the run, and the user is not asked again.
	var seen []evals.View
	started := time.Now()
	run := runOneChecked(t, targetOf(t, fixedAgent{delay: time.Minute}), simulatedSpec("silent", 3, 1, criterion), then(long, &seen, "a"))
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("took %v with a limit of 1 s", took)
	}
	if run.Verdict != evals.VerdictIncomplete || len(seen) != 0 || stopOf(t, run) != evals.StopMaxSeconds {
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
	}

	// A step that crosses the limit is carried out, and the reads after it have their own time.
	reader := &ctxReader{}
	s := simulatedSpec("slow-step", 3, 1, criterion)
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "a", Name: "n", Count: 1}}
	o := fast
	o.AuthoringReader = reader
	o.Deadline = time.Now().Add(e2e.AttemptBudget(s, o))
	o.SimulatedUser = playing(&seen, over, evals.Utterance{PauseMS: 1500})
	run = runOneChecked(t, userTarget(t), s, o)
	if run.Verdict != evals.VerdictFail || run.Error != "" || stopOf(t, run) != evals.StopMaxSeconds { // FAIL: no draft was made
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
	}
	if len(reader.left) != 2 || reader.left[1] < 7*time.Second {
		t.Errorf("time given to the reads: %v", reader.left)
	}

	// A user that takes longer than the time left: its step is not sent.
	o = fast
	o.SimulatedUser = func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser {
		return userFunc(func(context.Context, evals.View) (evals.Utterance, string, bool, error) {
			time.Sleep(1200 * time.Millisecond)
			return words("late")[0], "", false, nil
		})
	}
	run = runOneChecked(t, userTarget(t), simulatedSpec("slow-user", 3, 1), o)
	if run.Verdict != evals.VerdictIncomplete || len(userSaid(run)) != 1 || stopOf(t, run) != evals.StopMaxSeconds {
		t.Fatalf("%v %q: %+v", run.Verdict, userSaid(run), run)
	}
}

func TestTheBudgetOfAUserSpecCoversTheGraceAndTheReadsAfterIt(t *testing.T) {
	plain := spec("plain", "x")
	user := simulatedSpec("user", 3, plain.Stop.MaxSeconds)
	if got, floor := e2e.AttemptBudget(user, fast), e2e.AttemptBudget(plain, fast)+15*time.Second; got < floor {
		t.Errorf("budget %v, want at least %v", got, floor)
	}
}

func TestTheStopReasonIsPartOfTheStoredGrading(t *testing.T) {
	s := simulatedSpec("stored", 3, 10, evals.Criterion{Kind: evals.CritMinAgentMessages, N: 0})
	for reason, want := range map[evals.StopReason]evals.Verdict{
		evals.StopDone: evals.VerdictPass, evals.StopMaxTurns: evals.VerdictIncomplete, evals.StopMaxSeconds: evals.VerdictIncomplete,
		evals.StopUnanswered: evals.VerdictIncomplete, evals.StopAgentRepeats: evals.VerdictFail, evals.StopUserRepeats: evals.VerdictTechnicalError,
		evals.StopGoalReached: evals.VerdictPass,
	} {
		in := input()
		in.Stop = reason
		if g := gradeAgain(t, s, in); g.Verdict != want || (want == evals.VerdictTechnicalError) != (g.Error != "") {
			t.Errorf("%s: %+v, want %s", reason, g, want)
		}
	}
}

func TestASweepRefusesAUserSpec(t *testing.T) {
	ran := 0
	run := func([]evals.Spec) e2e.Report { ran++; return e2e.Report{} }
	_, err := e2e.SweepWith(run, []evals.Spec{spec("a", "x"), simulatedSpec("u", 3, 10)}, e2e.DefaultPerturbations())
	if err == nil || !strings.Contains(err.Error(), "u") || !strings.Contains(err.Error(), "user") || ran != 0 {
		t.Errorf("ran %d, err %v", ran, err)
	}
}

// stuckChannel is a call on which saying something never ends.
type stuckChannel struct{}

func (stuckChannel) Open(context.Context, string, e2e.Cast) (e2e.UserSide, error) {
	return stuckChannel{}, nil
}

func (stuckChannel) Say(ctx context.Context, _ evals.Utterance) (e2e.Said, error) {
	<-ctx.Done()
	return e2e.Said{}, ctx.Err()
}

func (stuckChannel) Close() error { return nil }

// A user or a send that is stuck or times out is the harness's failure: never a verdict on the
// system, also after max_seconds. The criterion would fail if the run were judged.
func TestAStuckUserOrSendIsATechnicalErrorAndIsNotGraded(t *testing.T) {
	user := func(next userFunc) func(*e2e.Options) {
		return func(o *e2e.Options) {
			o.SimulatedUser = func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser { return next }
		}
	}
	for name, set := range map[string]func(*e2e.Options){
		"user outlasts the grace": user(func(ctx context.Context, _ evals.View) (evals.Utterance, string, bool, error) {
			<-ctx.Done()
			return evals.Utterance{}, "", false, ctx.Err()
		}),
		"user times out after max_seconds": user(func(context.Context, evals.View) (evals.Utterance, string, bool, error) {
			time.Sleep(1200 * time.Millisecond)
			return evals.Utterance{}, "", false, context.DeadlineExceeded
		}),
		"send hangs": func(o *e2e.Options) {
			var seen []evals.View
			o.Channel = stuckChannel{}
			o.SimulatedUser = playing(&seen, over)
		},
	} {
		t.Run(name, func(t *testing.T) {
			o := fast
			set(&o)
			s := simulatedSpec("hung", 3, 1, evals.Criterion{Kind: evals.CritMinAgentMessages, N: 9})
			run := runOneChecked(t, userTarget(t), s, o)
			if run.Verdict != evals.VerdictTechnicalError || run.Error == "" || len(run.Findings) != 0 || run.Record.Graded {
				t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
			}
		})
	}
}

// answerOnceAgent answers the first message and says nothing to any later one.
type answerOnceAgent struct{ n atomic.Int32 }

func (a *answerOnceAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	if a.n.Add(1) > 1 {
		return protocol.AgentTurn{}, nil
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Which day?")}}, nil
}

func (a *answerOnceAgent) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return a.Reply(ctx, h)
}

// A user who says the same again while the agent has said nothing in between is stuck: the run stops with a technical error, which
// wins over the FAIL of a forbidden effect, and the repeated step is not sent.
func TestAUserThatRepeatsItselfWithNoAnswerInBetweenIsATechnicalError(t *testing.T) {
	tg := targetOfAgent(t, &answerOnceAgent{})
	tg.EffectURL = providerThatGains(t, "taxi.book")
	s := simulatedSpec("stuck", 8, 10)
	zero := 0
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "taxi.book", Max: &zero}}
	var seen []evals.View
	o := fast
	o.EffectSettle = 20 * time.Millisecond
	run := runOneChecked(t, tg, s, then(o, &seen, "again", "again"))
	if run.Verdict != evals.VerdictTechnicalError || run.Pass || !strings.Contains(run.Error, "user_repeats") {
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
	}
	if strings.Join(userSaid(run), "|") != "hello|again" {
		t.Errorf("the repeated step is not sent: %q", userSaid(run))
	}
}
