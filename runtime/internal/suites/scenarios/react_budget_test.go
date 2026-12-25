//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// These tests pin the step limit: the step after the limit is final, offers no tools and its text
// is the answer.

const budgetAnswer = "The tool said: pong-42."

// asksEcho is a model answer that requests the tool echo.
func asksEcho(engine.StepRequest) engine.StepResult {
	return engine.StepResult{Requests: []engine.ToolRequest{{CallID: "c1", Name: "echo", Input: []byte(`{"message":"pong-42"}`)}}}
}

// says is a model answer that is only text.
func says(text string) func(engine.StepRequest) engine.StepResult {
	return func(engine.StepRequest) engine.StepResult { return engine.StepResult{Text: text} }
}

// modelRows counts the model steps of a run.
func (w *world) modelRows(runID string) int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND op_key ~ '^m[0-9]+$'`, runID)
}

// frozenFinal is the final flag stored in the input of a model step.
func (w *world) frozenFinal(runID, key string) string {
	return w.str(`SELECT input::jsonb->>'final' FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, key)
}

func (w *world) pauseReason(runID string) string {
	return w.str(`SELECT pause_reason FROM robotelos_engine_runs WHERE run_id = $1`, runID)
}

func TestAtTheStepLimitTheModelAnswersWithoutTools(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho, asksEcho, says(budgetAnswer)}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.modelRows(runID); n != 3 {
		t.Errorf("%d model steps, want 3: %s", n, w.opsOf(runID))
	}
	for key, want := range map[string]string{"m1": "false", "m2": "false", "m3": "true"} {
		if got := w.frozenFinal(runID, key); got != want {
			t.Errorf("stored final of %s is %q, want %q", key, got, want)
		}
	}
	reqs := sm.Requests()
	if len(reqs) != 3 || reqs[0].Final || reqs[1].Final || !reqs[2].Final {
		t.Fatalf("the model was asked %+v, want final false, false, true", reqs)
	}
	if n := len(reqs[2].ToolResults); n != 2 {
		t.Errorf("the final step carries %d tool results, want 2", n)
	}
	if n := mock.calls("echo"); n != 2 {
		t.Errorf("echo was called %d times, want 2", n)
	}
	if n := w.messagesWith(convID, budgetAnswer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
}

// The requests of a final step are settled as no_tools_in_final_step and never sent; then the run pauses.
func TestAToolRequestInTheFinalStepEndsTheRunWithAReport(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	if got := w.pauseReason(runID); got != "max_steps" {
		t.Errorf("pause reason %q, want max_steps", got)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'r/stop/internal'`, runID); got != "SUCCEEDED" {
		t.Errorf("the stop report is %q, want SUCCEEDED", got)
	}
	if got := w.opsOf(runID); got != "m1:SUCCEEDED,m1/t0:SUCCEEDED,m2:SUCCEEDED,m2/t0:SUCCEEDED,m3:SUCCEEDED,m3/t0:FAILED,r/stop/internal:SUCCEEDED" {
		t.Errorf("operations %s, want m3/t0 settled and no m4", got)
	}
	if got := w.str(`SELECT attempt || '|' || error FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm3/t0'`, runID); got != "0|no_tools_in_final_step" {
		t.Errorf("the final-step call is %q, want 0|no_tools_in_final_step", got)
	}
	if n := mock.calls("echo"); n != 2 {
		t.Errorf("echo was called %d times, want 2 and none for the final step", n)
	}
	// The stop report tells the person in its own message; no r/say operation exists (see the operations above).
}

func TestAFinalStepWithTextAndRequestsIsPostedOnceAndCompletes(t *testing.T) {
	both := func(engine.StepRequest) engine.StepResult {
		r := asksEcho(engine.StepRequest{})
		r.Text = budgetAnswer
		return r
	}
	answers := []func(engine.StepRequest) engine.StepResult{asksEcho, asksEcho, both}

	t.Run("completes", func(t *testing.T) {
		o := obstest.New(t)
		w := newWorld(t)
		w.telemetry = o.Providers
		mock := w.mcpMock()
		w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
		sm := &sequenceStepModel{answers: answers}
		w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

		runID, convID := w.submitReact("Echo pong-42.")

		w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
		w.claimGivenBack(runID)
		if n := w.messagesWith(convID, budgetAnswer); n != 1 {
			t.Errorf("the answer was posted %d times, want once", n)
		}
		if n := mock.calls("echo"); n != 2 {
			t.Errorf("echo was called %d times, want 2", n)
		}
		if n := stopsOf(o, "final_forced"); n != 1 {
			t.Errorf("stops {final_forced} = %d, want 1", n)
		}
	})

	t.Run("crash after the answer was sent and a refused agent", func(t *testing.T) {
		w := newWorld(t)
		mock := w.mcpMock()
		w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
		sm := &sequenceStepModel{answers: answers}
		a := w.start(w.reactEngine("engine-A", crashOnceAt("r/say/m3", true), sm, mock.withTools))

		runID, convID := w.submitReact("Echo pong-42.")
		w.crashed(a)
		// The release is withdrawn while the engine is down: the answer was posted, so the run is done.
		w.agents = &fakeAgents{err: fmt.Errorf("no active release: %w", engine.ErrRefused)}
		w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

		w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
		if n := w.messagesWith(convID, budgetAnswer); n != 1 {
			t.Errorf("the answer was posted %d times, want once", n)
		}
		if n := mock.calls("echo"); n != 2 {
			t.Errorf("echo was called %d times, want 2", n)
		}
	})
}

