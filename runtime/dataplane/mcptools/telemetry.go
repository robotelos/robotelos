// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcptools

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Outcomes of a tool call. Until the error mapping of a later task, every failure is unknown.
const (
	outcomeOK          = "ok"
	outcomeErrorResult = "error_result"
	outcomeUnknown     = "unknown"
)

const spanName = "execute_tool"

type toolSpan struct{ span trace.Span }

// startSpan starts the span of one call. It carries the kind and the name of the tool and, at its end, the outcome:
// never the arguments, the text of the result, the URL or an error text.
func startSpan(ctx context.Context, providers obs.Providers, kind, tool string) (context.Context, toolSpan) {
	ctx, span := providers.TracerOf(obs.ScopeTools).Start(ctx, spanName, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String(string(obs.KeyToolKind), kind), attribute.String(string(obs.KeyToolName), tool)))
	return ctx, toolSpan{span: span}
}

func (s toolSpan) end(outcome string) {
	s.span.SetAttributes(attribute.String(string(obs.KeyOutcome), outcome))
	if outcome == outcomeUnknown {
		s.span.SetStatus(codes.Error, "")
	}
	s.span.End()
}
