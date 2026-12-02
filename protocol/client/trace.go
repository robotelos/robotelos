// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"

	"go.opentelemetry.io/otel/propagation"

	"github.com/robotelos/robotelos/protocol"
)

// traceOf returns the trace context of ctx for the request envelope, or nil
// when there is no active span, so untraced calls carry nothing extra.
func traceOf(ctx context.Context) *protocol.Trace {
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	tp := carrier.Get("traceparent")
	if tp == "" {
		return nil
	}
	return &protocol.Trace{Traceparent: tp, Tracestate: carrier.Get("tracestate")}
}
