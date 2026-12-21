// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// envCarrier reads the W3C trace context from the environment, the way CI systems pass it on
// (TRACEPARENT and TRACESTATE).
type envCarrier func(string) string

func (c envCarrier) Get(key string) string { return c(strings.ToUpper(key)) }
func (envCarrier) Set(string, string)      {}
func (envCarrier) Keys() []string          { return []string{"traceparent", "tracestate"} }

// tracerScope is an identifier of the telemetry, not a package path; it keeps its value so traces stay comparable.
const tracerScope = "github.com/robotelos/robotelos/runtime/cmd/robotelos"

// startCommandSpan makes the command one span. When the environment carries a trace (TRACEPARENT),
// the span continues it, so a pipeline, the command and the Control API's work are one trace. The
// span is named by the command only ("robotelos get"); arguments, names and ids are not recorded.
func startCommandSpan(ctx context.Context, args []string, getenv func(string) string) (context.Context, trace.Span) {
	ctx = propagation.TraceContext{}.Extract(ctx, envCarrier(getenv))
	name, attrs := "robotelos", []attribute.KeyValue{}
	if len(args) > 0 {
		name += " " + args[0]
		if len(args) > 1 && !strings.HasPrefix(args[1], "-") && !strings.ContainsAny(args[1], "/:") && len(args[1]) <= 32 {
			attrs = append(attrs, attribute.String("robotelos.cli.subcommand", args[1]))
		}
	}
	return otel.Tracer(tracerScope).Start(ctx, name, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attrs...))
}

func finishCommandSpan(span trace.Span, err error) {
	if err != nil {
		span.SetStatus(codes.Error, "command failed")
		span.SetAttributes(attribute.Bool("robotelos.cli.failed", true))
	}
}
