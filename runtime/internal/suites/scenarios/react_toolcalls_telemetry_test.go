//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

const (
	toolCallsMetric = "robotelos.react.tool.calls"
	plantedArgument = "planted-tool-argument-7"
	plantedResult   = "planted-tool-result-9"
)

// toolThenAnswer asks for one call of tool and then answers with a fixed text.
func toolThenAnswer(tool, args, answer string) *sequenceStepModel {
	return &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{
		func(engine.StepRequest) engine.StepResult {
			return engine.StepResult{Requests: []engine.ToolRequest{{CallID: "c1", Name: tool, Input: []byte(args)}}}
		},
		func(engine.StepRequest) engine.StepResult { return engine.StepResult{Text: answer} },
	}}
}

func TestAToolCallLeavesItsCounterAndNoContent(t *testing.T) {
	o := obstest.New(t)
	logs := &recordedLogs{}
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, toolThenAnswer("echo", `{"message":"`+plantedResult+plantedArgument+`"}`, capitalAnswer), logs.into, mock.withTools))

	runID, _ := w.submitReact(capitalQuestion)
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	if n := o.Count(toolCallsMetric, "robotelos.tool.kind", "mcp", "robotelos.outcome", "ok"); n != 1 {
		t.Errorf("tool calls {mcp, ok} = %d, want 1", n)
	}
	if n := o.Count(toolCallsMetric); n != 1 {
		t.Errorf("tool calls in all = %d, want 1", n)
	}
	if n := o.Count("robotelos.engine.operations", "robotelos.capability", "mcp", "robotelos.state", "succeeded"); n != 1 {
		t.Errorf("operations {mcp, succeeded} = %d, want 1", n)
	}
	// The tool span is the child of the operation span of the call, which is a child of a claim's span.
	w.eventually("the tool span to be under the operation span under the span of a claim", func() bool {
		claims := map[string]bool{}
		for _, s := range o.SpansNamed("robotelos.run.process") {
			claims[s.SpanContext().SpanID().String()] = true
		}
		operations := o.SpansNamed("robotelos.operation mcp")
		tools := o.SpansNamed("execute_tool")
		return len(operations) == 1 && len(tools) == 1 &&
			claims[operations[0].Parent().SpanID().String()] &&
			tools[0].Parent().SpanID() == operations[0].SpanContext().SpanID()
	})
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("unbounded metric attributes: %v", bad)
	}
	if leaks := o.Leaks(plantedArgument, plantedResult, capitalQuestion, capitalAnswer); len(leaks) != 0 {
		t.Errorf("content in the telemetry: %v", leaks)
	}
	if all := logs.text(); strings.Contains(all, plantedArgument) || strings.Contains(all, plantedResult) {
		t.Errorf("tool content was logged:\n%s", all)
	}
}

func TestAToolThatAnswersWithAnErrorIsCountedAsAnErrorResult(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	fail := react.Tool{ServerID: mcpServerID, ServerVersionID: "v1", Server: "mock", Name: "fail", ToolVersionID: "t2", TimeoutMS: 5000, NeedsApproval: &noApproval, InputSchema: anyObjectSchema}
	w.agents = &fakeAgents{agent: reactAgent(fail)}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, toolThenAnswer("fail", `{}`, capitalAnswer), mock.withTools))

	runID, _ := w.submitReact(capitalQuestion)
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	if n := o.Count(toolCallsMetric, "robotelos.tool.kind", "mcp", "robotelos.outcome", "error_result"); n != 1 {
		t.Errorf("tool calls {mcp, error_result} = %d, want 1", n)
	}
	if n := o.Count(toolCallsMetric, "robotelos.outcome", "ok"); n != 0 {
		t.Errorf("tool calls {ok} = %d, want 0", n)
	}
	if leaks := o.Leaks("failed on purpose"); len(leaks) != 0 {
		t.Errorf("result text in the telemetry: %v", leaks)
	}
}
