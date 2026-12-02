//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/engine"
)

// These tests pin what a crash does to a tool call: at most one call per operation key. No
// idempotency key reaches the MCP server, so they claim nothing about the server's own effect.

const toolOpKey = "m1/t0"

// crashOnceAt makes an engine die once, at the hook of one exact operation key. The hooks fire for
// every operation (model steps and reports too), so the key is compared whole.
func crashOnceAt(key string, afterDispatch bool) engine.Hooks {
	var once sync.Once
	hook := func(k string) error {
		var err error
		if k == key {
			once.Do(func() { err = engine.ErrCrash })
		}
		return err
	}
	if afterDispatch {
		return engine.Hooks{AfterDispatch: hook}
	}
	return engine.Hooks{AfterIntent: hook}
}

// echoThenAnswer asks for echo once, then answers with text when the tool result came back.
func echoThenAnswer(answer string) *sequenceStepModel {
	return &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{
		func(engine.StepRequest) engine.StepResult {
			return engine.StepResult{Requests: []engine.ToolRequest{{CallID: "c1", Name: "echo", Input: []byte(`{"message":"pong-42"}`)}}}
		},
		func(req engine.StepRequest) engine.StepResult {
			if len(req.ToolResults) != 1 || req.ToolResults[0].IsError || !strings.Contains(req.ToolResults[0].Text, "pong-42") {
				return engine.StepResult{Text: "no tool result"}
			}
			return engine.StepResult{Text: answer}
		},
	}}
}

// The engine dies after the intent is committed and before the call: the restarted engine sends
// the call once and the run completes.
func TestACrashAfterTheIntentSendsOnce(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	const answer = "The tool said: pong-42."
	sm := echoThenAnswer(answer)
	a := w.start(w.reactEngine("engine-A", crashOnceAt(toolOpKey, false), sm, mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")
	w.crashed(a)
	if n := mock.calls("echo"); n != 0 {
		t.Fatalf("echo was called %d times before the crash point, want never", n)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "AUTHORIZED" {
		t.Fatalf("the tool call is %s after the crash, want AUTHORIZED", got)
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := mock.calls("echo"); n != 1 {
		t.Errorf("echo was called %d times, want once", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	if got := w.opsOf(runID); got != "m1:SUCCEEDED,m1/t0:SUCCEEDED,m2:SUCCEEDED,r/say/m2:SUCCEEDED" {
		t.Errorf("operations %s", got)
	}
	checkEngine(t, w.admin)
}

// The engine dies after a writing call was sent and before its result was recorded: the restarted
// engine does not send it again. The call is UNKNOWN and the run pauses for a person.
func TestARestartedRunDoesNotRepeatADispatchedWritingCall(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	writing := echoTool
	writing.ReadOnly = false
	w.agents = &fakeAgents{agent: reactAgent(writing)}
	sm := echoThenAnswer("never posted")
	a := w.start(w.reactEngine("engine-A", crashOnceAt(toolOpKey, true), sm, mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")
	w.crashed(a)
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "DISPATCHING" {
		t.Fatalf("the tool call is %s after the crash, want DISPATCHING", got)
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	requireUnknownToolCall(t, w, runID, convID, mock)
	checkEngine(t, w.admin)
}

// A call that the release pins as read only is not asked again today either. The reason is not the
// pin: the catalog has no entry for the capability "mcp", so capDef("mcp") is not RetrySafe, and
// mcptools.Provider.Lookup never finds evidence, so the read_only flag plays no part yet. Task 9
// changes this; its own test is TestAReadOnlyCallIsAskedAgainUnderTheSameKey (it overlaps with SP4).
func TestAReadOnlyUnknownCallPausesTheRunToday(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	if !echoTool.ReadOnly {
		t.Fatal("the test needs a read only pin")
	}
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	sm := echoThenAnswer("never posted")
	a := w.start(w.reactEngine("engine-A", crashOnceAt(toolOpKey, true), sm, mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")
	w.crashed(a)
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	requireUnknownToolCall(t, w, runID, convID, mock)
	checkEngine(t, w.admin)
}

// requireUnknownToolCall asserts the end state of a call that was sent once and whose outcome is
// unknown: no second call, UNKNOWN, a pause with the reason, no answer.
func requireUnknownToolCall(t *testing.T, w *world, runID, convID string, mock mcpWorld) {
	t.Helper()
	if n := mock.calls("echo"); n != 1 {
		t.Errorf("echo was called %d times, want the one before the crash", n)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "UNKNOWN" {
		t.Errorf("the tool call is %s, want UNKNOWN", got)
	}
	if got := w.str(`SELECT pause_reason FROM robotelos_engine_runs WHERE run_id = $1`, runID); !strings.Contains(got, "cannot safely be repeated") {
		t.Errorf("pause reason %q, want it to say the call cannot safely be repeated", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE conversation_id = $1 AND event_type = 'robotelos.message' AND event::text LIKE '%never posted%'`, convID); n != 0 {
		t.Errorf("%d answers were posted, want none", n)
	}
}

// The engine dies after the tool result is recorded and before the final model step is sent: the
// restarted engine asks the model, posts the answer once and does not call the tool again.
func TestARestartAfterTheToolResultPostsTheAnswerOnce(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	const answer = "The tool said: pong-42."
	sm := echoThenAnswer(answer)
	a := w.start(w.reactEngine("engine-A", crashOnceAt("m2", false), sm, mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")
	w.crashed(a)
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "SUCCEEDED" {
		t.Fatalf("the tool call is %s at the crash, want SUCCEEDED", got)
	}
	if n := mock.calls("echo"); n != 1 {
		t.Fatalf("echo was called %d times before the crash, want once", n)
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := mock.calls("echo"); n != 1 {
		t.Errorf("echo was called %d times, want once", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	checkEngine(t, w.admin)
}
