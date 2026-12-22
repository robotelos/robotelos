// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dashboards_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/internal/repo"
	protocoltelemetry "github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"
	usageworker "github.com/robotelos/robotelos/runtime/controlplane/usage/worker"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/goalagent"
	"github.com/robotelos/robotelos/runtime/dataplane/inspect"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/usagegate"
	"github.com/robotelos/robotelos/runtime/dataplane/usagerecord"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/suites/dashboards"
	"github.com/robotelos/robotelos/runtime/participation/participationmetrics"
)

// recorded is what a constructor said about an instrument.
type recorded struct {
	unit string
	kind dashboards.Kind
}

// recorder is a meter provider that records every instrument that is created and does nothing else.
type recorder struct {
	noop.MeterProvider
	got map[string]recorded
}

func (r *recorder) Meter(string, ...metric.MeterOption) metric.Meter { return &meter{r: r} }

type meter struct {
	noop.Meter
	r *recorder
}

func (m *meter) add(name, unit string, k dashboards.Kind) { m.r.got[name] = recorded{unit, k} }

func (m *meter) Int64Counter(n string, o ...metric.Int64CounterOption) (metric.Int64Counter, error) {
	c := metric.NewInt64CounterConfig(o...)
	m.add(n, c.Unit(), dashboards.Counter)
	return noop.Int64Counter{}, nil
}

func (m *meter) Int64UpDownCounter(n string, o ...metric.Int64UpDownCounterOption) (metric.Int64UpDownCounter, error) {
	c := metric.NewInt64UpDownCounterConfig(o...)
	m.add(n, c.Unit(), dashboards.UpDownCounter)
	return noop.Int64UpDownCounter{}, nil
}

func (m *meter) Int64Histogram(n string, o ...metric.Int64HistogramOption) (metric.Int64Histogram, error) {
	c := metric.NewInt64HistogramConfig(o...)
	m.add(n, c.Unit(), dashboards.Histogram)
	return noop.Int64Histogram{}, nil
}

func (m *meter) Int64Gauge(n string, o ...metric.Int64GaugeOption) (metric.Int64Gauge, error) {
	c := metric.NewInt64GaugeConfig(o...)
	m.add(n, c.Unit(), dashboards.Gauge)
	return noop.Int64Gauge{}, nil
}

func (m *meter) Int64ObservableCounter(n string, o ...metric.Int64ObservableCounterOption) (metric.Int64ObservableCounter, error) {
	c := metric.NewInt64ObservableCounterConfig(o...)
	m.add(n, c.Unit(), dashboards.Counter)
	return noop.Int64ObservableCounter{}, nil
}

func (m *meter) Int64ObservableUpDownCounter(n string, o ...metric.Int64ObservableUpDownCounterOption) (metric.Int64ObservableUpDownCounter, error) {
	c := metric.NewInt64ObservableUpDownCounterConfig(o...)
	m.add(n, c.Unit(), dashboards.UpDownCounter)
	return noop.Int64ObservableUpDownCounter{}, nil
}

func (m *meter) Int64ObservableGauge(n string, o ...metric.Int64ObservableGaugeOption) (metric.Int64ObservableGauge, error) {
	c := metric.NewInt64ObservableGaugeConfig(o...)
	m.add(n, c.Unit(), dashboards.Gauge)
	return noop.Int64ObservableGauge{}, nil
}

func (m *meter) Float64Counter(n string, o ...metric.Float64CounterOption) (metric.Float64Counter, error) {
	c := metric.NewFloat64CounterConfig(o...)
	m.add(n, c.Unit(), dashboards.Counter)
	return noop.Float64Counter{}, nil
}

func (m *meter) Float64UpDownCounter(n string, o ...metric.Float64UpDownCounterOption) (metric.Float64UpDownCounter, error) {
	c := metric.NewFloat64UpDownCounterConfig(o...)
	m.add(n, c.Unit(), dashboards.UpDownCounter)
	return noop.Float64UpDownCounter{}, nil
}

func (m *meter) Float64Histogram(n string, o ...metric.Float64HistogramOption) (metric.Float64Histogram, error) {
	c := metric.NewFloat64HistogramConfig(o...)
	m.add(n, c.Unit(), dashboards.Histogram)
	return noop.Float64Histogram{}, nil
}

