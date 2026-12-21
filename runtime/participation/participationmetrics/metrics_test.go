// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationmetrics

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
	"github.com/robotelos/robotelos/runtime/participation"
)

// fakeReader is the database. The method Open of the real Finder is built elsewhere.
type fakeReader struct {
	mu    sync.Mutex
	open  participationstore.Open
	err   error
	hang  bool
	flip  bool // every second read fails
	calls atomic.Int32
	limit atomic.Int64 // the time left of the last context, in nanoseconds
}

func (f *fakeReader) set(open participationstore.Open, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.open, f.err = open, err
}

func (f *fakeReader) Open(ctx context.Context) (participationstore.Open, error) {
	n := f.calls.Add(1)
	if d, ok := ctx.Deadline(); ok {
		f.limit.Store(int64(time.Until(d)))
	}
	f.mu.Lock()
	open, err, hang := f.open, f.err, f.hang
	f.mu.Unlock()
	if f.flip && n%2 == 0 {
		return participationstore.Open{}, errors.New("every second read fails")
	}
	if hang {
		<-ctx.Done()
		return participationstore.Open{}, ctx.Err()
	}
	return open, err
}

type setup struct {
	t      *testing.T
	o      *obstest.Observer
	m      *Metrics
	reader *fakeReader
	logs   *bytes.Buffer
	stop   func() error
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	o := obstest.New(t)
	m, err := New(o.Providers.Meter)
	if err != nil {
		t.Fatal(err)
	}
	s := &setup{t: t, o: o, m: m, reader: &fakeReader{}, logs: &bytes.Buffer{}}
	s.stop, err = m.Watch(s.reader, slog.New(slog.NewTextHandler(s.logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// gauge returns the value of each data point of an int64 gauge, by the value of its first attribute.
func (s *setup) states() map[string]int64 {
	s.t.Helper()
	m, ok := s.o.Metric("robotelos.participation.activations")
	if !ok {
		return nil
	}
	got := map[string]int64{}
	for _, dp := range m.Data.(metricdata.Gauge[int64]).DataPoints {
		v, _ := dp.Attributes.Value(attribute.Key("robotelos.state"))
		got[v.AsString()] = dp.Value
	}
	return got
}

func (s *setup) age() (seconds float64, ok bool) {
	s.t.Helper()
	m, found := s.o.Metric("robotelos.participation.closing.oldest_age")
	if !found {
		return 0, false
	}
	dps := m.Data.(metricdata.Gauge[float64]).DataPoints
	if len(dps) != 1 {
		s.t.Fatalf("%d data points for the age", len(dps))
	}
	return dps[0].Value, true
}

func TestTheGaugesShowEveryStateAlsoWithZero(t *testing.T) {
	s := newSetup(t)
	s.reader.set(participationstore.Open{Reserved: 0, Active: 3, Closing: 2, WrittenOff: 0, OldestClosing: 90 * time.Second}, nil)
	want := map[string]int64{"reserved": 0, "active": 3, "closing": 2, "written_off": 0}
	got := s.states()
	if len(got) != 4 {
		t.Fatalf("states %v, want all four", got)
	}
	for state, n := range want {
		if got[state] != n {
			t.Errorf("%s is %d, want %d", state, got[state], n)
		}
	}
	if age, ok := s.age(); !ok || age != 90 {
		t.Errorf("age %v, %t, want 90", age, ok)
	}
	// With nothing open, the series stay.
	s.reader.set(participationstore.Open{}, nil)
	if got := s.states(); len(got) != 4 {
		t.Errorf("states %v after the last one ended, want all four with zero", got)
	}
	if age, ok := s.age(); !ok || age != 0 {
		t.Errorf("age %v, %t, want zero", age, ok)
	}
}

func TestTheInstrumentsHaveNamesUnitsAndBoundedAttributes(t *testing.T) {
	s := newSetup(t)
	s.reader.set(participationstore.Open{Active: 1}, nil)
	s.m.Sweep().Looked(true)
	s.m.Sweep().Visited(participation.VisitTakenOver)
	s.m.Search().Looked(false)
	s.m.Search().Removed(true)
	for name, unit := range map[string]string{
		"robotelos.participation.activations":        "{activation}",
		"robotelos.participation.closing.oldest_age": "s",
		"robotelos.participation.reads":              "{read}",
		"robotelos.participation.sweep.looks":        "{look}",
		"robotelos.participation.sweep.visits":       "{visit}",
		"robotelos.participation.leftovers.looks":    "{look}",
		"robotelos.participation.leftovers.removals": "{removal}",
	} {
		m, ok := s.o.Metric(name)
		if !ok || m.Unit != unit {
			t.Errorf("%s: found %t, unit %q, want %q", name, ok, m.Unit, unit)
		}
	}
	if bad := s.o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("attributes outside the list: %v", bad)
	}
	if leaks := s.o.Leaks("account", "call-", "rbt-"); len(leaks) != 0 {
		t.Errorf("content in a metric: %v", leaks)
	}
}

func TestTheCountersTellWhatTheSweepAndTheSearchDo(t *testing.T) {
	s := newSetup(t)
	sweep, search := s.m.Sweep(), s.m.Search()
	sweep.Looked(true)
	sweep.Looked(false)
	sweep.Looked(false)
	for _, outcome := range []participation.VisitOutcome{
		participation.VisitCleaned, participation.VisitFailed, participation.VisitNotClaimed, participation.VisitTakenOver,
		participation.VisitTakenOver,
	} {
		sweep.Visited(outcome)
	}
	search.Looked(true)
	search.Removed(false)
	search.Removed(false)
	search.Removed(true)
	for _, c := range []struct {
		name  string
		pairs []string
		want  int64
	}{
		{"robotelos.participation.sweep.looks", []string{"robotelos.result", "ok"}, 1},
		{"robotelos.participation.sweep.looks", []string{"robotelos.result", "error"}, 2},
		{"robotelos.participation.sweep.visits", []string{"robotelos.outcome", "cleaned"}, 1},
		{"robotelos.participation.sweep.visits", []string{"robotelos.outcome", "failed"}, 1},
		{"robotelos.participation.sweep.visits", []string{"robotelos.outcome", "not_claimed"}, 1},
		{"robotelos.participation.sweep.visits", []string{"robotelos.outcome", "taken_over"}, 2},
		{"robotelos.participation.leftovers.looks", []string{"robotelos.result", "ok"}, 1},
		{"robotelos.participation.leftovers.looks", []string{"robotelos.result", "error"}, 0},
		{"robotelos.participation.leftovers.removals", []string{"robotelos.result", "ok"}, 1},
		{"robotelos.participation.leftovers.removals", []string{"robotelos.result", "error"}, 2},
	} {
		if got := s.o.Count(c.name, c.pairs...); got != c.want {
			t.Errorf("%s %v: %d, want %d", c.name, c.pairs, got, c.want)
		}
	}
}

// A failed read leaves a gap and not an old value, and it is counted. The cause is logged at the change, not each time.
func TestAFailedReadLeavesAGapAndIsCountedAndLoggedOnce(t *testing.T) {
	s := newSetup(t)
	s.reader.set(participationstore.Open{Closing: 1, OldestClosing: time.Minute}, nil)
	if len(s.states()) != 4 {
		t.Fatal("the first read did not report")
	}
	s.reader.set(participationstore.Open{}, errors.New("the database is away"))
	for range 3 {
		if got := s.states(); len(got) != 0 {
			t.Fatalf("a failed read reports %v, want a gap", got)
		}
		if age, ok := s.age(); ok {
			t.Fatalf("a failed read reports the age %v", age)
		}
	}
	// Each look at a metric collects, and so reads: the count of failures is the number of reads but the first.
	failed := s.o.Count("robotelos.participation.reads", "robotelos.result", "error")
	if calls := int64(s.reader.calls.Load()); failed < 3 || failed != calls-1 {
		t.Errorf("%d failed reads counted for %d reads, the first of them good", failed, calls)
	}
	if n := s.o.Count("robotelos.participation.reads", "robotelos.result", "ok"); n != 1 {
		t.Errorf("%d good reads counted, want 1", n)
	}
	if n := strings.Count(s.logs.String(), "cannot be counted"); n != 1 || !strings.Contains(s.logs.String(), "the database is away") {
		t.Errorf("the failure is logged %d times, with its cause or not: %s", n, s.logs)
	}
	s.reader.set(participationstore.Open{Active: 1}, nil)
	s.states()
	s.states()
	if n := strings.Count(s.logs.String(), "counted again"); n != 1 {
		t.Errorf("the recovery is logged %d times: %s", n, s.logs)
	}
	s.reader.set(participationstore.Open{}, errors.New("again"))
	s.states()
	if n := strings.Count(s.logs.String(), "cannot be counted"); n != 2 {
		t.Errorf("the second failure is logged %d times in all, want 2", n)
	}
}

// A read that hangs ends at its limit, and the collection still returns, without an error that would drop the export of the process.
func TestAReadThatHangsEndsAtItsLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetup(t)
		s.reader.mu.Lock()
		s.reader.hang = true
		s.reader.mu.Unlock()
		start := time.Now()
		if got := s.states(); len(got) != 0 {
			t.Errorf("a read that hangs reports %v", got)
		}
		if took := time.Since(start); took != readLimit {
			t.Errorf("the collection took %v, want the limit %v", took, readLimit)
		}
		if n := s.o.Count("robotelos.participation.reads", "robotelos.result", "error"); n != int64(s.reader.calls.Load()) || n == 0 {
			t.Errorf("%d failed reads counted for %d reads", n, s.reader.calls.Load())
		}
	})
}

