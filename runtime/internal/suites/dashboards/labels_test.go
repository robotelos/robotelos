// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dashboards_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/suites/dashboards"
	"github.com/robotelos/robotelos/runtime/participation"
	"github.com/robotelos/robotelos/runtime/participation/participationmetrics"
)

// seen holds, for each series, the label names and the values that the real instruments produced.
type seen map[string]map[string]map[string]bool

func (s seen) add(series string, labels map[string]string) {
	if s[series] == nil {
		s[series] = map[string]map[string]bool{}
	}
	for k, v := range labels {
		if s[series][k] == nil {
			s[series][k] = map[string]bool{}
		}
		s[series][k][v] = true
	}
}

type readerFunc func(context.Context) (participationstore.Open, error)

func (f readerFunc) Open(ctx context.Context) (participationstore.Open, error) { return f(ctx) }

// participationSeen drives the real instruments with every value that the code passes and returns what they report.
func participationSeen(t *testing.T) seen {
	t.Helper()
	reader := metric.NewManualReader()
	m, err := participationmetrics.New(metric.NewMeterProvider(metric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	for _, ok := range []bool{true, false} {
		m.Sweep().Looked(ok)
		m.Search().Looked(ok)
		m.Search().Removed(ok)
	}
	for _, o := range []participation.VisitOutcome{
		participation.VisitCleaned, participation.VisitFailed, participation.VisitNotClaimed, participation.VisitTakenOver,
	} {
		m.Sweep().Visited(o)
	}
	fail := false
	stop, err := m.Watch(readerFunc(func(context.Context) (participationstore.Open, error) {
		if fail {
			return participationstore.Open{}, errors.New("the database does not answer")
		}
		return participationstore.Open{Reserved: 1, Active: 1, Closing: 1, WrittenOff: 1}, nil
	}), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stop() })

	out := seen{}
	for _, f := range []bool{false, true} { // one read that works and one that fails
		fail = f
		var rm metricdata.ResourceMetrics
		if err := reader.Collect(t.Context(), &rm); err != nil {
			t.Fatal(err)
		}
		for _, sm := range rm.ScopeMetrics {
			for _, mt := range sm.Metrics {
				var kind dashboards.Kind
				var sets []metricdata.DataPoint[int64]
				var fsets []metricdata.DataPoint[float64]
				switch d := mt.Data.(type) {
				case metricdata.Sum[int64]:
					kind, sets = dashboards.Counter, d.DataPoints
				case metricdata.Gauge[int64]:
					kind, sets = dashboards.Gauge, d.DataPoints
				case metricdata.Gauge[float64]:
					kind, fsets = dashboards.Gauge, d.DataPoints
				default:
					t.Fatalf("%s: unexpected data %T", mt.Name, mt.Data)
				}
				series := dashboards.SeriesNames(mt.Name, mt.Unit, kind)[0]
				for _, dp := range sets {
					out.add(series, attrs(dp.Attributes.ToSlice()))
				}
				for _, dp := range fsets {
					out.add(series, attrs(dp.Attributes.ToSlice()))
				}
			}
		}
	}
	return out
}

var (
	selector = regexp.MustCompile(`([A-Za-z_:][A-Za-z0-9_:]*)\{([^}]*)\}`)
	matcher  = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\s*(=~|!~|!=|=)\s*"([^"]*)"`)
	grouping = regexp.MustCompile(`\b(?:by|without)\s*\(([^)]*)\)`)
)

// labelProblems names every label name or value of expr that the series do not have.
func labelProblems(expr string, have seen) []string {
	var out []string
	for _, s := range selector.FindAllStringSubmatch(expr, -1) {
		for _, m := range matcher.FindAllStringSubmatch(s[2], -1) {
			values, ok := have[s[1]][m[1]]
			switch {
			case !ok:
				out = append(out, s[1]+" has no label "+m[1])
			case !values[m[3]]:
				out = append(out, s[1]+" never has "+m[1]+"="+m[3])
			}
		}
	}
	for _, g := range grouping.FindAllStringSubmatch(expr, -1) {
		for l := range strings.SplitSeq(g[1], ",") {
			if l = strings.TrimSpace(l); l == "" || l == "le" {
				continue
			}
			found := false
			for _, n := range metricsOf(expr) {
				_, ok := have[n][l]
				found = found || ok
			}
			if !found {
				out = append(out, "no series of the query has the label "+l)
			}
		}
	}
	return out
}

