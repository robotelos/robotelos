// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package obs is what the runtime's packages share to be observable with OpenTelemetry: the
// providers they are given, the attribute names, and the list of attributes that a metric may
// carry. Of OpenTelemetry it imports only the API: without an SDK installed by the process, every call
// does nothing (ADR 0006). It also opens the PostgreSQL pools whose statements are traced. The rules are those of docs/architecture/observability.md:
//
//   - no content: no message text, no tool argument, no value of a person in a span, a metric or a log;
//   - ids (account, conversation, run, operation, command) on spans and logs only, never on a metric;
//   - a metric attribute comes from a small closed set, listed in Allowed.
package obs

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	protocoltelemetry "github.com/robotelos/robotelos/protocol/telemetry"
)

// Instrumentation scopes of the runtime's packages.
const (
	ScopeEngine   = "github.com/robotelos/robotelos/runtime/engine"
	ScopeModels   = "github.com/robotelos/robotelos/runtime/models"
	ScopeAgent    = "github.com/robotelos/robotelos/runtime/goalagent"
	ScopeGate     = "github.com/robotelos/robotelos/runtime/gateway"
	ScopeSQL      = "github.com/robotelos/robotelos/runtime/sql"
	ScopeTools    = "github.com/robotelos/robotelos/runtime/mcptools"
	ScopeResearch = "github.com/robotelos/robotelos/runtime/research"
)

// Providers are the providers a component records with. The zero value selects the process-wide
// ones, which do nothing until the process installs an SDK; a test passes its own.
type Providers struct {
	Meter  metric.MeterProvider
	Tracer trace.TracerProvider
}

// MeterOf returns the meter of a scope.
func (p Providers) MeterOf(scope string) metric.Meter {
	if p.Meter != nil {
		return p.Meter.Meter(scope)
	}
	return otel.GetMeterProvider().Meter(scope)
}

// TracerOf returns the tracer of a scope.
func (p Providers) TracerOf(scope string) trace.Tracer {
	if p.Tracer != nil {
		return p.Tracer.Tracer(scope)
	}
	return otel.GetTracerProvider().Tracer(scope)
}

// Attribute keys of the runtime. The first block may be on a metric (their values come from closed
// sets); the second block is for spans and logs only.
const (
	KeyCapability = attribute.Key("robotelos.capability")     // an id of the catalog, which is fixed by the operator
	KeyRole       = attribute.Key("robotelos.model.role")     // interpreter, narrator, planner
	KeyOutcome    = protocoltelemetry.KeyOutcome              // completed, cancelled, paused, ...
	KeyState      = protocoltelemetry.KeyState                // the state of an operation or a wait
	KeyKind       = protocoltelemetry.KeyKind                 // the kind of a command or a wait
	KeyResult     = protocoltelemetry.KeyResult               // ok, error
	KeyReason     = protocoltelemetry.KeyReason               // a code, never a text
	KeyErrorType  = protocoltelemetry.KeyErrorType            // error.type
	KeyProvider   = attribute.Key("robotelos.model.provider") // ollama, azure
	KeyTokenType  = attribute.Key("gen_ai.token.type")        // input, output
	KeyToolKind   = attribute.Key("robotelos.tool.kind")      // the kind of a pinned tool: mcp
	KeyClass      = attribute.Key("robotelos.pause.class")    // revisable, operator: who a paused run waits for

	KeyToolName       = attribute.Key("gen_ai.tool.name") // the name of a pinned tool: unbounded, so not on a metric
	KeyRunID          = attribute.Key("robotelos.run.id")
	KeyAccountID      = attribute.Key("robotelos.account.id")
	KeyConversationID = protocoltelemetry.KeyConversationID
	KeyOperationKey   = attribute.Key("robotelos.operation.key")
	KeyOperationTry   = attribute.Key("robotelos.operation.attempt")
	KeyCommandID      = protocoltelemetry.KeyCommandID
	KeyWaitID         = attribute.Key("robotelos.wait.id")
	KeyPlanSteps      = attribute.Key("robotelos.plan.steps")
	KeyBranch         = attribute.Key("robotelos.alternative.branch")   // the place of a branch in its set, from zero
	KeyKept           = attribute.Key("robotelos.plan.kept")            // steps that stayed when a plan was revised
	KeyCancelled      = attribute.Key("robotelos.plan.cancelled")       // steps that were not started and went
	KeyAdded          = attribute.Key("robotelos.plan.added")           // steps the revision brought
	KeyPlanEdges      = attribute.Key("robotelos.plan.edges")           // dependencies between the steps of a plan
	KeyPrompt         = attribute.Key("robotelos.prompt")               // the id and version of a prompt, such as narrator@7: not its text
	KeyRequestDigest  = attribute.Key("robotelos.model.request.digest") // keyed digest of a model request: not its text
)

// Allowed is the set of attribute keys a metric of the runtime may carry. A test of every component
// records its metrics and fails on a key outside it.
var Allowed = map[attribute.Key]bool{
	KeyCapability: true, KeyRole: true, KeyOutcome: true, KeyState: true, KeyKind: true,
	KeyResult: true, KeyReason: true, KeyErrorType: true, KeyProvider: true, KeyTokenType: true, KeyToolKind: true,
	KeyClass: true,
}

var propagator = propagation.TraceContext{}

// TraceparentOf returns the W3C trace context of the span in ctx, or "" if there is none that is
// valid. It is what a request stores so that work that happens later can be linked to it.
func TraceparentOf(ctx context.Context) string {
	carrier := propagation.MapCarrier{}
	propagator.Inject(ctx, carrier)
	return carrier.Get("traceparent")
}

// LinkOf turns a stored trace context into a span link. It reports false for an empty or invalid one.
func LinkOf(traceparent string) (trace.Link, bool) {
	if traceparent == "" {
		return trace.Link{}, false
	}
	ctx := propagator.Extract(context.Background(), propagation.MapCarrier{"traceparent": traceparent})
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return trace.Link{}, false
	}
	return trace.Link{SpanContext: sc}, true
}
