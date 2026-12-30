//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

func attrOf(s sdktrace.ReadOnlySpan, k attribute.Key) (string, bool) {
	for _, kv := range s.Attributes() {
		if kv.Key == k {
			return kv.Value.String(), true
		}
	}
	return "", false
}

func hasEvent(s sdktrace.ReadOnlySpan, name string) bool {
	for _, e := range s.Events() {
		if e.Name == name {
			return true
		}
	}
	return false
}

// A run that reaches its goal leaves a trace and numbers that say what happened, and nothing that a
// person said: the catalog's capability ids are the only free-looking values on a metric.
func TestARunLeavesSpansAndMetricsAndNoContent(t *testing.T) {
	o := obstest.New(t)
	w := plannerWorld(t, ReserveAnswer)
	w.telemetry = o.Providers
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.requireAchieved(w.ask("Book a table for two at 19:00", "Done:"))

	if n := o.Count("robotelos.engine.runs", "robotelos.outcome", "completed"); n != 1 {
		t.Errorf("one run completed: %d", n)
	}
	if n := o.Count("robotelos.engine.operations", "robotelos.capability", "restaurant.reserve", "robotelos.state", "succeeded"); n != 1 {
		t.Errorf("the reservation operation succeeded once: %d", n)
	}
	if n := o.Count("robotelos.engine.operations", "robotelos.capability", "planner", "robotelos.state", "succeeded"); n != 1 {
		t.Errorf("the model call is an operation too: %d", n)
	}
	if _, ok := o.Metric("robotelos.engine.run.duration"); !ok {
		t.Error("the duration of a run is measured")
	}
	if n := o.Count("robotelos.engine.operations.unknown"); n != 0 {
		t.Errorf("nothing was unknown: %d", n)
	}

	// The span of the last claim ends when the engine has let go of the run, a moment after the row says so.
	w.eventually("the span of a claim to end", func() bool { return len(o.SpansNamed("robotelos.run.process")) > 0 })
	proc := o.SpansNamed("robotelos.run.process")
	if id, ok := attrOf(proc[0], obs.KeyRunID); !ok || !strings.HasPrefix(id, "run_") {
		t.Errorf("the span names the run: %q", id)
	}
	if _, ok := attrOf(proc[0], obs.KeyConversationID); !ok {
		t.Error("and the conversation: ids belong on spans")
	}
	var adopted, achieved bool
	for _, s := range proc {
		adopted = adopted || hasEvent(s, "robotelos.plan.adopted")
		achieved = achieved || hasEvent(s, "robotelos.goal.achieved")
	}
	if !adopted || !achieved {
		t.Errorf("the decisions are events of the span: plan adopted %v, goal achieved %v", adopted, achieved)
	}
	ops := o.SpansNamed("robotelos.operation restaurant.reserve")
	if len(ops) != 1 {
		t.Fatalf("the call to the provider is a span: %d", len(ops))
	}
	if key, _ := attrOf(ops[0], obs.KeyOperationKey); !strings.HasPrefix(key, "c/") {
		t.Errorf("the operation key is on the span: %q", key)
	}
	if ops[0].SpanKind() != trace.SpanKindClient {
		t.Errorf("a call to a provider is a client span: %v", ops[0].SpanKind())
	}

	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("an attribute of a metric is not on the list: %v", bad)
	}
	if leaks := o.Leaks("Book a table", "19:00", "table for two", "Reserve a table for two"); len(leaks) != 0 {
		t.Errorf("what a person said is in the telemetry: %v", leaks)
	}
}

// Stopping a run is visible: the command, the outcome of the run, and the effect that stayed.
func TestAnAbandonmentIsVisibleInTheTelemetry(t *testing.T) {
	o := obstest.New(t)
	w := cancelWorld(t, ReserveAnswer)
	w.telemetry = o.Providers
	hold := &holdingRestaurant{Restaurant: w.rest, release: make(chan struct{})}
	t.Cleanup(hold.Release)
	w.providers = map[string]engine.Provider{"restaurant.reserve": hold}
	w.start(w.engine("engine-A", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.eventually("the provider to be inside the call", func() bool { return hold.Entered() })
	c.send("Forget it")
	c.hear("Stopped")
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})

	if n := o.Count("robotelos.engine.commands", "robotelos.kind", "abandon", "robotelos.outcome", "applied"); n != 1 {
		t.Errorf("the command was applied once: %d", n)
	}
	if n := o.Count("robotelos.engine.runs", "robotelos.outcome", "cancelled"); n != 1 {
		t.Errorf("the run ended as cancelled: %d", n)
	}
	if n := o.Count("robotelos.engine.operations", "robotelos.capability", "restaurant.reserve", "robotelos.state", "unknown"); n != 1 {
		t.Errorf("the call that was ended is unknown until evidence settles it: %d", n)
	}
	if n := o.Count("robotelos.engine.operations.unknown", "robotelos.capability", "restaurant.reserve"); n != 1 {
		t.Errorf("an unknown outcome is the number that must never be missing: %d", n)
	}
	// The state of the run is committed before the span that carries the decision has ended, so the
	// span is waited for, not read at once.
	w.eventually("the decision to stop to be an event of a span", func() bool {
		for _, s := range o.SpansNamed("robotelos.run.process") {
			if hasEvent(s, "robotelos.command.applied") {
				return true
			}
		}
		return false
	})
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("%v", bad)
	}
	if leaks := o.Leaks("Forget it", "Book a table", "table for two"); len(leaks) != 0 {
		t.Errorf("%v", leaks)
	}
}

