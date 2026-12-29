//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

const capitalAnswer = "Paris is the capital of France."

// opsOf lists key:state of every Operation of a run, in key order.
func (w *world) opsOf(runID string) string {
	return w.str(`SELECT string_agg(op_key || ':' || state, ',' ORDER BY op_key) FROM robotelos_engine_operations WHERE run_id = $1`, runID)
}

// requireStoppedSilently asserts a react run that sent nothing: one report, then PAUSED.
func (w *world) requireStoppedSilently(runID, convID string, sm *ScriptedStepModel) {
	w.t.Helper()
	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	if got := w.opsOf(runID); got != "r/stop/not_allowed:SUCCEEDED" {
		w.t.Errorf("operations %s, want only the stop report", got)
	}
	if sm != nil && len(sm.Requests()) != 0 {
		w.t.Errorf("the step model was asked %d times, want never", len(sm.Requests()))
	}
	if n := len(w.model.Requests()); n != 0 {
		w.t.Errorf("the planner was asked %d times, want never", n)
	}
	if n := w.messagesWith(convID, capitalAnswer); n != 0 {
		w.t.Errorf("%d answers were posted, want none", n)
	}
}

func TestAReactRunWithoutToolsPostsTheModelsAnswer(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, convID := w.submitReact("What is the capital of France?")

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Fatalf("the answer was posted %d times, want once", n)
	}
	if got := w.opsOf(runID); got != "m1:SUCCEEDED,r/say/m1:SUCCEEDED" {
		t.Errorf("operations %s", got)
	}
	reqs := sm.Requests()
	if len(reqs) != 1 || reqs[0].Step != 1 || reqs[0].Text != "What is the capital of France?" || reqs[0].AccountID != alice.Account ||
		reqs[0].Agent.Digest != "sha256:rel" {
		t.Errorf("the step model was asked %+v", reqs)
	}
	if n := len(w.model.Requests()); n != 0 {
		t.Errorf("the planner was asked %d times, want never", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
		t.Errorf("%d goals, want none", n)
	}
}

func TestAReactRunOfAnAgentThatIsNotReactSendsNothing(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: engine.Agent{Digest: "sha256:abc"}}
	sm := answering(capitalAnswer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, convID := w.submitReact("What is the capital of France?")
	w.requireStoppedSilently(runID, convID, sm)
}

func TestAReactRunWithoutAStepModelSendsNothing(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, nil))

	runID, convID := w.submitReact("What is the capital of France?")
	w.requireStoppedSilently(runID, convID, nil)
}

func TestAReactRunStopsWhenTheModelFailsThreeTimes(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	sm.fail = 3
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, convID := w.submitReact("What is the capital of France?")

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	if got := w.opsOf(runID); got != "m1:FAILED,r/stop/internal:SUCCEEDED" {
		t.Errorf("operations %s", got)
	}
	if n := w.count(`SELECT attempt FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm1'`, runID); n != 3 {
		t.Errorf("the model step was tried %d times, want 3", n)
	}
	if n := len(sm.Requests()); n != 3 {
		t.Errorf("the step model was asked %d times, want 3", n)
	}
	if n := w.messagesWith(convID, capitalAnswer); n != 0 {
		t.Errorf("%d answers were posted, want none", n)
	}
}

func TestAReactRunRetriesATransientModelFailureAndPostsOnce(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	sm.fail = 1
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, convID := w.submitReact("What is the capital of France?")

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Fatalf("the answer was posted %d times, want once", n)
	}
	if n := w.count(`SELECT attempt FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm1'`, runID); n != 2 {
		t.Errorf("the model step was tried %d times, want 2", n)
	}
	if reqs := sm.Requests(); len(reqs) != 2 || !reflect.DeepEqual(reqs[0], reqs[1]) {
		t.Errorf("a retry must ask the same question: %+v", reqs)
	}
}

func TestAReactRunThatCrashesAfterPostingPostsOnce(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	a := w.start(w.reactEngine("engine-A", crashAt("r/say/", true), sm))

	runID, convID := w.submitReact("What is the capital of France?")
	w.crashed(a)
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm))

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Fatalf("the answer was posted %d times, want once", n)
	}
	if n := len(sm.Requests()); n != 1 {
		t.Errorf("the step model was asked %d times, want once", n)
	}
}

