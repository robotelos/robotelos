//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// Benchmarks of the delivery path on PostgreSQL (docs/architecture/benchmarks.md). They count
// the statements the application pool sends, because a statement is a round trip and the
// count does not move with the load of the machine. Run them against a database of your
// own, so that a container is not started for every run:
//
//	ROBOTELOS_TEST_DATABASE_URL=postgres://robotelos_test:robotelos_test@127.0.0.1:55432/robotelos_test?sslmode=disable \
//	  go test -tags=integration -run '^$' -bench Postgres -count 3 ./runtime/dataplane/conversations/postgres/

// stmtCounter is a pgx tracer that counts the statements of a pool.
type stmtCounter struct {
	total, begins, notifies atomic.Int64
}

func (c *stmtCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	c.total.Add(1)
	s := strings.ToLower(strings.TrimSpace(d.SQL))
	switch {
	case strings.HasPrefix(s, "begin"):
		c.begins.Add(1)
	case strings.Contains(s, "pg_notify"):
		c.notifies.Add(1)
	}
	return ctx
}

func (c *stmtCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// countingDB opens a pool whose statements are counted.
func countingDB(tb testing.TB, url string, maxConns int, c *stmtCounter) *sql.DB {
	tb.Helper()
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		tb.Fatal(err)
	}
	cfg.Tracer = c
	db := sql.OpenDB(stdlib.GetConnector(*cfg))
	db.SetMaxOpenConns(maxConns)
	tb.Cleanup(func() { _ = db.Close() })
	return db
}

type pgRig struct {
	tb        testing.TB
	ctx       context.Context
	sd        pgtest.Schema
	counter   *stmtCounter
	st        *Store
	srv       *server.Server
	sender    *client.Client
	conv      string
	followers int
	commands  int

	delivered atomic.Int64
	signal    chan struct{}
	reader    *sdkmetric.ManualReader // the metrics of the rig's store
}

// newPgRig starts one server process on a new schema with the given store options, and connects
// followers following clients to one conversation. The server runs no agent turns.
func newPgRig(tb testing.TB, base string, followers int, opts ...Option) *pgRig {
	tb.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	tb.Cleanup(cancel)
	r := &pgRig{tb: tb, ctx: ctx, counter: &stmtCounter{}, followers: followers, signal: make(chan struct{}, 1)}
	r.sd = pgtest.NewSchema(tb, base, pgtest.MigrationsDir(tb))
	r.reader = sdkmetric.NewManualReader()
	opts = append(opts, WithTelemetry(sdkmetric.NewMeterProvider(sdkmetric.WithReader(r.reader)), nil))
	r.st = r.newStore(opts...)
	srv, err := server.New(server.Config{
		Store: r.st, Workers: -1,
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, // the benchmark drives many connections as one principal
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		tb.Fatal(err)
	}
	r.srv = srv
	tb.Cleanup(func() { cancel(); srv.Close() })

	r.sender = r.connect()
	rcp, err := r.sender.CreateConversation(ctx, "create", "mock", "bench")
	if err != nil || rcp.ConversationID == "" {
		tb.Fatalf("create: %+v %v", rcp, err)
	}
	r.conv = rcp.ConversationID
	for i := 0; i < followers; i++ {
		sub, err := r.connect().Subscribe(ctx, r.conv, nil)
		if err != nil {
			tb.Fatal(err)
		}
		go func() {
			for {
				if _, err := sub.Next(ctx); err != nil {
					return
				}
				r.delivered.Add(1)
				select {
				case r.signal <- struct{}{}:
				default:
				}
			}
		}()
	}
	if followers > 0 {
		r.publishOne() // every subscription has reached its first wait
		r.settle()
	}
	return r
}

// newStore opens a store on the schema; its application pool is the counted one.
func (r *pgRig) newStore(opts ...Option) *Store {
	opts = append([]Option{WithWorkerDB(pgtest.OpenDB(r.tb, r.sd.Worker, 4))}, opts...)
	st := New(countingDB(r.tb, r.sd.App, 60, r.counter), opts...)
	r.tb.Cleanup(func() { _ = st.Close() })
	return st
}

func (r *pgRig) connect() *client.Client {
	a, b := transport.Pipe()
	go func() { _ = r.srv.Serve(r.ctx, b, alice) }()
	c := client.New(a)
	r.tb.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(r.ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "bench"}}); err != nil {
		r.tb.Fatal(err)
	}
	return c
}

func (r *pgRig) submit() {
	r.commands++
	if _, err := r.sender.SendText(r.ctx, r.conv, fmt.Sprintf("m%d", r.commands), "x"); err != nil {
		r.tb.Fatal(err)
	}
}

