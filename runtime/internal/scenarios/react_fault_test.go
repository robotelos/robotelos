//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
	"github.com/robotelos/robotelos/runtime/internal/obs/obstest"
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

// Engine A is held inside a tool call while its claim runs out (the lease is 300 ms and nothing
// renews it). Engine B takes the run over, finds the call DISPATCHING, and pauses the run without
// calling again. Then A's late result arrives.
func TestATakeoverDuringAToolCallDoesNotRepeatTheCall(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers

	// The server counts a call first, then signals that it is inside and waits for the release.
	server := mcpmock.NewServer()
	var mu sync.Mutex
	var seen int
	inside := make(chan struct{})
	release := make(chan struct{})
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && params.Name == "echo" {
				mu.Lock()
				seen++
				first := seen == 1
				mu.Unlock()
				if first {
					close(inside)
					select {
					case <-release:
					case <-ctx.Done():
					}
				}
			}
			return next(ctx, method, req)
		}
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	calls := func(tool string) int {
		if tool != "echo" {
			return 0
		}
		mu.Lock()
		defer mu.Unlock()
		return seen
	}
	mock := w.mcpMockServing(mux, calls)
	// Registered after the server's close, so it runs before it: the close waits for open requests.
	var once sync.Once
	letGo := func() { once.Do(func() { close(release) }) }
	t.Cleanup(letGo)

	writing := echoTool
	writing.ReadOnly = false
	w.agents = &fakeAgents{agent: reactAgent(writing)}
	sm := echoThenAnswer("never posted")

	ctxA, cancelA := context.WithCancel(w.ctx)
	doneA := make(chan error, 1)
	engineA := w.reactEngine("engine-A", engine.Hooks{}, sm, mock.withTools)
	go func() { doneA <- engineA.Run(ctxA) }()
	t.Cleanup(func() {
		cancelA()
		if err := <-doneA; err != nil {
			t.Logf("engine A ended with %v", err)
		}
	})

	runID, convID := w.submitReact("Echo pong-42.")
	select {
	case <-inside:
	case <-time.After(20 * time.Second):
		t.Fatal("engine A never reached the tool call")
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "DISPATCHING" {
		t.Fatalf("the tool call is %s while A is inside it, want DISPATCHING", got)
	}

	w.eventually("the claim of engine A to expire", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE run_id = $1 AND owner = 'engine-A' AND lease_until < now()`, runID) == 1
	})
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

	w.eventually("the run to pause under engine B", func() bool { return w.runStatus(runID) == "PAUSED" })
	if n := mock.calls("echo"); n != 1 {
		t.Errorf("echo was called %d times after the takeover, want the one of engine A", n)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "UNKNOWN" {
		t.Errorf("the tool call is %s after the takeover, want UNKNOWN", got)
	}
	if got := w.str(`SELECT pause_reason FROM robotelos_engine_runs WHERE run_id = $1`, runID); !strings.Contains(got, "cannot safely be repeated") {
		t.Errorf("pause reason %q, want it to say the call cannot safely be repeated", got)
	}

	// A's result arrives well inside the 5 s call limit of the tool.
	letGo()
	w.eventually("the late result of engine A to be recorded", func() bool {
		return w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey) == "SUCCEEDED"
	})
	// KNOWN GAP, pinned as today's behaviour: recording a result whatever the epoch is the design (recordTx
	// asks only for attempt 1 and state DISPATCHING or UNKNOWN; see stalestate_integration_test.go), so the
	// late result of a taken-over engine turns UNKNOWN into SUCCEEDED. The gap is that the result which settles
	// the UNKNOWN does not resume the PAUSED run (only the abandon branch does), and that the one call is
	// counted twice. Recorded in REACT-STRATEGY-TASKS.md under task 5 (pointer under task 9).
	if got := w.runStatus(runID); got != "PAUSED" {
		t.Errorf("the run is %s after the late result, want PAUSED", got)
	}
	if n := mock.calls("echo"); n != 1 {
		t.Errorf("echo was called %d times in the end, want once", n)
	}
	if n := w.messagesWith(convID, "never posted"); n != 0 {
		t.Errorf("%d answers were posted, want none", n)
	}
	// The one call is counted twice: unknown by engine B, ok by engine A (the known double count).
	if n := o.Count(toolCallsMetric, "robotelos.tool.kind", "mcp", "robotelos.outcome", "unknown"); n != 1 {
		t.Errorf("tool calls {mcp, unknown} = %d, want 1", n)
	}
	if n := o.Count(toolCallsMetric, "robotelos.tool.kind", "mcp", "robotelos.outcome", "ok"); n != 1 {
		t.Errorf("tool calls {mcp, ok} = %d, want 1", n)
	}
	checkEngine(t, w.admin)
}
