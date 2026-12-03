// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/propagation"

	"github.com/robotelos/robotelos/protocol"
)

// traceOf returns the trace context of ctx for the request envelope. It carries the W3C trace
// context of the active span and the one baggage member protocol.RunIDBaggageKey, when its value
// is valid. No other baggage member is ever sent. It returns nil when there is neither, so
// untraced calls carry nothing extra.
func traceOf(ctx context.Context) *protocol.Trace {
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	t := protocol.Trace{Traceparent: carrier.Get("traceparent")}
	if t.Traceparent != "" {
		t.Tracestate = carrier.Get("tracestate")
	}
	t.Baggage = runIDBaggage(ctx)
	if t == (protocol.Trace{}) {
		return nil
	}
	return &t
}

// runIDBaggage re-encodes the run id member of ctx as a fresh baggage string, or "" if there is
// none or its value is not a valid run id.
func runIDBaggage(ctx context.Context) string {
	m := baggage.FromContext(ctx).Member(protocol.RunIDBaggageKey)
	if m.Key() == "" || !protocol.ValidRunID(m.Value()) {
		return ""
	}
	// Build a fresh member from the validated value so no property or metadata is re-sent.
	fresh, err := baggage.NewMemberRaw(protocol.RunIDBaggageKey, m.Value())
	if err != nil {
		return ""
	}
	b, err := baggage.New(fresh)
	if err != nil {
		return ""
	}
	return b.String()
}