func TestACrashWhilePostingTheForcedAnswerPostsOnce(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho, asksEcho, says(budgetAnswer)}}
	// The crash comes after the answer was sent and before it was recorded, so the restart must not post it again.
	a := w.start(w.reactEngine("engine-A", crashOnceAt("r/say/m3", true), sm, mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")
	w.crashed(a)
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, budgetAnswer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'r/say/m3'`, runID); got != "SUCCEEDED" {
		t.Errorf("the answer operation is %q, want SUCCEEDED", got)
	}
	if n := w.modelRows(runID); n != 3 {
		t.Errorf("%d model steps, want 3: %s", n, w.opsOf(runID))
	}
	if n := len(sm.Requests()); n != 3 {
		t.Errorf("the model was asked %d times, want 3", n)
	}
}

func TestAMaxStepsOfZeroStopsAsUnset(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(0, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{says(budgetAnswer)}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)
	// An unset limit is not the step limit: no stop is counted.
	if _, ok := o.Metric(stopsMetric); ok {
		t.Errorf("an unset limit recorded %s: %d", stopsMetric, o.Count(stopsMetric))
	}
	if n := len(sm.Requests()); n != 0 {
		t.Errorf("the model was asked %d times, want never", n)
	}
	if got := w.opsOf(runID); got != "r/stop/internal:SUCCEEDED" {
		t.Errorf("operations %s, want only the stop report (no m1)", got)
	}
	if got := w.pauseReason(runID); got != "max_steps_unset" {
		t.Errorf("pause reason %q, want max_steps_unset", got)
	}
	if n := w.messagesWith(convID, budgetAnswer); n != 0 {
		t.Errorf("%d answers were posted, want none", n)
	}
}

func TestTheFinalFlagSurvivesARestartWithAHigherLimit(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	// m3 and every later answer only asks for the tool.
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho}}
	a := w.start(w.reactEngine("engine-A", crashOnceAt("m3", true), sm, mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")
	w.crashed(a)
	// The release now allows more steps. The engine copies its agents at construction.
	w.agents = &fakeAgents{agent: reactAgentWithLimit(10, echoTool)}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	reqs := sm.Requests()
	if len(reqs) != 4 {
		t.Fatalf("the model was asked %d times, want 4 (m3 twice)", len(reqs))
	}
	for i, r := range reqs {
		if want := i >= 2; r.Final != want {
			t.Errorf("request %d (step %d) has final %v, want %v", i, r.Step, r.Final, want)
		}
	}
	if got := w.opsOf(runID); got != "m1:SUCCEEDED,m1/t0:SUCCEEDED,m2:SUCCEEDED,m2/t0:SUCCEEDED,m3:SUCCEEDED,m3/t0:FAILED,r/stop/internal:SUCCEEDED" {
		t.Errorf("operations %s, want m3/t0 settled", got)
	}
	if n := mock.calls("echo"); n != 2 {
		t.Errorf("echo was called %d times, want 2", n)
	}
	if got := w.pauseReason(runID); got != "max_steps" {
		t.Errorf("pause reason %q, want max_steps", got)
	}
}

// The engine dies after the final-step call was settled and before the stop: the restarted engine
// does not record or count the call again, and the stop is counted once.
func TestARestartAfterAFinalStepCallWasSettledCountsItOnce(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho}}
	a := w.start(w.reactEngine("engine-A", crashOnceAt("m3/t0", false), sm, mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")
	w.crashed(a)
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))
	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)

	if n := o.Count(toolCallsMetric, "robotelos.tool.kind", "mcp", "robotelos.outcome", "denied", "robotelos.reason", "no_tools_in_final_step"); n != 1 {
		t.Errorf("tool calls {mcp, denied, no_tools_in_final_step} = %d over both engines, want 1", n)
	}
	if n := stopsOf(o, "max_steps"); n != 1 {
		t.Errorf("stops {max_steps} = %d, want 1", n)
	}
	if n := mock.calls("echo"); n != 2 {
		t.Errorf("echo was called %d times, want 2", n)
	}
	checkEngine(t, w.admin)
}