// publishOne commits a message and waits until every follower has it.
func (r *pgRig) publishOne() time.Duration {
	want := r.delivered.Load() + int64(r.followers)
	start := time.Now()
	r.submit()
	timeout := time.NewTimer(30 * time.Second)
	defer timeout.Stop()
	for r.delivered.Load() < want {
		select {
		case <-r.signal:
		case <-timeout.C:
			r.tb.Fatalf("delivery stalled at %d of %d", r.delivered.Load(), want)
		}
	}
	return time.Since(start)
}

// wakeups sums robotelos.listen.wakeups of the rig's store for one source (notify or poll).
func (r *pgRig) wakeups(source string) int64 { return wakeupsOf(r.tb, r.reader, source) }

func wakeupsOf(tb testing.TB, reader *sdkmetric.ManualReader, source string) int64 {
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		tb.Fatal(err)
	}
	var n int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "robotelos.listen.wakeups" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				if v, ok := dp.Attributes.Value("robotelos.source"); ok && v.AsString() == source {
					n += dp.Value
				}
			}
		}
	}
	return n
}

// settle waits until the statements stop, so those that follow the last delivery count.
func (r *pgRig) settle() {
	last, stable := r.counter.total.Load(), 0
	for i := 0; i < 600 && stable < 5; i++ {
		time.Sleep(10 * time.Millisecond)
		if v := r.counter.total.Load(); v == last {
			stable++
		} else {
			last, stable = v, 0
		}
	}
}

// BenchmarkPostgresDelivery is the cost of one committed event with S connections of one
// process following the conversation, with cross-process notification on. The poll is 3 s, a
// safety net that should rarely fire inside the short run; poll-wakeups/event says how often a
// wake-up had to be found by the poll because its notification did not arrive in time.
func BenchmarkPostgresDelivery(b *testing.B) {
	base := pgtest.BaseURL(b)
	for _, subs := range []int{1, 10, 100} {
		b.Run(fmt.Sprintf("subs=%d", subs), func(b *testing.B) {
			b.ReportAllocs()
			r := newPgRig(b, base, subs, WithNotify(pgtest.WithParams(b, base)), WithPollInterval(3*time.Second))
			t0, tx0, n0, p0 := r.counter.total.Load(), r.counter.begins.Load(), r.counter.notifies.Load(), r.wakeups("poll")
			events := 0
			for b.Loop() {
				r.publishOne()
				events++
			}
			b.StopTimer()
			r.settle()
			n := float64(events)
			b.ReportMetric(float64(r.counter.total.Load()-t0)/n, "stmts/event")
			b.ReportMetric(float64(r.counter.begins.Load()-tx0)/n, "txs/event")
			b.ReportMetric(float64(r.counter.notifies.Load()-n0)/n, "notifies/event")
			b.ReportMetric(float64(r.counter.total.Load()-t0)/n/float64(subs), "stmts/event/sub")
			b.ReportMetric(float64(r.wakeups("poll")-p0)/n, "poll-wakeups/event")
		})
	}
}

// BenchmarkPostgresIdle is what S idle subscriptions cost per second: the poll of every
// subscription, with the store's default of 2 s when notification is on. Nothing is
// committed during the window.
func BenchmarkPostgresIdle(b *testing.B) {
	base := pgtest.BaseURL(b)
	const window = 6 * time.Second
	for _, subs := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("subs=%d", subs), func(b *testing.B) {
			r := newPgRig(b, base, subs, WithNotify(pgtest.WithParams(b, base)))
			for b.Loop() {
				r.settle()
				t0, tx0 := r.counter.total.Load(), r.counter.begins.Load()
				time.Sleep(window)
				secs := window.Seconds()
				b.ReportMetric(float64(r.counter.total.Load()-t0)/secs, "stmts/sec")
				b.ReportMetric(float64(r.counter.begins.Load()-tx0)/secs, "txs/sec")
				b.ReportMetric(float64(r.counter.total.Load()-t0)/secs/float64(subs), "stmts/sec/sub")
			}
		})
	}
}

// BenchmarkPostgresUninterestedWakeups counts how often a second process is woken for commits
// in a conversation none of its clients follow. Both processes listen on the one channel.
func BenchmarkPostgresUninterestedWakeups(b *testing.B) {
	base := pgtest.BaseURL(b)
	reader := sdkmetric.NewManualReader()
	r := newPgRig(b, base, 1, WithNotify(pgtest.WithParams(b, base)), WithPollInterval(time.Hour))
	other := r.newStore(WithNotify(pgtest.WithParams(b, base)), WithPollInterval(time.Hour),
		WithTelemetry(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), nil))
	_ = other
	time.Sleep(300 * time.Millisecond) // the listener of the second process is up
	wakeups := func() int64 { return wakeupsOf(b, reader, "notify") }
	before := wakeups()
	events := 0
	for b.Loop() {
		r.publishOne()
		time.Sleep(25 * time.Millisecond) // longer than the 10 ms batch, so each event notifies alone
		events++
	}
	b.StopTimer()
	time.Sleep(200 * time.Millisecond)
	b.ReportMetric(float64(wakeups()-before)/float64(events), "wakeups/event")
}