// Two readers of the meter provider can collect at the same time, while the reads fail and work by turns. Each collection makes one
// read, and there is no cache.
func TestTwoCollectionsAtOnce(t *testing.T) {
	one, two := sdkmetric.NewManualReader(), sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(one), sdkmetric.WithReader(two))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	m, err := New(provider)
	if err != nil {
		t.Fatal(err)
	}
	reader := &fakeReader{open: participationstore.Open{Active: 2}, flip: true}
	if _, err := m.Watch(reader, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	const rounds = 20
	var wg sync.WaitGroup
	for _, r := range []sdkmetric.Reader{one, two} {
		wg.Go(func() {
			for range rounds {
				var rm metricdata.ResourceMetrics
				if err := r.Collect(context.Background(), &rm); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if n := reader.calls.Load(); n != 2*rounds {
		t.Errorf("%d reads for %d collections", n, 2*rounds)
	}
}

func TestTheReadHasALimitOfItsOwn(t *testing.T) {
	s := newSetup(t)
	s.states()
	if got := time.Duration(s.reader.limit.Load()); got <= 0 || got > readLimit {
		t.Errorf("the context of the read has %v left, want up to %v", got, readLimit)
	}
}

func TestStopEndsTheReports(t *testing.T) {
	s := newSetup(t)
	s.states()
	before := s.reader.calls.Load()
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if got := s.states(); len(got) != 0 {
		t.Errorf("after stop the gauge reports %v", got)
	}
	if s.reader.calls.Load() != before {
		t.Error("the database was read after stop")
	}
}
