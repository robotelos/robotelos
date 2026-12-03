//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/obs/obstest"
	"github.com/robotelos/robotelos/runtime/internal/steps"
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
