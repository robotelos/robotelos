//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/goalagent"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// recordedLogs keeps every record an engine logs.
type recordedLogs struct {
	mu      sync.Mutex
	records []slog.Record
}

func (*recordedLogs) Enabled(context.Context, slog.Level) bool { return true }
func (l *recordedLogs) WithAttrs([]slog.Attr) slog.Handler     { return l }
func (l *recordedLogs) WithGroup(string) slog.Handler          { return l }
func (l *recordedLogs) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, r.Clone())
	return nil
}

func (l *recordedLogs) into(c *engine.Config) { c.Logger = slog.New(l) }

// decisions lists "op|outcome|reason" of the react decisions logged for a run, in order.
func (l *recordedLogs) decisions(runID string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.records {
		if r.Message != "react decision" || r.Level != slog.LevelInfo {
			continue
		}
		kv := map[string]string{}
		r.Attrs(func(a slog.Attr) bool { kv[a.Key] = a.Value.String(); return true })
		if kv["run"] == runID {
			out = append(out, kv["op"]+"|"+kv["outcome"]+"|"+kv["reason"])
		}
	}
	return out
}

// text is everything that was logged, messages and attributes.
func (l *recordedLogs) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var b strings.Builder
	for _, r := range l.records {
		b.WriteString(r.Message)
		r.Attrs(func(a slog.Attr) bool { b.WriteString(" " + a.String()); return true })
		b.WriteString("\n")
	}
	return b.String()
}

// reactSteps reads robotelos.react.steps as outcome -> "count/sum".
func reactSteps(t *testing.T, o *obstest.Observer) map[string]string {
	t.Helper()
	out := map[string]string{}
	m, ok := o.Metric("robotelos.react.steps")
	if !ok {
		return out
	}
	h, ok := m.Data.(metricdata.Histogram[int64])
	if !ok {
		t.Fatalf("robotelos.react.steps is a %T, want an integer histogram", m.Data)
	}
	if m.Unit != "{step}" {
		t.Errorf("unit %q, want {step}", m.Unit)
	}
	for _, p := range h.DataPoints {
		v, _ := p.Attributes.Value("robotelos.outcome")
		out[v.String()] = fmt.Sprintf("%d/%d", p.Count, p.Sum)
		if len(p.Bounds) == 0 || p.Bounds[0] != 0 || p.Bounds[len(p.Bounds)-1] != 50 || !slices.Contains(p.Bounds, 3) {
			t.Errorf("bounds %v are not suited to small step counts", p.Bounds)
		}
	}
	return out
}

func requireSteps(t *testing.T, o *obstest.Observer, want map[string]string) {
	t.Helper()
	if got := reactSteps(t, o); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("robotelos.react.steps outcome -> count/sum = %v, want %v", got, want)
	}
}

// claimGivenBack waits until no engine holds the run, so everything of the last pass was recorded.
func (w *world) claimGivenBack(runID string) {
	w.t.Helper()
	w.eventually("the claim to be given back", func() bool {
		return w.str(`SELECT owner FROM robotelos_engine_runs WHERE run_id = $1`, runID) == ""
	})
}

const capitalQuestion = "What is the capital of France?"