// A label that the instruments do not produce makes a panel empty or a rule that never fires, and nothing says so.
func TestEveryLabelOfAParticipationQueryIsOneThatTheInstrumentsProduce(t *testing.T) {
	have := participationSeen(t)
	for _, n := range dashboards.ParticipationMetrics {
		if have[n] == nil {
			t.Errorf("the instruments reported nothing for %s", n)
		}
	}
	checked := 0
	for _, q := range queries(t) {
		if !strings.Contains(q.Expr, "robotelos_participation_") {
			continue
		}
		checked++
		for _, p := range labelProblems(q.Expr, have) {
			t.Errorf("%s: %s", q.Where, p)
		}
	}
	if checked != 13 {
		t.Errorf("%d participation queries found, want the 7 panels and 6 rules", checked)
	}
}

// Every process reads the gauges from one database, so each reports the same number and a sum would count it once per process.
func TestTheGaugesOfTheParticipationAreNeverAddedUp(t *testing.T) {
	gauges := regexp.MustCompile(`robotelos_participation_(activations|closing_oldest_age_seconds)\b`)
	largest := regexp.MustCompile(`^max( by \([a-z_]+\) )?\(robotelos_participation_(activations|closing_oldest_age_seconds)\)$`)
	checked := 0
	for _, q := range queries(t) {
		if !gauges.MatchString(q.Expr) {
			continue
		}
		checked++
		if !largest.MatchString(q.Expr) {
			t.Errorf("%s: %q does not take the largest value", q.Where, q.Expr)
		}
	}
	if checked != 3 {
		t.Errorf("%d queries of the gauges found, want 2 panels and 1 rule", checked)
	}
}

func TestTheLabelCheckRefusesAMisspelledNameOrValue(t *testing.T) {
	have := participationSeen(t)
	for expr, want := range map[string]int{
		`sum(increase(robotelos_participation_sweep_visits_total{robotelos_outcome="not_claimed"}[5m]))`:                  0,
		`sum(increase(robotelos_participation_sweep_visits_total{robotelos_outcome="not-claimed"}[5m]))`:                  1,
		`sum(increase(robotelos_participation_sweep_visits_total{robotelos_outcom="not_claimed"}[5m]))`:                   1,
		`sum by (robotelos_resut) (rate(robotelos_participation_reads_total[1m]))`:                                        1,
		`sum by (robotelos_result) (rate(robotelos_participation_reads_total{robotelos_result="ok"}[1m]))`:                0,
		`max by (robotelos_state) (robotelos_participation_activations)`:                                                  0,
		`count(last_over_time(robotelos_participation_sweep_looks_total[1d])) unless (sum(x{robotelos_result="ok"}) > 0)`: 1,
	} {
		if got := labelProblems(expr, have); len(got) != want {
			t.Errorf("%s: %v, want %d problems", expr, got, want)
		}
	}
	for _, v := range []string{"reserved", "active", "closing", "written_off"} {
		if !have["robotelos_participation_activations"]["robotelos_state"][v] {
			t.Errorf("the gauge never has the state %s", v)
		}
	}
	if !slices.Equal(sortedKeys(have["robotelos_participation_reads_total"]["robotelos_result"]), []string{"error", "ok"}) {
		t.Error("the reads are not counted with both results")
	}
}

// attrs names the labels the way Prometheus does: dots become underscores.
func attrs(kvs []attribute.KeyValue) map[string]string {
	out := map[string]string{}
	for _, kv := range kvs {
		out[strings.ReplaceAll(string(kv.Key), ".", "_")] = kv.Value.String()
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	k := slices.Sorted(maps.Keys(m))
	return k
}
