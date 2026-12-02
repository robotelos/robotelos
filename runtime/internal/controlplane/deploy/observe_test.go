//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/obstest"
)

func spanAttr(t *testing.T, rec *obstest.Recorder, name, key string) string {
	t.Helper()
	span, ok := rec.Span(name)
	if !ok {
		t.Fatalf("no span %q; spans: %d", name, len(rec.Spans()))
	}
	for _, a := range span.Attributes {
		if string(a.Key) == key {
			return a.Value.Emit()
		}
	}
	return ""
}

func TestEveryChangeOfDesiredStateIsASpanAndAMetricWithoutIdentifiersOnTheMetric(t *testing.T) {
	rec := obstest.Install(t)
	f := newFixture(t)
	a, _ := f.publish(t, "support")

	f.apply(t, a, "dev", ver(1), gen(0))
	f.apply(t, a, "dev", ver(1), nil) // nothing changes

	if got := spanAttr(t, rec, "robotelos.rollout.apply", "robotelos.agent.id"); got != a.ID {
		t.Fatalf("the span's agent id = %q, want %q (identifiers belong on spans)", got, a.ID)
	}
	if got := rec.Sum(t, "robotelos.rollouts.applied", "robotelos.environment", "dev", "robotelos.outcome", "changed"); got != 1 {
		t.Fatalf("changed rollouts counted = %d, want 1", got)
	}
	if got := rec.Sum(t, "robotelos.rollouts.applied", "robotelos.environment", "dev", "robotelos.outcome", "unchanged"); got != 1 {
		t.Fatalf("unchanged rollouts counted = %d, want 1", got)
	}
	// No metric may carry an account, agent or user id: the attribute sets are small and closed.
	for _, scope := range rec.Metrics(t).ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != "robotelos.rollouts.applied" {
				continue
			}
			if raw := rec.Sum(t, m.Name, "robotelos.agent.id", a.ID); raw > 0 {
				t.Fatalf("the metric %s carries an agent id", m.Name)
			}
		}
	}
}

func TestPromotionsAreCountedByTheirOutcomeAndSpansLinkTheDecisionToTheRequest(t *testing.T) {
	rec := obstest.Install(t)
	f := newFixture(t)
	a, _ := f.readyForProd(t, "support")
	first := f.applyProd(t, a, 1, nil).Status.PendingPromotion
	if _, err := f.deploy.RejectPromotion(f.env.Ctx(), f.maintainer, first, "no"); err != nil {
		t.Fatal(err)
	}
	second := f.applyProd(t, a, 1, nil).Status.PendingPromotion
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, second, "ok"); err != nil {
		t.Fatal(err)
	}

	for outcome, want := range map[string]int64{"requested": 2, "rejected": 1, "approved": 1} {
		if got := rec.Sum(t, "robotelos.promotions", "robotelos.outcome", outcome, "robotelos.environment", "prod"); got != want {
			t.Errorf("promotions %s = %d, want %d", outcome, got, want)
		}
	}
	if got := spanAttr(t, rec, "robotelos.promotion.approve", "robotelos.promotion.id"); got != second {
		t.Fatalf("the approval span names promotion %q, want %q", got, second)
	}
}

func TestEveryAuditEntryNamesTheTraceThatCausedIt(t *testing.T) {
	obstest.Install(t)
	f := newFixture(t)
	a, _ := f.publish(t, "support")
	ctx, span := otel.Tracer("test").Start(f.env.Ctx(), "request")
	if _, err := f.deploy.ApplyRollout(ctx, f.developer, deploy.ApplyRolloutInput{AgentID: a.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: ver(1)}}); err != nil {
		t.Fatal(err)
	}
	span.End()

	traceID := span.SpanContext().TraceID().String()
	var n int
	if err := f.env.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'deployment.deploy' AND trace_id = $2`, f.acct.ID, traceID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d audit entries carry the request's trace id %s, want 1", n, traceID)
	}
	// Outside any trace the column is empty, not a zero id.
	b, _ := f.publish(t, "other")
	f.apply(t, b, "dev", ver(1), gen(0))
	var zero int
	if err := f.env.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE account_id = $1 AND trace_id = '00000000000000000000000000000000'`, f.acct.ID).Scan(&zero); err != nil || zero != 0 {
		t.Fatalf("%d audit entries carry the all-zero trace id: %v", zero, err)
	}
}