func (m *meter) Float64Gauge(n string, o ...metric.Float64GaugeOption) (metric.Float64Gauge, error) {
	c := metric.NewFloat64GaugeConfig(o...)
	m.add(n, c.Unit(), dashboards.Gauge)
	return noop.Float64Gauge{}, nil
}

func (m *meter) Float64ObservableCounter(n string, o ...metric.Float64ObservableCounterOption) (metric.Float64ObservableCounter, error) {
	c := metric.NewFloat64ObservableCounterConfig(o...)
	m.add(n, c.Unit(), dashboards.Counter)
	return noop.Float64ObservableCounter{}, nil
}

func (m *meter) Float64ObservableUpDownCounter(n string, o ...metric.Float64ObservableUpDownCounterOption) (metric.Float64ObservableUpDownCounter, error) {
	c := metric.NewFloat64ObservableUpDownCounterConfig(o...)
	m.add(n, c.Unit(), dashboards.UpDownCounter)
	return noop.Float64ObservableUpDownCounter{}, nil
}

func (m *meter) Float64ObservableGauge(n string, o ...metric.Float64ObservableGaugeOption) (metric.Float64ObservableGauge, error) {
	c := metric.NewFloat64ObservableGaugeConfig(o...)
	m.add(n, c.Unit(), dashboards.Gauge)
	return noop.Float64ObservableGauge{}, nil
}

// instrumented are the directories whose constructors catalog calls.
var instrumented = []string{
	"fleet",
	"protocol/telemetry",
	"runtime/controlplane/deploy",
	"runtime/controlplane/fleetsync",
	"runtime/controlplane/usage/worker",
	"runtime/dataplane/capabilities/research",
	"runtime/dataplane/engine",
	"runtime/dataplane/goalagent",
	"runtime/dataplane/inspect",
	"runtime/dataplane/models",
	"runtime/dataplane/usagegate",
	"runtime/dataplane/usagerecord",
	"runtime/participation/participationmetrics",
}

// catalog runs every instrument constructor and returns the series Prometheus will know.
func catalog(t *testing.T) map[string]bool {
	t.Helper()
	r := &recorder{got: map[string]recorded{}}
	if _, err := protocoltelemetry.New(r); err != nil {
		t.Fatal(err)
	}
	p := obs.Providers{Meter: r}
	engine.CreateInstruments(p)
	goalagent.CreateInstruments(p)
	models.CreateInstruments(p)
	inspect.Handler(inspect.Reader{Telemetry: p}, nil)
	fleet.CreateInstruments(r)
	deploy.CreateInstruments(r)
	fleetsync.CreateInstruments(r)
	usageworker.CreateInstruments(r)
	usagerecord.CreateInstruments(p)
	research.CreateInstruments(p)
	usagegate.CreateInstruments(r)
	if _, err := participationmetrics.New(r); err != nil {
		t.Fatal(err)
	}

	// One name of each source, so that a constructor that stopped creating is noticed here.
	for _, n := range []string{
		"robotelos.commands", "robotelos.engine.runs", "robotelos.agent.turns", "robotelos.model.calls",
		"robotelos.inspect.requests", "robotelos.fleet.reconciles", "robotelos.promotions",
		"robotelos.participation.activations", "robotelos.participation.sweep.visits",
	} {
		if _, ok := r.got[n]; !ok {
			t.Errorf("no constructor created %s", n)
		}
	}
	series := map[string]bool{}
	for name, in := range r.got {
		for _, s := range dashboards.SeriesNames(name, in.unit, in.kind) {
			series[s] = true
		}
	}
	return series
}

// A package that creates an instrument and is not part of the catalog would make the check of the
// dashboards refuse its metrics without saying why, so the list is checked against the sources.
func TestTheCatalogCoversEveryPackageThatCreatesInstruments(t *testing.T) {
	creates := regexp.MustCompile(`\.(Int64|Float64)(Observable)?(Counter|UpDownCounter|Histogram|Gauge)\(`)
	root := repo.Path(t)
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != root && (strings.HasPrefix(n, ".") && n != ".." || n == "node_modules" || n == "apps" || n == "ui") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read a source file: %w", err)
		}
		if creates.Match(b) {
			rel, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return fmt.Errorf("name a package: %w", err)
			}
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	if found = slices.Compact(found); !slices.Equal(found, instrumented) {
		t.Errorf("packages that create instruments: %v; the catalog covers %v", found, instrumented)
	}
}