func TestAReactRunGivesItsClaimBackAfterAModelCall(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, answering(capitalAnswer)))

	runID, _ := w.submitReact("What is the capital of France?")

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	model := w.count(`SELECT dispatch_epoch FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm1'`, runID)
	say := w.count(`SELECT dispatch_epoch FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'r/say/m1'`, runID)
	if say <= model {
		t.Errorf("the answer was sent in claim %d, the model was asked in claim %d: the claim was kept", say, model)
	}
}

func TestAReactRunRetriesATransientAdmissionFailureAndPostsOnce(t *testing.T) {
	w := newWorld(t)
	agents := &fakeAgents{agent: reactAgent(), err: errors.New("admission: unavailable")}
	w.agents = agents
	sm := answering(capitalAnswer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, convID := w.submitReact("What is the capital of France?")

	w.eventually("admission to be asked twice", func() bool { return agents.admissions() >= 2 })
	if got := w.runStatus(runID); got != "RUNNING" {
		t.Errorf("the run is %s while admission fails, want RUNNING", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1`, runID); n != 0 {
		t.Errorf("%d operations while admission fails, want none: %s", n, w.opsOf(runID))
	}
	if n := len(sm.Requests()); n != 0 {
		t.Errorf("the step model was asked %d times while admission failed, want never", n)
	}
	if n := w.messagesWith(convID, capitalAnswer); n != 0 {
		t.Errorf("%d answers were posted while admission failed, want none", n)
	}

	agents.setErr(nil)
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Fatalf("the answer was posted %d times, want once", n)
	}
	if got := w.opsOf(runID); got != "m1:SUCCEEDED,r/say/m1:SUCCEEDED" {
		t.Errorf("operations %s", got)
	}
}

func TestAReactRunWhoseAgentIsRefusedStopsOnce(t *testing.T) {
	w := newWorld(t)
	agents := &fakeAgents{agent: reactAgent(), err: fmt.Errorf("no active release: %w", engine.ErrRefused)}
	w.agents = agents
	sm := answering(capitalAnswer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, convID := w.submitReact("What is the capital of France?")
	w.requireStoppedSilently(runID, convID, sm)

	// Every admission happens before the pause is committed. Once the claim is given back, a paused
	// run has no wake, so no engine claims it again.
	asked := agents.admissions()
	w.eventually("the claim to be given back", func() bool {
		return w.str(`SELECT owner FROM robotelos_engine_runs WHERE run_id = $1`, runID) == ""
	})
	if got := w.str(`SELECT coalesce(wake_at::text, '') FROM robotelos_engine_runs WHERE run_id = $1`, runID); got != "" {
		t.Errorf("the paused run wakes at %s, want never", got)
	}
	if n := agents.admissions(); n != asked {
		t.Errorf("admission was asked %d more times after the pause, want none", n-asked)
	}
	if got := w.runStatus(runID); got != "PAUSED" {
		t.Errorf("the run is %s, want PAUSED", got)
	}
}

func TestAReactRunRefusedAfterPostingCompletes(t *testing.T) {
	w := newWorld(t)
	agents := &fakeAgents{agent: reactAgent()}
	w.agents = agents
	sm := answering(capitalAnswer)
	// The release is withdrawn while the answer is sent: the answer was posted, so the run is done.
	hooks := engine.Hooks{AfterDispatch: func(key string) error {
		if strings.HasPrefix(key, "r/say/") {
			agents.setErr(fmt.Errorf("no active release: %w", engine.ErrRefused))
		}
		return nil
	}}
	w.start(w.reactEngine("engine-1", hooks, sm))

	runID, convID := w.submitReact("What is the capital of France?")

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Fatalf("the answer was posted %d times, want once", n)
	}
	if got := w.opsOf(runID); got != "m1:SUCCEEDED,r/say/m1:SUCCEEDED" {
		t.Errorf("operations %s, want no stop report", got)
	}
}

func TestAReactRunStopsAtOnceWhenTheModelRefuses(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	sm.fail, sm.failWith = 3, fmt.Errorf("content policy: %w", engine.ErrRefused)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, convID := w.submitReact("What is the capital of France?")

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	if got := w.opsOf(runID); got != "m1:FAILED,r/stop/internal:SUCCEEDED" {
		t.Errorf("operations %s", got)
	}
	if n := len(sm.Requests()); n != 1 {
		t.Errorf("the step model was asked %d times, want once: a refusal is not retried", n)
	}
	if n := w.messagesWith(convID, capitalAnswer); n != 0 {
		t.Errorf("%d answers were posted, want none", n)
	}
}

func TestAReactRunThatCrashesAfterTheModelAnsweredAsksAgainAndPostsOnce(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	a := w.start(w.reactEngine("engine-A", crashAt("m1", true), sm))

	runID, convID := w.submitReact("What is the capital of France?")
	w.crashed(a)
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm))

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Fatalf("the answer was posted %d times, want once", n)
	}
	if n := w.count(`SELECT attempt FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm1'`, runID); n != 2 {
		t.Errorf("the model step was tried %d times, want 2: the unrecorded answer is asked for again", n)
	}
	if reqs := sm.Requests(); len(reqs) != 2 || !reflect.DeepEqual(reqs[0], reqs[1]) {
		t.Errorf("the second attempt must ask the same question: %+v", reqs)
	}
}

func TestAReactRunWithAnUnreadableModelStepSendsNothing(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	a := w.start(w.reactEngine("engine-A", crashAt("m1", false), sm))

	runID, convID := w.submitReact("What is the capital of France?")
	w.crashed(a)
	// A frozen input that no longer decodes: the step must fail closed, not ask the model.
	if _, err := w.admin.Exec(`UPDATE robotelos_engine_operations SET input = '{"step":"one"}' WHERE run_id = $1 AND op_key = 'm1'`, runID); err != nil {
		t.Fatal(err)
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm))

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	if got := w.opsOf(runID); got != "m1:FAILED,r/stop/internal:SUCCEEDED" {
		t.Errorf("operations %s", got)
	}
	if n := len(sm.Requests()); n != 0 {
		t.Errorf("the step model was asked %d times, want never", n)
	}
	if n := w.messagesWith(convID, capitalAnswer); n != 0 {
		t.Errorf("%d answers were posted, want none", n)
	}
}

func TestARunWithoutStrategyIsUnchanged(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	// The goal path refuses an agent whose release is react (ADR 0020), so this run is admitted with one that is not.
	w.agents = &fakeAgents{agent: engine.Agent{Digest: "sha256:rel"}}
	sm := answering(capitalAnswer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	w.requireReserved(w.ask("Book a table for two at 19:00", "Done:"))

	if n := len(sm.Requests()); n != 0 {
		t.Errorf("the step model was asked %d times, want never", n)
	}
	if got := w.str(`SELECT string_agg(request::text, ',') FROM robotelos_engine_runs`); strings.Contains(got, "strategy") {
		t.Errorf("a run without strategy stores %s", got)
	}
}

// A tool that the release does not link stays unsent until a later task settles it.
func TestAReactRunThatAsksForAnUnknownToolSendsNothing(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := &ScriptedStepModel{answer: engine.StepResult{Requests: []engine.ToolRequest{{CallID: "c1", Name: "echo", Input: []byte(`{"message":"hi"}`)}}}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, _ := w.submitReact("Say hi.")

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	// Each call is settled without being sent and told to the model; the model keeps asking, so the run
	// pauses at the step limit (ten steps offer tools, the eleventh is the final one).
	const want = "m1:SUCCEEDED,m1/t0:FAILED,m10:SUCCEEDED,m10/t0:FAILED,m11:SUCCEEDED,m11/t0:FAILED,m2:SUCCEEDED,m2/t0:FAILED,m3:SUCCEEDED,m3/t0:FAILED,m4:SUCCEEDED,m4/t0:FAILED,m5:SUCCEEDED,m5/t0:FAILED,m6:SUCCEEDED,m6/t0:FAILED,m7:SUCCEEDED,m7/t0:FAILED,m8:SUCCEEDED,m8/t0:FAILED,m9:SUCCEEDED,m9/t0:FAILED,r/stop/internal:SUCCEEDED"
	if got := w.opsOf(runID); got != want {
		t.Errorf("operations %s, want %s", got, want)
	}
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("echo was called %d times, want never", n)
	}
}

// A linked tool is called once, after its intent is committed and before the next model step,
// which gets the result; the answer is the second step's.
func TestReactRunCallsOneToolAndPostsTheAnswer(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	const answer = "The tool said: pong-42."
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{
		func(engine.StepRequest) engine.StepResult {
			return engine.StepResult{Requests: []engine.ToolRequest{{CallID: "c1", Name: "echo", Input: []byte(`{"message":"pong-42"}`)}}}
		},
		func(req engine.StepRequest) engine.StepResult {
			if len(req.ToolResults) != 1 || req.ToolResults[0].CallID != "c1" || req.ToolResults[0].Name != "echo" ||
				req.ToolResults[0].IsError || !strings.Contains(req.ToolResults[0].Text, "pong-42") {
				return engine.StepResult{Text: fmt.Sprintf("no tool result: %+v", req.ToolResults)}
			}
			return engine.StepResult{Text: answer}
		},
	}}
	var seen atomic.Int64 // the calls of echo when the intent was committed, plus one
	hooks := engine.Hooks{AfterIntent: func(key string) error {
		if key == "m1/t0" {
			seen.Store(int64(mock.calls("echo")) + 1)
		}
		return nil
	}}
	w.start(w.reactEngine("engine-1", hooks, sm, mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if seen.Load() != 1 {
		t.Errorf("echo had been called %d times when its intent was committed, want 0", seen.Load()-1)
	}
	if n := mock.calls("echo"); n != 1 {
		t.Errorf("echo was called %d times, want once", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	if got := w.opsOf(runID); got != "m1:SUCCEEDED,m1/t0:SUCCEEDED,m2:SUCCEEDED,r/say/m2:SUCCEEDED" {
		t.Errorf("operations %s", got)
	}
}

// A tool call committed before a crash goes out only after the agent is admitted: a refused agent
// sends nothing and the run stops once, as with a model step.
func TestAReactRunRefusedAfterACrashWithAToolIntentSendsNoCall(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	agents := &fakeAgents{agent: reactAgent(echoTool)}
	w.agents = agents
	sm := &ScriptedStepModel{answer: engine.StepResult{Requests: []engine.ToolRequest{{CallID: "c1", Name: "echo", Input: []byte(`{"message":"hi"}`)}}}}
	a := w.start(w.reactEngine("engine-A", crashAt("m1/t0", false), sm, mock.withTools))

	runID, _ := w.submitReact("Echo hi.")
	w.crashed(a)
	agents.setErr(fmt.Errorf("no active release: %w", engine.ErrRefused))
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("echo was called %d times, want never", n)
	}
	if got := w.opsOf(runID); !strings.Contains(got, "m1/t0:AUTHORIZED") || !strings.Contains(got, "r/stop/not_allowed:SUCCEEDED") {
		t.Errorf("operations %s, want the intent unsent and one stop report", got)
	}
}

func TestAbandoningAReactRunCancelsTheModelStep(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	a := w.start(w.reactEngine("engine-A", crashAt("m1", false), sm))

	runID, convID := w.submitReact("What is the capital of France?")
	w.crashed(a)
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{
		AccountID: alice.Account, ConversationID: convID, TriggerEventID: convID + "/2", Reason: "Forget it", RunID: runID, By: alice.ID,
	}); err != nil {
		t.Fatal(err)
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm))

	w.eventually("the run to be cancelled", func() bool { return w.runStatus(runID) == "CANCELLED" })
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm1'`, runID); got != "CANCELLED" {
		t.Errorf("the model step is %s, want CANCELLED", got)
	}
	if n := len(sm.Requests()); n != 0 {
		t.Errorf("the step model was asked %d times, want never", n)
	}
	if n := w.messagesWith(convID, capitalAnswer); n != 0 {
		t.Errorf("%d answers were posted, want none", n)
	}
}

func TestACompletedReactRunNoLongerCountsAsOpenWork(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	conv, err := w.client.Start(w.ctx, "concierge", "Chat")
	if err != nil {
		t.Fatal(err)
	}
	submit := func(i int) error {
		_, _, err := engine.Submit(w.ctx, w.appDB(), engine.Request{
			AccountID: alice.Account, ConversationID: conv.ID(), TriggerEventID: fmt.Sprintf("%s/%d", conv.ID(), i),
			AgentID: "concierge", Text: "What is the capital of France?", Strategy: steps.StrategyReact,
		})
		return err
	}
	for i := range engine.MaxOpenGoals {
		if err := submit(i); err != nil {
			t.Fatal(err)
		}
	}
	if err := submit(engine.MaxOpenGoals); !errors.Is(err, engine.ErrTooManyGoals) {
		t.Fatalf("submit beyond the limit = %v, want ErrTooManyGoals", err)
	}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, answering(capitalAnswer)))
	w.eventually("the runs to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == engine.MaxOpenGoals
	})
	if err := submit(engine.MaxOpenGoals); err != nil {
		t.Fatalf("submit after the runs completed = %v, want room", err)
	}
}