// A run keeps the trace context of the request that made it, and the engine, which works later and
// elsewhere, starts a trace of its own that is linked to it (the queue breaks the call stack).
func TestARunIsLinkedToTheTraceOfTheRequestThatMadeIt(t *testing.T) {
	o := obstest.New(t)
	w := plannerWorld(t, ReserveAnswer)
	w.telemetry = o.Providers
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()

	ctx, span := o.Providers.TracerOf("test").Start(context.Background(), "request")
	want := span.SpanContext().TraceID()
	app := w.appDB()
	if _, _, err := engine.Submit(ctx, app, engine.Request{
		Origin: engine.Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: c.conv.ID(), TriggerEventID: "evt_trigger", AgentID: "concierge", Text: "Book a table for two at 19:00",
	}); err != nil {
		t.Fatal(err)
	}
	span.End()
	if got := w.str(`SELECT traceparent FROM robotelos_engine_runs`); !strings.Contains(got, want.String()) {
		t.Fatalf("the run keeps the trace context of the request: %q", got)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	// The run is COMPLETED a moment before its span ends, so the span is awaited, not read at once.
	w.eventually("the span of the engine to link to the trace of the request", func() bool {
		for _, s := range o.SpansNamed("robotelos.run.process") {
			for _, l := range s.Links() {
				if l.SpanContext.TraceID() == want {
					return true
				}
			}
		}
		return false
	})
	for _, s := range o.SpansNamed("robotelos.run.process") {
		if s.Parent().IsValid() {
			t.Errorf("the engine starts a trace of its own, it is not a child of the request")
		}
	}
}

// The agent counts what it made of each turn, and what it did with a question that was open or with a
// wish to stop. The words of the turn are nowhere in it.
func TestTheAgentCountsWhatItMadeOfEachTurn(t *testing.T) {
	o := obstest.New(t)
	w := inputWorld(t, AskForTime, ReserveAnswer)
	w.telemetry = o.Providers
	w.agent.Telemetry = o.Providers
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two", "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	c.say("at 19:00", "Done:")

	if n := o.Count("robotelos.agent.turns", "robotelos.outcome", "work"); n != 1 {
		t.Errorf("one turn asked for work: %d", n)
	}
	if n := o.Count("robotelos.agent.turns", "robotelos.outcome", "answer"); n != 1 {
		t.Errorf("one turn answered a question: %d", n)
	}
	if n := o.Count("robotelos.waits", "robotelos.kind", "input", "robotelos.state", "opened"); n != 1 {
		t.Errorf("the engine opened one question: %d", n)
	}
	if n := o.Count("robotelos.waits", "robotelos.kind", "input", "robotelos.state", "resolved"); n != 1 {
		t.Errorf("and the agent closed it with the answer: %d", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("%v", bad)
	}
	if leaks := o.Leaks("Book a table", "at 19:00", "table for two"); len(leaks) != 0 {
		t.Errorf("%v", leaks)
	}
}

func TestTheAgentCountsAWishToStopAndWhatCameOfIt(t *testing.T) {
	o := obstest.New(t)
	w := cancelWorld(t, AskForTime)
	w.telemetry = o.Providers
	w.agent.Telemetry = o.Providers
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	c.say("Forget it", "Stopped")

	if n := o.Count("robotelos.agent.turns", "robotelos.outcome", "cancel"); n != 1 {
		t.Errorf("%d", n)
	}
	if n := o.Count("robotelos.waits", "robotelos.kind", "input", "robotelos.state", "cancelled"); n != 1 {
		t.Errorf("the question went with the work: %d", n)
	}
	if n := o.Count("robotelos.agent.stops", "robotelos.outcome", "nothing_running"); n != 1 {
		t.Errorf("there was no run to stop, only a question: %d", n)
	}
}
