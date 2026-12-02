// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// The service reports what it does with the OpenTelemetry API only; the process decides where it
// goes (see package otelsetup). Metrics carry small closed sets of attributes (the environment and
// the outcome). Identifiers (agent, promotion, generation) go on spans and in the audit trail,
// never on a metric.
const scope = "github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"

const (
	keyAgent       = attribute.Key("robotelos.agent.id")
	keyEnvironment = attribute.Key("robotelos.environment")
	keyOutcome     = attribute.Key("robotelos.outcome")
	keyPromotion   = attribute.Key("robotelos.promotion.id")
	keyGeneration  = attribute.Key("robotelos.rollout.generation")
	keyVersion     = attribute.Key("robotelos.agent.version")
)

func startSpan(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return otel.Tracer(scope).Start(ctx, name, trace.WithAttributes(attrs...))
}

// finish records the result of an operation on its span. Mistakes of the caller are not span errors:
// they are normal answers of a control plane, and the span keeps the outcome as an attribute.
func finish(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.SetAttributes(keyOutcome.String(errorOutcome(err)))
	if errorOutcome(err) == "internal" {
		span.RecordError(err)
		span.SetStatus(codes.Error, "internal error")
	}
}

func errorOutcome(err error) string {
	switch {
	case isKind(err, core.ErrNotFound):
		return "not_found"
	case isKind(err, core.ErrInvalid):
		return "invalid"
	case isKind(err, core.ErrForbidden):
		return "forbidden"
	case isKind(err, core.ErrFailedPrecondition):
		return "failed_precondition"
	case isKind(err, core.ErrConflict):
		return "conflict"
	}
	return "internal"
}

func isKind(err, kind error) bool { return errors.Is(err, kind) }

// definition is one counter of the service.
type definition struct{ name, description string }

var (
	promotions      = definition{"robotelos.promotions", "Promotions by outcome: requested, approved, rejected, cancelled, superseded."}
	rolloutsApplied = definition{"robotelos.rollouts.applied", "Applied rollouts by environment and outcome: changed, unchanged, pending_promotion."}
)

func (d definition) counter(m metric.Meter) (metric.Int64Counter, error) {
	return m.Int64Counter(d.name, metric.WithDescription(d.description)) //nolint:wrapcheck // the meter's error is passed on as it is; the caller decides
}

// CreateInstruments creates the instruments of the service on mp and records nothing: the check
// of the dashboards reads their names from it.
func CreateInstruments(mp metric.MeterProvider) {
	m := mp.Meter(scope)
	for _, d := range []definition{promotions, rolloutsApplied} {
		_, _ = d.counter(m)
	}
}

func count(ctx context.Context, d definition, attrs ...attribute.KeyValue) {
	c, err := d.counter(otel.Meter(scope))
	if err != nil {
		return
	}
	c.Add(ctx, 1, metric.WithAttributes(attrs...))
}

func countPromotion(ctx context.Context, outcome, environment string) {
	count(ctx, promotions, keyOutcome.String(outcome), keyEnvironment.String(environment))
}

// ApplyRollout makes Spec the desired state; see applyRollout.
func (s *Service) ApplyRollout(ctx context.Context, actor core.Actor, in ApplyRolloutInput) (Rollout, error) {
	ctx, span := startSpan(ctx, "robotelos.rollout.apply", keyAgent.String(in.AgentID), keyEnvironment.String(in.Environment))
	defer span.End()
	out, tr, err := s.applyRollout(ctx, actor, in)
	if err != nil {
		finish(span, err)
		return out, err
	}
	outcome := "unchanged"
	switch {
	case out.Generation != tr.before:
		outcome = "changed"
	case out.Status.PendingPromotion != "":
		outcome = "pending_promotion"
	}
	span.SetAttributes(keyOutcome.String(outcome), keyGeneration.Int64(out.Generation))
	if out.Spec.Version != nil {
		span.SetAttributes(keyVersion.Int(*out.Spec.Version))
	}
	count(ctx, rolloutsApplied, keyEnvironment.String(out.Environment), keyOutcome.String(outcome))
	if tr.requested {
		countPromotion(ctx, "requested", tr.environment)
	}
	if tr.superseded {
		countPromotion(ctx, "superseded", tr.environment)
	}
	return out, nil
}

// RequestPromotion asks to move the version that runs in From to To; see requestPromotion.
func (s *Service) RequestPromotion(ctx context.Context, actor core.Actor, in PromotionInput) (Promotion, error) {
	ctx, span := startSpan(ctx, "robotelos.promotion.request", keyAgent.String(in.AgentID), keyEnvironment.String(in.To))
	defer span.End()
	p, err := s.requestPromotion(ctx, actor, in)
	if err != nil {
		finish(span, err)
		return p, err
	}
	span.SetAttributes(keyPromotion.String(p.ID))
	countPromotion(ctx, "requested", p.To)
	return p, nil
}

// ApprovePromotion records an approval; see approvePromotion.
func (s *Service) ApprovePromotion(ctx context.Context, actor core.Actor, id, comment string) (Promotion, error) {
	ctx, span := startSpan(ctx, "robotelos.promotion.approve", keyPromotion.String(id))
	defer span.End()
	p, err := s.approvePromotion(ctx, actor, id, comment)
	if err != nil {
		finish(span, err)
		return p, err
	}
	span.SetAttributes(keyAgent.String(p.AgentID), keyEnvironment.String(p.To))
	countPromotion(ctx, "approved", p.To)
	return p, nil
}

// RejectPromotion records a rejection; see rejectPromotion.
func (s *Service) RejectPromotion(ctx context.Context, actor core.Actor, id, comment string) (Promotion, error) {
	ctx, span := startSpan(ctx, "robotelos.promotion.reject", keyPromotion.String(id))
	defer span.End()
	p, err := s.rejectPromotion(ctx, actor, id, comment)
	if err != nil {
		finish(span, err)
		return p, err
	}
	span.SetAttributes(keyAgent.String(p.AgentID), keyEnvironment.String(p.To))
	countPromotion(ctx, "rejected", p.To)
	return p, nil
}

// CancelPromotion withdraws a waiting promotion; see cancelPromotion.
func (s *Service) CancelPromotion(ctx context.Context, actor core.Actor, id string) (Promotion, error) {
	ctx, span := startSpan(ctx, "robotelos.promotion.cancel", keyPromotion.String(id))
	defer span.End()
	p, err := s.cancelPromotion(ctx, actor, id)
	if err != nil {
		finish(span, err)
		return p, err
	}
	span.SetAttributes(keyAgent.String(p.AgentID), keyEnvironment.String(p.To))
	countPromotion(ctx, "cancelled", p.To)
	return p, nil
}