// An answer whose sending was cut short is settled before admission is asked: the agent is
// refused after the crash, the answer is posted once and the run completes without a stop report.
func TestAReactRunRefusedAfterACrashWhilePostingCompletes(t *testing.T) {
	for name, after := range map[string]bool{"sent": true, "not sent": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			agents := &fakeAgents{agent: reactAgent()}
			w.agents = agents
			sm := answering(capitalAnswer)
			a := w.start(w.reactEngine("engine-A", crashAt("r/say/", after), sm))

			runID, convID := w.submitReact("What is the capital of France?")
			w.crashed(a)
			agents.setErr(fmt.Errorf("no active release: %w", engine.ErrRefused))
			w.start(w.reactEngine("engine-B", engine.Hooks{}, sm))

			w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
			if n := w.messagesWith(convID, capitalAnswer); n != 1 {
				t.Fatalf("the answer was posted %d times, want once", n)
			}
			if got := w.opsOf(runID); got != "m1:SUCCEEDED,r/say/m1:SUCCEEDED" {
				t.Errorf("operations %s, want no stop report", got)
			}
		})
	}
}

// gatedStepModel holds each of the first two model calls until the test lets it go, and answers
// the first with a different text than every later call.
type gatedStepModel struct {
	mu      sync.Mutex
	calls   int
	entered [2]chan struct{}
	release [2]chan struct{}
}

