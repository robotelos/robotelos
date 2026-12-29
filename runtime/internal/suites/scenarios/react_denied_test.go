//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

const refusedText = "this tool is not available"

// requireRefusedCall checks the stored call m1/t0 and the answer the model was given for it.
func requireRefusedCall(t *testing.T, w *world, runID string, sm *sequenceStepModel) {
	t.Helper()
	if got := w.str(`SELECT state || '|' || attempt || '|' || error FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "FAILED|0|not_linked" {
		t.Errorf("the call is %q, want FAILED|0|not_linked", got)
	}
	var stored steps.ToolOutput
	if err := json.Unmarshal([]byte(w.str(`SELECT result::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey)), &stored); err != nil || !stored.IsError || stored.Text != refusedText {
		t.Errorf("stored result %+v, %v", stored, err)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2 AND result_digest LIKE 'sha256:%'`, runID, toolOpKey); got != 1 {
		t.Errorf("the refusal has no result digest")
	}
	reqs := sm.Requests()
	if len(reqs) < 2 {
		t.Fatalf("%d model steps, want 2", len(reqs))
	}
	got := reqs[1].ToolResults
	if len(got) != 1 || !got[0].IsError || !got[0].Refused || got[0].Text != refusedText || got[0].Name != "delete_all" || got[0].CallID != "c1" {
		t.Errorf("tool results of the second step: %+v", got)
	}
}

func TestAToolThatIsNotInTheReleaseIsNeverSentAndTheModelIsTold(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	const answer = "That tool is not available."
	sm := toolThenAnswer("delete_all", `{"x":1}`, answer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, convID := w.submitReact("Delete everything.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	requireRefusedCall(t, w, runID, sm)
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("the mock was called %d times, want never", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	if n := o.Count(toolCallsMetric, "robotelos.tool.kind", "mcp", "robotelos.outcome", "denied", "robotelos.reason", "not_linked"); n != 1 {
		t.Errorf("tool calls {mcp, denied, not_linked} = %d, want 1", n)
	}
	if n := o.Count(toolCallsMetric); n != 1 {
		t.Errorf("tool calls in all = %d, want 1", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("unbounded metric attributes: %v", bad)
	}
	if leaks := o.Leaks("delete_all", "Delete everything.", answer); len(leaks) != 0 {
		t.Errorf("content in the telemetry: %v", leaks)
	}
	checkEngine(t, w.admin)
}

// The engine dies after the refusal was committed and before the next step: the restarted engine
// does not record or count it again.
func TestARestartAfterARefusedCallDoesNotCountTwice(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	const answer = "That tool is not available."
	sm := toolThenAnswer("delete_all", `{"x":1}`, answer)
	a := w.start(w.reactEngine("engine-A", crashOnceAt(toolOpKey, false), sm, mock.withTools))

	runID, convID := w.submitReact("Delete everything.")
	w.crashed(a)
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "FAILED" {
		t.Fatalf("the call is %s after the crash, want FAILED", got)
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	requireRefusedCall(t, w, runID, sm)
	if n := o.Count(toolCallsMetric, "robotelos.outcome", "denied"); n != 1 {
		t.Errorf("denied = %d over both engines, want 1", n)
	}
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("the mock was called %d times, want never", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	checkEngine(t, w.admin)
}

// echoWithSchema is the echo tool of the release with an input schema, so the engine can check
// the arguments before it sends them.
func echoWithSchema() react.Tool {
	tool := echoTool
	tool.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["message"],"properties":{"message":{"type":"string","maxLength":100}}}`)
	return tool
}

// requireSettledCall checks that m1/t0 was settled without being sent, with the given error, and
// returns the text the model was given for it at its second step.
func requireSettledCall(t *testing.T, w *world, runID string, sm *sequenceStepModel, wantError string) string {
	t.Helper()
	if got := w.str(`SELECT state || '|' || attempt || '|' || error FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "FAILED|0|"+wantError {
		t.Errorf("the call is %q, want FAILED|0|%s", got, wantError)
	}
	reqs := sm.Requests()
	if len(reqs) < 2 {
		t.Fatalf("%d model steps, want 2", len(reqs))
	}
	got := reqs[1].ToolResults
	if len(got) != 1 || !got[0].IsError || !got[0].Refused || got[0].CallID != "c1" || got[0].Name != "echo" {
		t.Fatalf("tool results of the second step: %+v", got)
	}
	var stored steps.ToolOutput
	if err := json.Unmarshal([]byte(w.str(`SELECT result::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey)), &stored); err != nil || !stored.IsError || stored.Text != got[0].Text {
		t.Errorf("stored result %+v (%v) differs from what the model was given: %q", stored, err, got[0].Text)
	}
	return got[0].Text
}

