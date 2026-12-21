// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// served runs serve on parts that a test gives, on the fakes of the rig.
func (r *rig) served(parts ...part) {
	r.t.Helper()
	env := r.environment()
	cfg, problems := loadConfig(env.getenv)
	if len(problems) != 0 {
		r.t.Fatal(problems)
	}
	p, err := build(cfg, env)
	if err != nil {
		r.t.Fatal(err)
	}
	p.upkeep = &upkeep{parts: parts}
	ctx, cancel := context.WithCancel(r.t.Context())
	r.stop = cancel
	r.status = make(chan int, 1)
	go func() { defer p.close(env.log); r.status <- serve(ctx, cfg, env, p) }()
	r.t.Cleanup(cancel)
}

// When a part ends early and another one hangs, readiness is gone at once: not after the stop has finished.
func TestReadinessGoesAwayAtOnceWhenAPartEndsEarly(t *testing.T) {
	r := newRig(t)
	endSweep, release := make(chan struct{}), make(chan struct{})
	r.served(
		part{"sweep", func(context.Context) error { <-endSweep; return nil }},
		part{"search", func(context.Context) error { <-release; return nil }}, // ignores its context, like a hung request
	)
	r.waitReady()
	close(endSweep)
	until(t, "readiness gone", func() bool { return r.get("/readyz") == http.StatusServiceUnavailable })
	select {
	case code := <-r.status:
		t.Fatalf("the process returned (%d) while a part hangs", code)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if code := r.exit(); code != 1 {
		t.Fatalf("exit = %d, want 1; log:\n%s", code, r.log)
	}
}

// Without any setting the process gets to its settings, and says exit 2. The telemetry is set up and flushed on the way.
func TestExecuteWithoutSettingsExitsWithTwo(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	t.Setenv("OTEL_TRACES_EXPORTER", "none")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	if code := Execute(); code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
}

// failingMeter refuses what a test names.
type failingMeter struct {
	noop.Meter
	gauge, register bool
}

func (m failingMeter) Int64ObservableGauge(name string, opts ...metric.Int64ObservableGaugeOption) (metric.Int64ObservableGauge, error) {
	if m.gauge {
		return nil, errors.New("no gauge")
	}
	return m.Meter.Int64ObservableGauge(name, opts...) //nolint:wrapcheck // a fake
}

func (m failingMeter) RegisterCallback(f metric.Callback, o ...metric.Observable) (metric.Registration, error) {
	if m.register {
		return nil, errors.New("no callback")
	}
	return m.Meter.RegisterCallback(f, o...) //nolint:wrapcheck // a fake
}

type failingProvider struct {
	noop.MeterProvider
	meter failingMeter
}

func (p failingProvider) Meter(string, ...metric.MeterOption) metric.Meter { return p.meter }

// A meter that refuses is no wrong setting: the exit status is 1, and the log says what.
func TestAMeterThatRefusesIsExitOne(t *testing.T) {
	for name, c := range map[string]struct {
		meter failingMeter
		say   string
	}{
		"the instruments": {failingMeter{gauge: true}, "the metrics"},
		"the gauges":      {failingMeter{register: true}, "watch the gauges"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			env := r.environment()
			env.meter = failingProvider{meter: c.meter}
			r.status = make(chan int, 1)
			go func() { r.status <- run(t.Context(), env) }()
			if code := r.exit(); code != 1 || !strings.Contains(r.log.String(), c.say) {
				t.Fatalf("exit = %d, want 1 with %q; log:\n%s", code, c.say, r.log)
			}
		})
	}
}

// A pool that does not close cleanly is logged with its name, and the other one is still closed.
func TestAPoolThatFailsToCloseIsNamedInTheLog(t *testing.T) {
	r := newRig(t)
	env := r.environment()
	cfg, _ := loadConfig(env.getenv)
	p, err := build(cfg, env)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.callsDB.PingContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.calls.closeErr = errors.New("close failed")
	p.close(env.log)
	if !strings.Contains(r.log.String(), "pool=calls") {
		t.Errorf("the log does not name the pool:\n%s", r.log)
	}
}
