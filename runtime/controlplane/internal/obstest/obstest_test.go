// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package obstest_test

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/runtime/controlplane/internal/obstest"
)

func TestTheRecorderSeesTheSpansAndCountersOfTheCodeUnderTest(t *testing.T) {
	rec := obstest.Install(t)
	ctx := context.Background()

	_, plain := otel.Tracer("t").Start(ctx, "plain")
	plain.End()
	_, server := otel.Tracer("t").Start(ctx, "served", trace.WithSpanKind(trace.SpanKindServer))
	server.End()

	if len(rec.Spans()) != 2 {
		t.Fatalf("%d spans, want 2", len(rec.Spans()))
	}
	if _, ok := rec.Span("plain"); !ok {
		t.Error("the plain span was not found")
	}
	if _, ok := rec.Span("absent"); ok {
		t.Error("a span that never ran was found")
	}
	if _, ok := rec.ServerSpan("served"); !ok {
		t.Error("the server span was not found")
	}
	if _, ok := rec.ServerSpan("plain"); ok {
		t.Error("a span of another kind was returned as a server span")
	}

	counter, err := otel.Meter("t").Int64Counter("things")
	if err != nil {
		t.Fatal(err)
	}
	counter.Add(ctx, 2, metric.WithAttributes(attribute.String("environment", "dev")))
	counter.Add(ctx, 3, metric.WithAttributes(attribute.String("environment", "dev"), attribute.String("phase", "Ready")))
	counter.Add(ctx, 5, metric.WithAttributes(attribute.String("environment", "prod")))

	for name, tc := range map[string]struct {
		want []string
		sum  int64
	}{
		"everything":               {nil, 10},
		"one environment":          {[]string{"environment", "dev"}, 5},
		"two attributes together":  {[]string{"environment", "dev", "phase", "Ready"}, 3},
		"an attribute nobody has":  {[]string{"environment", "stg"}, 0},
		"a pair that does not fit": {[]string{"phase", "Degraded"}, 0},
	} {
		if got := rec.Sum(t, "things", tc.want...); got != tc.sum {
			t.Errorf("%s: Sum = %d, want %d", name, got, tc.sum)
		}
	}
	if got := rec.Sum(t, "missing"); got != -1 {
		t.Errorf("a metric that does not exist: Sum = %d, want -1", got)
	}
}

func TestInstallRestoresTheGlobalProvidersWhenTheTestEnds(t *testing.T) {
	before := otel.GetTracerProvider()
	t.Run("inside", func(t *testing.T) {
		obstest.Install(t)
		if otel.GetTracerProvider() == before {
			t.Error("the provider was not replaced")
		}
	})
	if otel.GetTracerProvider() != before {
		t.Error("the provider was not restored")
	}
}
