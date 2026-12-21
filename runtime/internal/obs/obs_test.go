// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package obs_test

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// Without providers the process-wide ones are used, and without an SDK they do nothing: a component
// built without telemetry costs nothing and does not fail (ADR 0006).
func TestWithoutProvidersTheGlobalOnesAreUsedAndDoNothingWithoutAnSDK(t *testing.T) {
	var p obs.Providers
	m := p.MeterOf("scope")
	c, err := m.Int64Counter("robotelos.test")
	if err != nil {
		t.Fatal(err)
	}
	c.Add(context.Background(), 1)
	_, span := p.TracerOf("scope").Start(context.Background(), "x")
	span.End()
	if otel.GetMeterProvider() == nil {
		t.Error("there is always a provider")
	}
}

func TestOnlyBoundedAttributesAreAllowedOnAMetric(t *testing.T) {
	for _, k := range []attribute.Key{obs.KeyCapability, obs.KeyOutcome, obs.KeyState, obs.KeyKind, obs.KeyRole, obs.KeyClass} {
		if !obs.Allowed[k] {
			t.Errorf("%s is a closed set and may be on a metric", k)
		}
	}
	for _, k := range []attribute.Key{obs.KeyRunID, obs.KeyConversationID, obs.KeyOperationKey, obs.KeyCommandID, obs.KeyAccountID} {
		if obs.Allowed[k] {
			t.Errorf("%s has an unbounded value and belongs on traces and logs only", k)
		}
	}
}

// The helper that every component's test uses finds a metric attribute that is not allowed, and a
// piece of content in any attribute of a span, an event or a metric.
func TestTheTestHelperFindsWhatBreaksTheRules(t *testing.T) {
	o := obstest.New(t)
	ctx := context.Background()
	c, _ := o.Providers.MeterOf("scope").Int64Counter("robotelos.test.counter")
	c.Add(ctx, 1, metric.WithAttributes(attribute.String("robotelos.capability", "reminder.create")))
	c.Add(ctx, 1, metric.WithAttributes(attribute.String("robotelos.run.id", "run_123"))) // unbounded: not allowed on a metric
	_, span := o.Providers.TracerOf("scope").Start(ctx, "robotelos.test")
	span.SetAttributes(attribute.String("robotelos.note", "call mom tomorrow"))
	span.End()

	bad := o.UnboundedMetricAttributes()
	if len(bad) != 1 || bad[0] != "robotelos.test.counter: robotelos.run.id" {
		t.Errorf("%v", bad)
	}
	if leaks := o.Leaks("call mom"); len(leaks) != 1 {
		t.Errorf("a person's words in a span attribute are found: %v", leaks)
	}
	if leaks := o.Leaks("never said"); len(leaks) != 0 {
		t.Errorf("%v", leaks)
	}
}

func TestATraceContextSurvivesBeingStoredAsAString(t *testing.T) {
	o := obstest.New(t)
	ctx, span := o.Providers.TracerOf("scope").Start(context.Background(), "request")
	defer span.End()
	tp := obs.TraceparentOf(ctx)
	if len(tp) != 55 || tp[:3] != "00-" {
		t.Fatalf("a W3C traceparent: %q", tp)
	}
	link, ok := obs.LinkOf(tp)
	if !ok || link.SpanContext.TraceID() != span.SpanContext().TraceID() || link.SpanContext.SpanID() != span.SpanContext().SpanID() || !link.SpanContext.IsRemote() {
		t.Errorf("the link names the span of the request: %+v %v", link, ok)
	}
	for _, bad := range []string{"", "garbage", "00-00000000000000000000000000000000-0000000000000000-00"} {
		if _, ok := obs.LinkOf(bad); ok {
			t.Errorf("%q is no trace context", bad)
		}
	}
	if got := obs.TraceparentOf(context.Background()); got != "" {
		t.Errorf("no span, no trace context: %q", got)
	}
}