func requireDeniedOnce(t *testing.T, o *obstest.Observer, reason string) {
	t.Helper()
	if n := o.Count(toolCallsMetric, "robotelos.tool.kind", "mcp", "robotelos.outcome", "denied", "robotelos.reason", reason); n != 1 {
		t.Errorf("tool calls {mcp, denied, %s} = %d, want 1", reason, n)
	}
	if n := o.Count(toolCallsMetric); n != 1 {
		t.Errorf("tool calls in all = %d, want 1", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("unbounded metric attributes: %v", bad)
	}
}

// Arguments that are an object but break the schema of the tool are sent: the engine has no JSON Schema
// validator, the MCP server judges them (owner decision 2026-12-17).
func TestArgumentsThatBreakTheSchemaButAreAnObjectAreSent(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoWithSchema())}
	const answer = "The server decided."
	sm := toolThenAnswer("echo", `{"message":{"x":"`+plantedArgument+`"},"extra":1}`, answer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, convID := w.submitReact("Say hello.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "SUCCEEDED" {
		t.Errorf("the call is %q, want SUCCEEDED: it was sent", got)
	}
	if n := mock.calls("echo"); n != 1 {
		t.Errorf("the mock was called %d times, want once", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	checkEngine(t, w.admin)
}

func TestArgumentsThatAreNoObjectAreRefusedWithoutTheirValue(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoWithSchema())}
	const answer = "I could not call it."
	sm := toolThenAnswer("echo", `["`+plantedArgument+`"]`, answer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, convID := w.submitReact("Say hello.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	text := requireSettledCall(t, w, runID, sm, "invalid_arguments")
	if !strings.Contains(text, "not a JSON object") || strings.Contains(text, plantedArgument) {
		t.Errorf("the model was told %q: want the rule that was broken, never the value", text)
	}
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("the mock was called %d times, want never", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	requireDeniedOnce(t, o, "invalid_arguments")
	if leaks := o.Leaks(plantedArgument, "Say hello.", answer); len(leaks) != 0 {
		t.Errorf("content in the telemetry: %v", leaks)
	}
	checkEngine(t, w.admin)
}

func TestAnAccountThatMayNotUseMcpIsRefused(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	w.policy.Deny("mcp")
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoWithSchema())}
	const answer = "I may not use tools."
	sm := toolThenAnswer("echo", `{"message":"hi"}`, answer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, convID := w.submitReact("Say hello.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	text := requireSettledCall(t, w, runID, sm, "not_allowed")
	if text != "this tool may not be used by this account" {
		t.Errorf("the model was told %q", text)
	}
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("the mock was called %d times, want never", n)
	}
	account := w.str(`SELECT account_id FROM robotelos_engine_runs WHERE run_id = $1`, runID)
	if got := strings.Join(w.policy.Asked, ","); !strings.Contains(got, account+":mcp") {
		t.Errorf("the policy was asked %q, want %s:mcp", got, account)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	requireDeniedOnce(t, o, "not_allowed")
	checkEngine(t, w.admin)
}

// An account that may not use the tool is told so, even when the arguments are wrong as well.
func TestNotAllowedComesBeforeInvalidArguments(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	w.policy.Deny("mcp")
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoWithSchema())}
	sm := toolThenAnswer("echo", `{"nope":1}`, "done")
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, _ := w.submitReact("Say hello.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	requireSettledCall(t, w, runID, sm, "not_allowed")
	requireDeniedOnce(t, o, "not_allowed")
	checkEngine(t, w.admin)
}

// The engine dies around the refusal: the restarted engine may ask the policy again (it only reads), but the refused
// call is stored and counted once.
func TestARestartAfterANotAllowedCallDoesNotCountTwice(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	w.policy.Deny("mcp")
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoWithSchema())}
	sm := toolThenAnswer("echo", `{"message":"hi"}`, "done")
	a := w.start(w.reactEngine("engine-A", crashOnceAt(toolOpKey, false), sm, mock.withTools))

	runID, _ := w.submitReact("Say hello.")
	w.crashed(a)
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	requireSettledCall(t, w, runID, sm, "not_allowed")
	requireDeniedOnce(t, o, "not_allowed")
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("the mock was called %d times, want never", n)
	}
	checkEngine(t, w.admin)
}

// A schema release admission refuses (a recursive $ref here) is no fault of the model: the run stops and nothing is sent.
func TestASchemaThatAdmissionRefusesStopsTheRunAndSendsNothing(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	tool := echoTool
	tool.InputSchema = json.RawMessage(`{"type":"object","properties":{"self":{"$ref":"#"}}}`)
	w.agents = &fakeAgents{agent: reactAgent(tool)}
	sm := toolThenAnswer("echo", `{"message":"hi"}`, "done")
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, _ := w.submitReact("Say hello.")
	w.eventually("the run to stop", func() bool { return w.runStatus(runID) != "RUNNING" && w.runStatus(runID) != "PENDING" })
	w.claimGivenBack(runID)

	if got := w.runStatus(runID); got == "COMPLETED" {
		t.Errorf("the run is %s, want it stopped", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); n != 0 {
		t.Errorf("%d rows for the call, want none", n)
	}
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("the mock was called %d times, want never", n)
	}
	checkEngine(t, w.admin)
}