func TestAReactRunCountsItsStepsAndLeaksNoText(t *testing.T) {
	o := obstest.New(t)
	logs := &recordedLogs{}
	w := newWorld(t)
	w.telemetry = o.Providers
	w.agents = &fakeAgents{agent: reactAgent()}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, answering(capitalAnswer), logs.into))

	runID, _ := w.submitReact(capitalQuestion)
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	w.claimGivenBack(runID)

	requireSteps(t, o, map[string]string{"completed": "1/1"})
	if n := o.Count("robotelos.engine.runs", "robotelos.outcome", "completed"); n != 1 {
		t.Errorf("one run completed: %d", n)
	}
	want := []string{"m1|model_step|", "r/say/m1|answer|", "|completed|"}
	if got := logs.decisions(runID); !slices.Equal(got, want) {
		t.Errorf("decisions %q, want %q", got, want)
	}
	w.eventually("the operation spans to be under the spans of the claims", func() bool {
		claims := map[string]bool{}
		for _, s := range o.SpansNamed("robotelos.run.process") {
			claims[s.SpanContext().SpanID().String()] = true
		}
		for _, capability := range []string{steps.CapModelStep, steps.CapSay} {
			spans := o.SpansNamed("robotelos.operation " + capability)
			if len(spans) != 1 || !claims[spans[0].Parent().SpanID().String()] {
				return false
			}
		}
		return true
	})

	// A run that stops: the model keeps asking for a tool of no release. One record for the
	// stop, although it takes several passes.
	sm := &ScriptedStepModel{answer: engine.StepResult{Requests: []engine.ToolRequest{{CallID: "c1", Name: "add", Input: []byte(`{"secret":"planted-argument"}`)}}}}
	stopped := &recordedLogs{}
	o2 := obstest.New(t)
	w2 := newWorld(t)
	w2.telemetry = o2.Providers
	w2.agents = &fakeAgents{agent: reactAgent()}
	w2.start(w2.reactEngine("engine-1", engine.Hooks{}, sm, stopped.into))
	run2, _ := w2.submitReact(capitalQuestion)
	w2.eventually("the run to pause", func() bool { return w2.runStatus(run2) == "PAUSED" })
	w2.claimGivenBack(run2)

	// The tool is in no release here: each call is refused without being sent, and the run pauses at the step limit.
	want = nil
	for k := 1; k <= 10; k++ {
		want = append(want, fmt.Sprintf("m%d|model_step|", k), fmt.Sprintf("m%d/t0|tool_refused|not_linked", k))
	}
	want = append(want, "m11|model_step|", "m11/t0|tool_refused|no_tools_in_final_step", "r/stop/internal|stop|max_steps")
	if got := stopped.decisions(run2); !slices.Equal(got, want) {
		t.Errorf("decisions of a stop %q, want %q", got, want)
	}
	for name, seen := range map[string]*obstest.Observer{"answered": o, "stopped": o2} {
		if bad := seen.UnboundedMetricAttributes(); len(bad) != 0 {
			t.Errorf("%s: unbounded metric attributes: %v", name, bad)
		}
		if leaks := seen.Leaks(capitalQuestion, capitalAnswer, "planted-argument"); len(leaks) != 0 {
			t.Errorf("%s: content in the telemetry: %v", name, leaks)
		}
	}
	all := logs.text() + stopped.text()
	for _, content := range []string{capitalQuestion, capitalAnswer, "planted-argument"} {
		if strings.Contains(all, content) {
			t.Errorf("%q was logged:\n%s", content, all)
		}
	}
}

func TestAReactRunThatPausesRecordsItsStepsOnceAsPaused(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	sm.fail = 3
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm))

	runID, _ := w.submitReact(capitalQuestion)
	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)

	// One model.step Operation, however often it was tried.
	requireSteps(t, o, map[string]string{"paused": "1/1"})
}

func TestAnAbandonedReactRunRecordsItsStepsOnceAsCancelled(t *testing.T) {
	o := obstest.New(t)
	w := newWorld(t)
	w.telemetry = o.Providers
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	a := w.start(w.reactEngine("engine-A", crashAt("m1", false), sm))

	runID, convID := w.submitReact(capitalQuestion)
	w.crashed(a)
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{
		AccountID: alice.Account, ConversationID: convID, TriggerEventID: convID + "/2", Reason: "Forget it", RunID: runID, By: alice.ID,
	}); err != nil {
		t.Fatal(err)
	}
	w.start(w.reactEngine("engine-B", engine.Hooks{}, sm))
	w.eventually("the run to be cancelled", func() bool { return w.runStatus(runID) == "CANCELLED" })
	w.claimGivenBack(runID)

	// The cancelled step counts: the histogram counts the steps that were created.
	requireSteps(t, o, map[string]string{"cancelled": "1/1"})
}

func TestAbandoningAGoalRunRecordsNoReactSteps(t *testing.T) {
	o := obstest.New(t)
	w := cancelWorld(t, ReserveAnswer)
	w.telemetry = o.Providers
	a := w.start(w.engine("engine-A", crashAt("c/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)
	c.send("Forget it")
	w.eventually("the wish to stop to be recorded", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ABANDON'`) == 1
	})
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to be counted as cancelled", func() bool {
		return o.Count("robotelos.engine.runs", "robotelos.outcome", "cancelled") == 1
	})

	requireSteps(t, o, map[string]string{})
	// The capability mcp exists only on the react path: a goal run cannot inflate the tool counter.
	if _, ok := o.Metric("robotelos.react.tool.calls"); ok {
		t.Error("a goal run recorded robotelos.react.tool.calls")
	}
	if _, ok := o.Metric("robotelos.react.stops"); ok {
		t.Error("a goal run recorded robotelos.react.stops")
	}
}

