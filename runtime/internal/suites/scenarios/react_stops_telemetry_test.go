//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

const stopsMetric = "robotelos.react.stops"

// stopsOf counts robotelos.react.stops for one reason.
func stopsOf(o *obstest.Observer, reason string) int64 {
	return o.Count(stopsMetric, "robotelos.reason", reason)
}

func TestAForcedFinalAnswerIsCountedOnce(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho, asksEcho, says(budgetAnswer)}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	if n := stopsOf(o, "final_forced"); n != 1 {
		t.Errorf("stops {final_forced} = %d, want 1", n)
	}
	if n := o.Count(stopsMetric); n != 1 {
		t.Errorf("stops in all = %d, want 1", n)
	}
	if n := stopsOf(o, "max_steps"); n != 0 {
		t.Errorf("stops {max_steps} = %d, want 0", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("unbounded metric attributes: %v", bad)
	}
	if leaks := o.Leaks(budgetAnswer, "Echo pong-42."); len(leaks) != 0 {
		t.Errorf("content in the telemetry: %v", leaks)
	}
}

func TestStoppingAtTheStepLimitIsCountedOnce(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")
	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)

	if n := stopsOf(o, "max_steps"); n != 1 {
		t.Errorf("stops {max_steps} = %d, want 1", n)
	}
	if n := stopsOf(o, "final_forced"); n != 0 {
		t.Errorf("stops {final_forced} = %d, want 0", n)
	}
	if n := o.Count("robotelos.engine.pause_reports", "robotelos.reason", "internal"); n != 1 {
		t.Errorf("pause reports {internal} = %d, want 1", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("unbounded metric attributes: %v", bad)
	}
}

func TestARunThatAnswersBeforeTheLimitCountsNoStop(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(5, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho, says(budgetAnswer)}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	if _, ok := o.Metric(stopsMetric); ok {
		t.Errorf("a run that answered before the limit recorded %s: %d", stopsMetric, o.Count(stopsMetric))
	}
}

// Resuming a run after a max_steps pause pauses it again: the operator cannot raise the limit in
// the middle of a run, and every stop counts. The report is made once.
func TestAResumedMaxStepsRunCountsTheStopAgain(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")
	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)
	if n := stopsOf(o, "max_steps"); n != 1 {
		t.Fatalf("stops {max_steps} = %d after the first pause, want 1", n)
	}

	// No command resumes a paused run yet: the row is set back as a resume would.
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET status = 'RUNNING', pause_reason = '', wake_at = now() WHERE run_id = $1`, runID); err != nil {
		t.Fatal(err)
	}
	w.eventually("the stop to be counted again", func() bool { return stopsOf(o, "max_steps") == 2 })
	w.eventually("the run to pause again", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)

	if n := stopsOf(o, "max_steps"); n != 2 {
		t.Errorf("stops {max_steps} = %d, want 2", n)
	}
	if n := o.Count("robotelos.engine.pause_reports", "robotelos.reason", "internal"); n != 1 {
		t.Errorf("pause reports {internal} = %d, want 1", n)
	}
}

// A crash after the answer was sent comes before the commit that completes the run, so the
// restarted engine counts the stop and the crashed one did not: one in all.
func TestACrashBeforeTheForcedAnswerIsRecordedCountsTheStopOnce(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(2, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{asksEcho, asksEcho, says(budgetAnswer)}}
	a := w.start(w.reactEngine("engine-A", crashOnceAt("r/say/m3", true), sm, mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")
	w.crashed(a)
	if n := stopsOf(o, "final_forced"); n != 0 {
		t.Errorf("stops {final_forced} = %d after the crash, want 0", n)
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	if n := stopsOf(o, "final_forced"); n != 1 {
		t.Errorf("stops {final_forced} = %d over both engines, want 1", n)
	}
}
