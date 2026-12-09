// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

type transportKey struct{}

// WithTransport names the transport a connection came in on ("ws", "grpc",
// "sse", ...). The bindings set it before calling Serve, so metrics can tell
// transports apart. Without it the transport is "memory".
func WithTransport(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, transportKey{}, name)
}

type traceKey struct{}

// WithTrace gives a connection a default parent for its requests: the W3C trace
// context that came with the connection itself (the headers of a WebSocket or
// SSE request, the metadata of a gRPC stream). A request that carries its own
// trace context in the envelope uses that instead. An empty traceparent changes
// nothing.
func WithTrace(ctx context.Context, traceparent, tracestate string) context.Context {
	if traceparent == "" {
		return ctx
	}
	return context.WithValue(ctx, traceKey{}, &protocol.Trace{Traceparent: traceparent, Tracestate: tracestate})
}

func traceOfConn(ctx context.Context) *protocol.Trace {
	t, _ := ctx.Value(traceKey{}).(*protocol.Trace)
	return t
}

func transportOf(ctx context.Context) string {
	if v, ok := ctx.Value(transportKey{}).(string); ok && v != "" {
		return v
	}
	return "memory"
}

var propagator = propagation.TraceContext{}

// traceparentOf returns the W3C trace context of ctx, or "" if there is no
// valid span in it.
func traceparentOf(ctx context.Context) string {
	carrier := propagation.MapCarrier{}
	propagator.Inject(ctx, carrier)
	return carrier.Get("traceparent")
}

// withRemoteTrace returns ctx carrying the remote span context named by t.
func withRemoteTrace(ctx context.Context, t *protocol.Trace) context.Context {
	if t == nil || t.Traceparent == "" {
		return ctx
	}
	carrier := propagation.MapCarrier{"traceparent": t.Traceparent}
	if t.Tracestate != "" {
		carrier["tracestate"] = t.Tracestate
	}
	return propagator.Extract(ctx, carrier)
}

// linkFrom makes a span link to the span context in a traceparent, if valid.
func linkFrom(traceparent string) []trace.Link {
	if traceparent == "" {
		return nil
	}
	ctx := propagator.Extract(context.Background(), propagation.MapCarrier{"traceparent": traceparent})
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}
	return []trace.Link{{SpanContext: sc}}
}

// shortType turns "robotelos.message" into "message" for use as a metric value.
func shortType(t string) string { return strings.TrimPrefix(t, "robotelos.") }

func commandKind(t string) string { return strings.TrimPrefix(t, "robotelos.") }

// observeStore registers the gauges that read the turn queue, when the store can
// report on it. They are read when the metrics are collected, not by a loop.
func (s *Server) observeStore() {
	sr, ok := s.store.(store.StatsReader)
	if !ok || s.metrics == nil || s.metrics.Meter() == nil {
		return
	}
	var cached store.TurnStats
	var cachedAt time.Time
	read := func(ctx context.Context) store.TurnStats {
		// One query per collection at most, even when several gauges ask.
		if time.Since(cachedAt) > time.Second {
			if st, err := sr.TurnStats(ctx); err == nil {
				cached, cachedAt = st, time.Now()
			}
		}
		return cached
	}
	reg, err := s.metrics.Meter().RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		st := read(ctx)
		o.ObserveInt64(s.metrics.TurnQueueDepth, int64(st.Queued), metric.WithAttributes(telemetry.KeyState.String("queued")))
		o.ObserveInt64(s.metrics.TurnQueueDepth, int64(st.Running), metric.WithAttributes(telemetry.KeyState.String("running")))
		o.ObserveFloat64(s.metrics.TurnQueueAge, st.OldestQueued.Seconds())
		return nil
	}, s.metrics.TurnQueueDepth, s.metrics.TurnQueueAge)
	if err == nil {
		s.unregister = append(s.unregister, reg.Unregister)
	}
}

func attr(k attribute.Key, v string) attribute.KeyValue { return k.String(v) }

// MergeTrace combines the trace of a request with the default trace of its connection. The
// traceparent and its tracestate come together from the request when it has a traceparent, and
// from the connection otherwise; a tracestate without a traceparent is dropped. Baggage comes
// from the request only. It returns nil when nothing is left.
func MergeTrace(req, conn *protocol.Trace) *protocol.Trace {
	var out protocol.Trace
	switch {
	case req != nil && req.Traceparent != "":
		out.Traceparent, out.Tracestate = req.Traceparent, req.Tracestate
	case conn != nil && conn.Traceparent != "":
		out.Traceparent, out.Tracestate = conn.Traceparent, conn.Tracestate
	}
	if req != nil {
		out.Baggage = req.Baggage
	}
	if out == (protocol.Trace{}) {
		return nil
	}
	return &out
}

// runIDOf returns the load run id carried by a baggage string. Only the member
// protocol.RunIDBaggageKey is read, and only a valid value counts; a string that is too long,
// malformed or without the member yields false, and the call goes on.
func runIDOf(bag string) (string, bool) {
	if bag == "" || len(bag) > protocol.MaxBaggageBytes {
		return "", false
	}
	b, err := baggage.Parse(bag)
	if err != nil {
		return "", false
	}
	m := b.Member(protocol.RunIDBaggageKey)
	if m.Key() == "" || !protocol.ValidRunID(m.Value()) {
		return "", false
	}
	return m.Value(), true
}

// runIDKey is the private context key that carries the validated load run id from the request to
// the places that queue a turn. It is not OpenTelemetry baggage: the global propagator includes
// baggage, and the id would travel into outbound calls.
type runIDKey struct{}

// withRunID returns ctx carrying id, or ctx itself when id is not a valid run id.
func withRunID(ctx context.Context, id string) context.Context {
	if !protocol.ValidRunID(id) {
		return ctx
	}
	return context.WithValue(ctx, runIDKey{}, id)
}

// runIDFrom returns the run id withRunID stored in ctx, or "".
func runIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(runIDKey{}).(string)
	return id
}