const staleAnswer = "Lyon is the capital of France."

func newGatedStepModel() *gatedStepModel {
	g := &gatedStepModel{}
	for i := range g.entered {
		g.entered[i], g.release[i] = make(chan struct{}), make(chan struct{})
	}
	return g
}

func (g *gatedStepModel) Step(ctx context.Context, _ engine.StepRequest) (engine.StepResult, error) {
	g.mu.Lock()
	n := g.calls
	g.calls++
	g.mu.Unlock()
	if n >= len(g.entered) {
		return engine.StepResult{Text: capitalAnswer}, nil
	}
	close(g.entered[n])
	select {
	case <-g.release[n]:
	case <-ctx.Done():
		return engine.StepResult{}, ctx.Err()
	}
	if n == 0 {
		return engine.StepResult{Text: staleAnswer}, nil
	}
	return engine.StepResult{Text: capitalAnswer}, nil
}

func (g *gatedStepModel) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(20 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// Engine A's model step outlives its lease: engine B takes the run over and asks again, and A's
// late answer, returned while B's attempt is in flight, overwrites nothing and is never posted.
func TestAReactModelStepThatOutlivesItsLeaseIsAnsweredOnce(t *testing.T) {
	w := newWorld(t)
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := newGatedStepModel()
	a := w.reactEngine("engine-A", engine.Hooks{}, sm)

	runID, convID := w.submitReact("What is the capital of France?")
	aDone := make(chan error, 1)
	// Passes of engine A, run by hand until one claims the run, so that the test knows when it returned.
	go func() {
		for {
			worked, err := a.RunOnce(w.ctx)
			if worked || err != nil {
				aDone <- err
				return
			}
			select {
			case <-w.ctx.Done():
				aDone <- w.ctx.Err()
				return
			case <-time.After(25 * time.Millisecond):
			}
		}
	}()
	select {
	case <-sm.entered[0]:
	case err := <-aDone:
		t.Fatalf("engine A's pass returned %v before it asked the model", err)
	case <-time.After(20 * time.Second):
		t.Fatal("timed out waiting for engine A to ask the model")
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm))
	waitFor(t, sm.entered[1], "engine B to take the run over and ask again")

	close(sm.release[0])
	select {
	case err := <-aDone:
		if err != nil {
			t.Fatalf("engine A's pass returned %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("engine A's pass did not return")
	}
	if got := w.str(`SELECT state || '/' || attempt FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm1'`, runID); got != "DISPATCHING/2" {
		t.Errorf("after A returned the model step is %s, want B's attempt in flight (DISPATCHING/2)", got)
	}

	close(sm.release[1])
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Errorf("B's answer was posted %d times, want once", n)
	}
	if n := w.messagesWith(convID, staleAnswer); n != 0 {
		t.Errorf("A's late answer was posted %d times, want never", n)
	}
	if got := w.opsOf(runID); got != "m1:SUCCEEDED,r/say/m1:SUCCEEDED" {
		t.Errorf("operations %s", got)
	}
	if got := w.str(`SELECT attempt::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm1'`, runID); got != "2" {
		t.Errorf("the model step was tried %s times, want 2", got)
	}
	if n := sm.count(); n != 2 {
		t.Errorf("the step model was asked %d times, want 2", n)
	}
}
