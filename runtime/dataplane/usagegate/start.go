// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagegate

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

// DefaultMaxAge is how old a state may be before the gate stops trusting it. The control plane renews it every few seconds; ten
// minutes tolerate a restart or a short outage of the control plane or of the fleet agent.
const DefaultMaxAge = 10 * time.Minute

// Start returns a Table that a background loader keeps current from the reader until the returned stop function is called. The
// age of the state is exported as robotelos.usage.gate.state_age, so a feed that stopped can raise an alert: the gate fails open
// then, by design (Q13), and only the alert tells anyone.
func Start(r stateReader, maxAge time.Duration, log *slog.Logger) (*Table, func()) {
	if log == nil {
		log = slog.Default()
	}
	t := New(maxAge)
	unregister := registerAge(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	loader := &Loader{Source: FromStore(r), Table: t, OnError: func(err error) {
		log.Warn("usage gate: the limit state could not be read; keeping the last one", "error", err)
	}}
	go func() {
		defer close(done)
		_ = loader.Run(ctx) // returns when the context ends
	}()
	return t, func() { cancel(); <-done; unregister() }
}

// CreateInstruments creates the gate's instruments on mp, so that the catalog of metrics can be checked against the code.
func CreateInstruments(mp metric.MeterProvider) {
	_, _ = ageGauge(mp.Meter("github.com/robotelos/robotelos/runtime/usagegate"))
}

func ageGauge(m metric.Meter) (metric.Float64ObservableGauge, error) {
	g, err := m.Float64ObservableGauge("robotelos.usage.gate.state_age",
		metric.WithDescription("Seconds since the control plane computed the limit state the gate refuses on; before the first state, since the gate started"),
		metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create the state age gauge: %w", err)
	}
	return g, nil
}

func registerAge(t *Table) func() {
	m := otel.GetMeterProvider().Meter("github.com/robotelos/robotelos/runtime/usagegate")
	g, err := ageGauge(m)
	if err != nil {
		return func() {}
	}
	reg, err := m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		age, _ := t.Age()
		o.ObserveFloat64(g, age.Seconds())
		return nil
	}, g)
	if err != nil {
		return func() {}
	}
	return func() { _ = reg.Unregister() }
}
