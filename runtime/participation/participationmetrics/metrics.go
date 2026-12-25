// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package participationmetrics reports how many assistants in phone calls cannot be proven gone, and since when, and what the sweep and
// the search for leftovers do. It imports only the OpenTelemetry API (docs/architecture/observability.md, principle 1). The process robotelos-participation
// installs it; nothing deploys that process yet.
//
// No attribute names an account, a call, an activation, a resource, a media server or an operator.
package participationmetrics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/participation"
)

const scope = "github.com/robotelos/robotelos/runtime/participation"

// readLimit bounds one read of the gauges. A Prometheus scrape brings no time limit of its own, and a database that hangs must not hold
// the export of the whole process.
const readLimit = 2 * time.Second

// Reader counts the activations that have not ended.
type Reader interface {
	Open(ctx context.Context) (participationstore.Open, error)
}

// Metrics holds the instruments. Its methods are safe for concurrent use.
type Metrics struct {
	meter          metric.Meter
	activations    metric.Int64ObservableGauge
	oldestClosing  metric.Float64ObservableGauge
	reads          metric.Int64Counter
	sweepLooks     metric.Int64Counter
	sweepVisits    metric.Int64Counter
	searchLooks    metric.Int64Counter
	searchRemovals metric.Int64Counter
}

// New creates every instrument.
func New(provider metric.MeterProvider) (*Metrics, error) {
	meter := provider.Meter(scope)
	m := &Metrics{meter: meter}
	var errs []error
	keep := func(err error) { errs = append(errs, err) }
	var err error
	m.activations, err = meter.Int64ObservableGauge("robotelos.participation.activations", metric.WithUnit("{activation}"),
		metric.WithDescription("Open activations of assistants in calls, by state; closing and written_off are not proven gone"))
	keep(err)
	m.oldestClosing, err = meter.Float64ObservableGauge("robotelos.participation.closing.oldest_age", metric.WithUnit("s"),
		metric.WithDescription("How long the oldest closing activation has been closing; zero without one"))
	keep(err)
	counter := func(name, unit, text string) metric.Int64Counter {
		c, err := meter.Int64Counter(name, metric.WithUnit(unit), metric.WithDescription(text))
		keep(err)
		return c
	}
	m.reads = counter("robotelos.participation.reads", "{read}", "Reads of the gauges of this package, by result")
	m.sweepLooks = counter("robotelos.participation.sweep.looks", "{look}", "Looks of the sweep for calls without an owner, by result")
	m.sweepVisits = counter("robotelos.participation.sweep.visits", "{visit}", "Visits of the sweep to a call, by outcome")
	m.searchLooks = counter("robotelos.participation.leftovers.looks", "{look}", "Looks of the search for leftovers, by result")
	m.searchRemovals = counter("robotelos.participation.leftovers.removals", "{removal}", "Requests to remove a leftover, by result")
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("participation metrics: %w", err)
	}
	return m, nil
}

func result(ok bool) attribute.KeyValue {
	if ok {
		return obs.KeyResult.String("ok")
	}
	return obs.KeyResult.String("error")
}

// Sweep returns what a [participation.Sweeper] tells.
func (m *Metrics) Sweep() participation.SweepMetrics { return sweep{m} }

// Search returns what a [participation.Leftovers] tells.
func (m *Metrics) Search() participation.SearchMetrics { return search{m} }

type sweep struct{ m *Metrics }

func (s sweep) Looked(ok bool) {
	s.m.sweepLooks.Add(context.Background(), 1, metric.WithAttributes(result(ok)))
}

func (s sweep) Visited(outcome participation.VisitOutcome) {
	s.m.sweepVisits.Add(context.Background(), 1, metric.WithAttributes(obs.KeyOutcome.String(string(outcome))))
}

type search struct{ m *Metrics }

func (s search) Looked(ok bool) {
	s.m.searchLooks.Add(context.Background(), 1, metric.WithAttributes(result(ok)))
}

func (s search) Removed(ok bool) {
	s.m.searchRemovals.Add(context.Background(), 1, metric.WithAttributes(result(ok)))
}

// Watch makes the two gauges report what reader counts, once for each collection of each reader of the meter provider, with no cache.
// A read that fails reports nothing, so the series show a gap and never an old value, and counts as a read with the result error. The
// cause is logged when reads begin to fail and when they work again, not each time. stop ends the reports.
func (m *Metrics) Watch(reader Reader, log *slog.Logger) (stop func() error, err error) {
	var failing atomic.Bool
	registration, err := m.meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		ctx, cancel := context.WithTimeout(ctx, readLimit)
		defer cancel()
		open, err := reader.Open(ctx)
		m.reads.Add(ctx, 1, metric.WithAttributes(result(err == nil)))
		if err != nil {
			if failing.CompareAndSwap(false, true) {
				log.Error("participation: the open activations cannot be counted; their gauges show a gap", "error", err)
			}
			return nil // an error would keep the other metrics of the process from being exported
		}
		if failing.CompareAndSwap(true, false) {
			log.Info("participation: the open activations are counted again")
		}
		for state, n := range map[string]int64{
			"reserved": open.Reserved, "active": open.Active, "closing": open.Closing, "written_off": open.WrittenOff,
		} {
			o.ObserveInt64(m.activations, n, metric.WithAttributes(obs.KeyState.String(state)))
		}
		o.ObserveFloat64(m.oldestClosing, open.OldestClosing.Seconds())
		return nil
	}, m.activations, m.oldestClosing)
	if err != nil {
		return nil, fmt.Errorf("participation metrics: register the gauges: %w", err)
	}
	return registration.Unregister, nil
}
