// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// telemetry holds the instruments of the engine (docs/architecture/observability.md). Metrics
// carry only the attributes of obs.Allowed; ids and the names of operations are on spans. Nothing
// that a person said is ever an attribute.
type telemetry struct {
	tracer    trace.Tracer
	runs      metric.Int64Counter     // robotelos.engine.runs by outcome
	duration  metric.Float64Histogram // robotelos.engine.run.duration by outcome
	ops       metric.Int64Counter     // robotelos.engine.operations by capability and state
	unknown   metric.Int64Counter     // robotelos.engine.operations.unknown by capability
	late      metric.Int64Counter     // robotelos.engine.late_results by capability
	commands  metric.Int64Counter     // robotelos.engine.commands by kind and outcome
	waits     metric.Int64Counter     // robotelos.waits by kind and state
	rejected  metric.Int64Counter     // robotelos.plan.rejected by reason: a plan the planner sent back to the model
	stops     metric.Int64Counter     // robotelos.engine.pause_reports by reason: a run that stopped by itself and told the person
	replans   metric.Int64Counter     // robotelos.engine.replans by outcome: a change of the plan of a run
	fallbacks metric.Int64Counter     // robotelos.engine.fallbacks by capability: a branch took over after a refusal
	// pauses is robotelos.engine.pauses by class: a run that paused, revisable (a business stop a revised plan could take up) or
	// operator (everything else), counted after the pause committed (robotelos/robotelos#293).
	pauses metric.Int64Counter
	// reactSteps is robotelos.react.steps by outcome, recorded when a ReAct run ends.
	reactSteps metric.Int64Histogram
	// toolCalls is robotelos.react.tool.calls by tool kind and outcome.
	toolCalls metric.Int64Counter
	// reactStops is robotelos.react.stops by reason: a run stopped by the step limit.
	reactStops metric.Int64Counter
}

func newTelemetry(p obs.Providers) *telemetry {
	m := p.MeterOf(obs.ScopeEngine)
	counter := func(name, desc, unit string) metric.Int64Counter {
		c, _ := m.Int64Counter(name, metric.WithDescription(desc), metric.WithUnit(unit))
		return c
	}
	d, _ := m.Float64Histogram("robotelos.engine.run.duration", metric.WithDescription("Time from the request to the end of a run"), metric.WithUnit("s"))
	return &telemetry{
		reactSteps: newReactSteps(m),
		toolCalls:  newReactToolCalls(m),
		reactStops: newReactStops(m),
		tracer:     p.TracerOf(obs.ScopeEngine),
		duration:   d,
		runs:       counter("robotelos.engine.runs", "Runs that ended, by outcome (completed, cancelled, paused)", "{run}"),
		ops:        counter("robotelos.engine.operations", "Operations that reached a state, by capability and state", "{operation}"),
		unknown:    counter("robotelos.engine.operations.unknown", "Operations whose outcome is not known: a person may have to decide", "{operation}"),
		late:       counter("robotelos.engine.late_results", "Results that came after the person had stopped the run", "{result}"),
		commands:   counter("robotelos.engine.commands", "Commands to a run that the engine decided, by kind and outcome", "{command}"),
		stops:      counter("robotelos.engine.pause_reports", "Runs that stopped by themselves and told the person, by reason (refused, uncertain, not_allowed, internal)", "{report}"),
		replans:    counter("robotelos.engine.replans", "Changes of the plan of a run that the person asked for, by outcome (applied, rejected)", "{replan}"),
		pauses:     counter("robotelos.engine.pauses", "Runs that paused, by class (revisable, operator)", "{run}"),
		fallbacks:  counter("robotelos.engine.fallbacks", "Branches of a set of alternatives that were started because the one before was refused, by capability", "{fallback}"),
		rejected:   counter("robotelos.plan.rejected", "Plans the planner sent back to the model, by the code of the fault (one count per code)", "{plan}"),
		waits:      counter("robotelos.waits", "Waits for a person, by kind and state (opened, resolved, cancelled)", "{wait}"),
	}
}

func attrs(kv ...attribute.KeyValue) metric.MeasurementOption { return metric.WithAttributes(kv...) }

func (t *telemetry) runEnded(ctx context.Context, outcome string, since time.Time) {
	t.runs.Add(ctx, 1, attrs(obs.KeyOutcome.String(outcome)))
	if !since.IsZero() {
		t.duration.Record(ctx, time.Since(since).Seconds(), attrs(obs.KeyOutcome.String(outcome)))
	}
}