// A paused run that goes on and stops for the same reason makes no new report: the new decision is
// still logged once, and the histogram records the cumulative count again.
func TestAReactRunResumedIntoTheSameStopIsLoggedAndRecordedAgain(t *testing.T) {
	o := obstest.New(t)
	logs := &recordedLogs{}
	w := newWorld(t)
	w.telemetry = o.Providers
	w.agents = &fakeAgents{agent: reactAgent()}
	sm := answering(capitalAnswer)
	sm.fail = 3
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, logs.into))

	runID, _ := w.submitReact(capitalQuestion)
	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)
	stop := "r/stop/internal|stop|model_step_failed"
	if got, want := logs.decisions(runID), []string{"m1|model_step|", stop}; !slices.Equal(got, want) {
		t.Errorf("decisions %q, want %q", got, want)
	}

	// No command resumes a paused run yet: the row is set back as a resume would.
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET status = 'RUNNING', pause_reason = '', wake_at = now() WHERE run_id = $1`, runID); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to pause again", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)

	if got, want := logs.decisions(runID), []string{"m1|model_step|", stop, stop}; !slices.Equal(got, want) {
		t.Errorf("decisions %q, want %q", got, want)
	}
	requireSteps(t, o, map[string]string{"paused": "2/2"})
}

// failingSay fails every send of conversation.say without a refusal and posts nothing; Lookup is
// the real one, so it finds no evidence.
type failingSay struct{ goalagent.Sayer }

func (failingSay) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	return nil, errors.New("scripted say: connection lost")
}

// A say whose outcome nobody knows stops the run while it is reconciled: that decision is logged
// once too.
func TestAReactRunWhoseAnswerIsUncertainLogsTheStopOnce(t *testing.T) {
	o := obstest.New(t)
	logs := &recordedLogs{}
	w := newWorld(t)
	w.telemetry = o.Providers
	w.agents = &fakeAgents{agent: reactAgent()}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, answering(capitalAnswer), logs.into, func(c *engine.Config) {
		c.Providers[steps.CapSay] = failingSay{goalagent.Sayer{Conversations: w.conv}}
	}))

	runID, convID := w.submitReact(capitalQuestion)
	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	w.claimGivenBack(runID)

	reason := "the outcome of r/say/m1 is unknown and it cannot safely be repeated"
	if got := w.str(`SELECT pause_reason FROM robotelos_engine_runs WHERE run_id = $1`, runID); got != reason {
		t.Errorf("pause reason %q, want %q", got, reason)
	}
	if n := w.messagesWith(convID, capitalAnswer); n != 0 {
		t.Errorf("the answer was posted %d times, want never", n)
	}
	requireSteps(t, o, map[string]string{"paused": "1/1"})
	want := []string{"m1|model_step|", "r/say/m1|answer|", "r/stop/uncertain|stop|unknown_outcome"}
	if got := logs.decisions(runID); !slices.Equal(got, want) {
		t.Errorf("decisions %q, want %q", got, want)
	}
	if leaks := o.Leaks(capitalQuestion, capitalAnswer); len(leaks) != 0 {
		t.Errorf("content in the telemetry: %v", leaks)
	}
	if all := logs.text(); strings.Contains(all, capitalQuestion) || strings.Contains(all, capitalAnswer) {
		t.Errorf("content was logged:\n%s", all)
	}
}

// composed builds the engine as the processes do, with the given react parts.
func (w *world) composed(sm engine.StepModel, agents engine.AgentAdmitter) *engine.Engine {
	w.t.Helper()
	b, err := compose.Engine(compose.EngineConfig{
		DB: pgtest.OpenDB(w.t, w.sch.Engine, 8), Owner: "engine-1", Lease: 300 * time.Millisecond, Poll: 25 * time.Millisecond, AbandonPoll: 25 * time.Millisecond,
		Conversations: w.conv, Models: w.modelSet(), Catalog: w.catalog, Policy: w.policy,
		StepModel: sm, Agents: agents,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return b.Engine
}

func TestAReactRunIsCarriedByTheComposedEngine(t *testing.T) {
	w := newWorld(t)
	w.start(w.composed(answering(capitalAnswer), &fakeAgents{agent: reactAgent()}))

	runID, convID := w.submitReact(capitalQuestion)

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := w.messagesWith(convID, capitalAnswer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
}

func TestAReactRunOfAComposedEngineThatLacksAPartSendsNothing(t *testing.T) {
	for name, build := range map[string]func(w *world, sm *ScriptedStepModel) *engine.Engine{
		"no step model": func(w *world, _ *ScriptedStepModel) *engine.Engine {
			return w.composed(nil, &fakeAgents{agent: reactAgent()})
		},
		"no admitter": func(w *world, sm *ScriptedStepModel) *engine.Engine { return w.composed(sm, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			sm := answering(capitalAnswer)
			w.start(build(w, sm))

			runID, convID := w.submitReact(capitalQuestion)
			w.requireStoppedSilently(runID, convID, sm)
		})
	}
}
