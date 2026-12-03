// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/protocol"
)

func spanCtx(t *testing.T, ctx context.Context, state string) context.Context {
	t.Helper()
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	ts, err := trace.ParseTraceState(state)
	if err != nil {
		t.Fatal(err)
	}
	return trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled, TraceState: ts, Remote: true,
	}))
}

func withMembers(t *testing.T, ctx context.Context, kv ...string) context.Context {
	t.Helper()
	var ms []baggage.Member
	for i := 0; i+1 < len(kv); i += 2 {
		m, err := baggage.NewMemberRaw(kv[i], kv[i+1])
		if err != nil {
			t.Fatal(err)
		}
		ms = append(ms, m)
	}
	b, err := baggage.New(ms...)
	if err != nil {
		t.Fatal(err)
	}
	return baggage.ContextWithBaggage(ctx, b)
}

func TestTraceOf(t *testing.T) {
	const tp = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	key := protocol.RunIDBaggageKey
	bg := context.Background()

	t.Run("allowlisted member only, with traceparent and tracestate", func(t *testing.T) {
		ctx := withMembers(t, spanCtx(t, bg, "vendor=1"), "tenant", "secret", key, "run-1", "other", "x")
		got := traceOf(ctx)
		if got == nil {
			t.Fatal("nil trace")
		}
		if got.Traceparent != tp || got.Tracestate != "vendor=1" || got.Baggage != key+"=run-1" {
			t.Fatalf("got %+v", *got)
		}
		if strings.Contains(got.Baggage, "tenant") || strings.Contains(got.Baggage, "other") {
			t.Fatalf("other members leaked: %q", got.Baggage)
		}
	})
	t.Run("baggage only", func(t *testing.T) {
		got := traceOf(withMembers(t, bg, key, "run-2", "tenant", "secret"))
		if got == nil || got.Traceparent != "" || got.Tracestate != "" || got.Baggage != key+"=run-2" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("invalid value is not sent", func(t *testing.T) {
		for _, v := range []string{"a b", "a,b", strings.Repeat("a", 129), "café", ""} {
			if got := traceOf(withMembers(t, bg, key, v)); got != nil {
				t.Errorf("value %q: got %+v, want nil", v, *got)
			}
			got := traceOf(withMembers(t, spanCtx(t, bg, ""), key, v))
			if got == nil || got.Baggage != "" || got.Traceparent != tp {
				t.Errorf("value %q with a span: got %+v", v, got)
			}
		}
	})
	t.Run("a value that needs encoding is not sent", func(t *testing.T) {
		if got := traceOf(withMembers(t, bg, key, "a%b")); got != nil {
			t.Fatalf("got %+v", *got)
		}
	})
	t.Run("member properties are not re-sent", func(t *testing.T) {
		for _, props := range []string{";p=" + strings.Repeat("a", 2000), ";a=b"} {
			b, err := baggage.Parse(key + "=run-1" + props)
			if err != nil {
				t.Fatal(err)
			}
			got := traceOf(baggage.ContextWithBaggage(bg, b))
			if got == nil || got.Baggage != "robotelos.load.run.id=run-1" {
				t.Fatalf("props %.12q: got %+v", props, got)
			}
			if len(got.Baggage) >= protocol.MaxBaggageBytes/10 {
				t.Fatalf("baggage too long: %d", len(got.Baggage))
			}
		}
	})
	t.Run("no traceparent and no valid member", func(t *testing.T) {
		if got := traceOf(bg); got != nil {
			t.Fatalf("empty context: %+v", *got)
		}
		if got := traceOf(withMembers(t, bg, "tenant", "secret")); got != nil {
			t.Fatalf("other member only: %+v", *got)
		}
	})
	t.Run("traceparent only", func(t *testing.T) {
		got := traceOf(spanCtx(t, bg, ""))
		if got == nil || got.Traceparent != tp || got.Baggage != "" {
			t.Fatalf("got %+v", got)
		}
	})
}