// operation counts an operation that reached a state; an unknown outcome is counted twice, once
// as a state and once on its own, because that is the number that must never be missing.
func (t *telemetry) operation(ctx context.Context, capability, state string) {
	t.ops.Add(ctx, 1, attrs(obs.KeyCapability.String(capability), obs.KeyState.String(state)))
	if state == "unknown" {
		t.unknown.Add(ctx, 1, attrs(obs.KeyCapability.String(capability)))
	}
}

func (t *telemetry) lateResult(ctx context.Context, capability string) {
	t.late.Add(ctx, 1, attrs(obs.KeyCapability.String(capability)))
}

func (t *telemetry) command(ctx context.Context, kind, outcome string) {
	t.commands.Add(ctx, 1, attrs(obs.KeyKind.String(kind), obs.KeyOutcome.String(outcome)))
}

// fallback counts a branch that took over after a refusal and marks it on the span of the claim.
// A restart that decides again before the Operation exists may count the same hand-over twice.
func (t *telemetry) fallback(ctx context.Context, capability string, branch int) {
	t.fallbacks.Add(ctx, 1, attrs(obs.KeyCapability.String(capability)))
	event(ctx, "robotelos.fallback.taken", obs.KeyCapability.String(capability), obs.KeyBranch.Int(branch))
}

// replan counts a change of the plan that was decided, by how it ended.
func (t *telemetry) replan(ctx context.Context, outcome, kind string) {
	t.replans.Add(ctx, 1, attrs(obs.KeyOutcome.String(outcome), obs.KeyKind.String(kind)))
}

// paused counts a run that paused, after the pause committed, by its class: revisable or operator.
func (t *telemetry) paused(ctx context.Context, revisable bool) {
	class := "operator"
	if revisable {
		class = "revisable"
	}
	t.pauses.Add(ctx, 1, attrs(obs.KeyClass.String(class)))
}

// stopReport counts the report of a run that stops by itself, by its reason from the closed set.
func (t *telemetry) stopReport(ctx context.Context, why string) {
	t.stops.Add(ctx, 1, attrs(obs.KeyReason.String(strings.ToLower(why))))
}

// planRejected counts a refused answer once for every code the feedback names. The codes are the
// fixed set of the planner, never a path or a word of the model. A restart that decides again from
// the recorded answers may count the same refusal twice: the number says how often the model is
// sent back, not how many answers were wrong.
func (t *telemetry) planRejected(ctx context.Context, feedback []taskplanner.Issue) {
	seen := map[taskplanner.Code]bool{}
	for _, is := range feedback {
		if seen[is.Code] {
			continue
		}
		seen[is.Code] = true
		t.rejected.Add(ctx, 1, attrs(obs.KeyReason.String(strings.ToLower(string(is.Code)))))
	}
}

func (t *telemetry) wait(ctx context.Context, kind, state string) {
	t.waits.Add(ctx, 1, attrs(obs.KeyKind.String(kind), obs.KeyState.String(state)))
}

// event records a decision on the span of the claim that made it.
func event(ctx context.Context, name string, kv ...attribute.KeyValue) {
	trace.SpanFromContext(ctx).AddEvent(name, trace.WithAttributes(kv...))
}

// startProcess starts the span of one claim of a run. It is a trace of its own, linked to the trace
// of the request that made the run: the engine works later, perhaps in another process.
func (t *telemetry) startProcess(ctx context.Context, runID, conversation, traceparent string) (context.Context, trace.Span) {
	opts := []trace.SpanStartOption{
		trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(obs.KeyRunID.String(runID), obs.KeyConversationID.String(conversation)),
	}
	if link, ok := obs.LinkOf(traceparent); ok {
		opts = append(opts, trace.WithLinks(link))
	}
	return t.tracer.Start(ctx, "robotelos.run.process", opts...)
}

// startOperation starts the span of a call to a provider or to the model. The returned function ends
// it with the state the operation reached.
func (t *telemetry) startOperation(ctx context.Context, runID string, o op, attempt int) (context.Context, func(state string, err error)) {
	ctx, span := t.tracer.Start(ctx, "robotelos.operation "+o.Capability, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(
		obs.KeyRunID.String(runID), obs.KeyOperationKey.String(o.Key), obs.KeyCapability.String(o.Capability),
		obs.KeyOperationTry.Int(attempt)))
	return ctx, func(state string, err error) {
		span.SetAttributes(obs.KeyState.String(state))
		if err != nil {
			// The type of the failure, never its text: the text of a provider can hold what a person said.
			span.SetAttributes(obs.KeyErrorType.String("call_failed"))
			span.SetStatus(codes.Error, "call failed")
		}
		span.End()
	}
}
