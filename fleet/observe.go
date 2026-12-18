// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
)

// The agent reports through the OpenTelemetry API only; the process that runs it decides where the
// data goes. Metrics carry small closed sets of attributes (environment, phase, outcome). Agent
// identifiers, generations and revisions go on spans, never on a metric.
const scope = "github.com/robotelos/robotelos/fleet"

const (
	attrRevision    = attribute.Key("robotelos.fleet.revision")
	attrItems       = attribute.Key("robotelos.fleet.items")
	attrAgent       = attribute.Key("robotelos.agent.id")
	attrEnvironment = attribute.Key("robotelos.environment")
	attrGeneration  = attribute.Key("robotelos.rollout.generation")
	attrState       = attribute.Key("robotelos.state")
	attrPhase       = attribute.Key("robotelos.phase")
	attrOutcome     = attribute.Key("robotelos.outcome")
)

// Reconcile fetches the fleet's snapshot, activates what it asks for and reports what happened.
func (a *Agent) Reconcile(ctx context.Context) error {
	ctx, span := otel.Tracer(scope).Start(ctx, "robotelos.fleet.reconcile")
	defer span.End()
	start := time.Now()
	err := a.reconcile(ctx)
	outcome := "ok"
	if err != nil {
		outcome = "error"
		span.RecordError(err)
		span.SetStatus(codes.Error, "reconcile failed")
	}
	span.SetAttributes(attrOutcome.String(outcome))
	meter := otel.Meter(scope)
	if c, cerr := reconciles(meter); cerr == nil {
		c.Add(ctx, 1, metric.WithAttributes(attrOutcome.String(outcome)))
	}
	if h, herr := reconcileDuration(meter); herr == nil {
		h.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attrOutcome.String(outcome)))
	}
	return err
}

// The instruments of the agent, each defined once.
func reconciles(m metric.Meter) (metric.Int64Counter, error) {
	return m.Int64Counter("robotelos.fleet.reconciles", metric.WithDescription("Reconcile passes by outcome.")) //nolint:wrapcheck // the meter's error is passed on as it is; the caller decides
}

func reconcileDuration(m metric.Meter) (metric.Float64Histogram, error) {
	return m.Float64Histogram("robotelos.fleet.reconcile.duration", metric.WithUnit("s"), metric.WithDescription("Duration of a reconcile pass.")) //nolint:wrapcheck // the meter's error is passed on as it is; the caller decides
}

func releasesApplied(m metric.Meter) (metric.Int64Counter, error) {
	return m.Int64Counter("robotelos.fleet.releases.applied", //nolint:wrapcheck // the meter's error is passed on as it is; the caller decides
		metric.WithDescription("Releases the agent tried to activate, by environment and resulting phase."))
}

// CreateInstruments creates the instruments of the agent on mp and records nothing, so that their
// names can be read, for example by a check of dashboards.
func CreateInstruments(mp metric.MeterProvider) {
	m := mp.Meter(scope)
	_, _ = reconciles(m)
	_, _ = reconcileDuration(m)
	_, _ = releasesApplied(m)
	usageInstruments(mp)
}

func countApplied(ctx context.Context, environment, phase string) {
	c, err := releasesApplied(otel.Meter(scope))
	if err != nil {
		return
	}
	c.Add(ctx, 1, metric.WithAttributes(attrEnvironment.String(environment), attrPhase.String(phase)))
}
