//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// reactRevision is the effective revision the react releases of these tests are pinned with.
const reactRevision = "sha256:0000000000000000000000000000000000000000000000000000000000000abc"

// A conversation pinned without an effective revision (an old pin) cannot reach an MCP server: the call is settled
// as no_revision without being sent, the model is told, and the run goes on to its answer (ADR 0049).
func TestAnMCPCallOfAPinWithoutARevisionIsRefusedAndTheRunContinues(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	agent := reactAgent(echoTool)
	agent.EffectiveRevision = ""
	w.agents = &fakeAgents{agent: agent}
	const answer = "I cannot reach that tool."
	sm := toolThenAnswer("echo", `{"message":"hi"}`, answer)
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, convID := w.submitReact("Echo hi.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	if got := w.str(`SELECT state || '|' || attempt || '|' || error FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "FAILED|0|no_revision" {
		t.Errorf("the call is %q, want FAILED|0|no_revision", got)
	}
	var stored steps.ToolOutput
	if err := json.Unmarshal([]byte(w.str(`SELECT result::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey)), &stored); err != nil || !stored.IsError || stored.Text == "" {
		t.Errorf("stored result %+v, %v", stored, err)
	}
	if strings.Contains(stored.Text, "http") || strings.Contains(stored.Text, "/mcp") || strings.Contains(stored.Text, "secret") {
		t.Errorf("the refusal names a URL or a secret: %q", stored.Text)
	}
	if n := mock.calls("echo"); n != 0 {
		t.Errorf("the mock was called %d times, want never", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	checkEngine(t, w.admin)
}

// Chat does not need a revision: a pin without one answers a question that calls no tool.
func TestAPinWithoutARevisionStillChats(t *testing.T) {
	w := newWorld(t)
	agent := reactAgent(echoTool)
	agent.EffectiveRevision = ""
	w.agents = &fakeAgents{agent: agent}
	const answer = "Paris."
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{
		func(engine.StepRequest) engine.StepResult { return engine.StepResult{Text: answer} },
	}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, convID := w.submitReact("What is the capital of France?")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
}
