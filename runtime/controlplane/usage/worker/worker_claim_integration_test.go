//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/controlplane/usage/worker"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// probeMeter wraps the fake meter, which counts an event id once, and records what the fake hides: every send of an id, the
// sends that overlap, the most calls at once, and whether the forwarder's database sessions hold a transaction during a call.
type probeMeter struct {
	*meteringtest.Meter
	delay   time.Duration
	probe   func(ctx context.Context) // runs at the start of every call, before the fake
	afterOK func(ctx context.Context) // runs after a call the fake accepted

	mu       sync.Mutex
	raw      map[string]int
	inFlight map[string]bool
	overlaps []string
	running  int
	most     int
}

func newProbe(inner *meteringtest.Meter) *probeMeter {
	return &probeMeter{Meter: inner, raw: map[string]int{}, inFlight: map[string]bool{}}
}

func (p *probeMeter) Ingest(ctx context.Context, events []usage.Event) error {
	if p.probe != nil {
		p.probe(ctx)
	}
	p.mu.Lock()
	p.running++
	p.most = max(p.most, p.running)
	for _, e := range events {
		p.raw[e.ID]++
		if p.inFlight[e.ID] {
			p.overlaps = append(p.overlaps, e.ID)
		}
		p.inFlight[e.ID] = true
	}
	p.mu.Unlock()
	if p.delay > 0 {
		time.Sleep(p.delay)
	}
	err := p.Meter.Ingest(ctx, events)
	p.mu.Lock()
	p.running--
	for _, e := range events {
		delete(p.inFlight, e.ID)
	}
	p.mu.Unlock()
	if err == nil && p.afterOK != nil {
		p.afterOK(ctx)
	}
	return err
}

// rowSends is how often the one row of a test, t/1/1, was sent.
func (p *probeMeter) rowSends() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.raw["t/1/1"]
}

// namedControlPool opens a pool as robotelos_control whose sessions carry an application name of their own, so that
// pg_stat_activity tells them apart from every other session of the same login.
func namedControlPool(t *testing.T, f *fixture, name string) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(f.s.Env.Schema.Control)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["application_name"] = name
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func (f *fixture) forwarder(t *testing.T, pool *pgxpool.Pool, m usage.Meter, clock func() time.Time, opts ...worker.Option) *worker.Worker {
	t.Helper()
	if pool == nil {
		pool = f.s.Env.Control
	}
	w, err := worker.New(pool, m, nil, append([]worker.Option{worker.WithClock(clock)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// ready provisions the customer of the fixture's account and the meter's definitions.
func (f *fixture) ready(t *testing.T) {
	t.Helper()
	if err := f.w.Once(f.s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) expireClaims() {
	f.s.Env.Exec(`UPDATE usage_inbox SET claim_until = now() - interval '1 second' WHERE claim_until IS NOT NULL`)
}

// No session of the forwarder holds a transaction while the meter is called: not for the batch, and not for the sends one
// event at a time after the meter refused the batch.
func TestNoTransactionIsOpenWhileTheMeterIsCalled(t *testing.T) {
	f := newFixture(t)
	f.ready(t)
	for _, k := range []string{"t/1/1", "t/1/2", "t/1/3"} {
		f.inbox(t, k, f.tn.Account.ID, 1000, "ok")
	}
	f.meter.Reject = map[string]bool{"t/1/2": true}
	app := fmt.Sprintf("usage-forwarder-%d", time.Now().UnixNano())
	pool := namedControlPool(t, f, app)
	var mu sync.Mutex
	var calls, seen, idle int64
	p := newProbe(f.meter)
	p.probe = func(context.Context) {
		var all, inTx int64
		if err := f.s.Env.Admin.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE state LIKE 'idle in transaction%')
			FROM pg_stat_activity WHERE application_name = $1`, app).Scan(&all, &inTx); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		calls++
		seen += all
		idle += inTx
	}
	w := f.forwarder(t, pool, p, func() time.Time { return f.now })
	if n, err := w.Forward(f.s.Env.Ctx()); err != nil || n != 2 {
		t.Fatalf("forward = %d, %v; want the two valid events", n, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls < 4 {
		t.Fatalf("%d meter calls, want the batch and three single events", calls)
	}
	if seen == 0 {
		t.Fatal("no session of the forwarder's pool was visible: the check proves nothing")
	}
	if idle != 0 {
		t.Fatalf("a session of the forwarder was idle in a transaction during %d meter calls", idle)
	}
}

// A forwarder that dies after the meter accepted its batch and before it recorded the result keeps its claim until the claim
// ends: no other forwarder sends the rows before that. Then the next forwarder sends them again, and the meter counts them once.
func TestAForwarderThatDiesAfterTheSendHandsItsRowsOnWhenItsClaimEnds(t *testing.T) {
	f := newFixture(t)
	f.ready(t)
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	dying := newProbe(f.meter)
	dying.afterOK = func(context.Context) { runtime.Goexit() } // the process ends between the send and the record
	a := f.forwarder(t, nil, dying, func() time.Time { return f.now })
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = a.Forward(f.s.Env.Ctx())
	}()
	<-done
	if dying.rowSends() != 1 {
		t.Fatalf("the dying forwarder sent the row %d times, want once", dying.rowSends())
	}
	if f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE claim_token IS NOT NULL AND forwarded_at IS NULL`) != 1 {
		t.Fatal("the row is not left claimed and unforwarded")
	}
	next := newProbe(f.meter)
	b := f.forwarder(t, nil, next, func() time.Time { return f.now })
	if n, err := b.Forward(f.s.Env.Ctx()); err != nil || n != 0 || next.rowSends() != 0 {
		t.Fatalf("forward = %d, %v, %d sends; a claim that has not ended must not be taken", n, err, next.rowSends())
	}
	f.expireClaims()
	if n, err := b.Forward(f.s.Env.Ctx()); err != nil || n != 1 {
		t.Fatalf("forward after the claim ended = %d, %v; want the row sent again", n, err)
	}
	if next.rowSends() != 1 {
		t.Fatalf("the next forwarder sent the row %d times, want once", next.rowSends())
	}
	counted := 0
	for _, e := range f.meter.Ingested {
		if e.ID == "t/1/1" {
			counted++
		}
	}
	if counted != 1 {
		t.Fatalf("the meter counted the event %d times, want once", counted)
	}
	if f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE forwarded_at IS NOT NULL AND claim_token IS NULL AND claim_until IS NULL`) != 1 {
		t.Fatal("the row is not marked forwarded with its claim cleared")
	}
}

// Two forwarders that run at once never have the same row in flight, and each row is sent once.
func TestTwoForwardersNeverSendTheSameRowAtOnce(t *testing.T) {
	f := newFixture(t)
	f.ready(t)
	for i := range 40 {
		f.inbox(t, fmt.Sprintf("k/%02d", i), f.tn.Account.ID, 1000, "ok")
	}
	p := newProbe(f.meter)
	p.delay = 30 * time.Millisecond
	ws := []*worker.Worker{
		f.forwarder(t, nil, p, func() time.Time { return f.now }, worker.WithBatch(10)),
		f.forwarder(t, nil, p, func() time.Time { return f.now }, worker.WithBatch(10)),
	}
	errs := make(chan error, len(ws))
	for _, w := range ws {
		go func() { errs <- w.Once(f.s.Env.Ctx()) }()
	}
	for range ws {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.overlaps) > 0 {
		t.Fatalf("rows in flight at two forwarders at once: %v", p.overlaps)
	}
	for id, n := range p.raw {
		if n != 1 {
			t.Errorf("%s was sent %d times, want once", id, n)
		}
	}
	if len(p.raw) != 40 || f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE forwarded_at IS NOT NULL`) != 40 {
		t.Fatalf("%d rows sent, want 40 sent and forwarded", len(p.raw))
	}
}

// stall makes a probe stop after a send the meter accepted, until release is closed; sent is closed when it stops.
func stall(p *probeMeter) (sent, release chan struct{}) {
	sent, release = make(chan struct{}), make(chan struct{})
	var once sync.Once
	p.afterOK = func(ctx context.Context) {
		once.Do(func() { close(sent) })
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	return sent, release
}

type forwardResult struct {
	n   int
	err error
}

func forwardInBackground(ctx context.Context, w *worker.Worker) <-chan forwardResult {
	out := make(chan forwardResult, 1)
	go func() {
		n, err := w.Forward(ctx)
		out <- forwardResult{n, err}
	}()
	return out
}

// A forwarder that stalled past the end of its claim and records late changes nothing: not while the forwarder that took the
// rows over still holds them, and not after it recorded. The late one reports the claim as lost.
func TestALateRecordOfAClaimThatWasTakenOverChangesNothing(t *testing.T) {
	f := newFixture(t)
	f.ready(t)
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	var logged bytes.Buffer
	var logMu sync.Mutex
	pa := newProbe(f.meter)
	aSent, aRelease := stall(pa)
	aTime := f.now
	a := f.forwarder(t, nil, pa, func() time.Time { return aTime }, worker.WithLogger(slog.New(slog.NewTextHandler(lockedWriter{&logMu, &logged}, nil))))
	aDone := forwardInBackground(f.s.Env.Ctx(), a)
	<-aSent
	f.expireClaims()

	pb := newProbe(f.meter)
	bSent, bRelease := stall(pb)
	bTime := f.now.Add(time.Minute)
	b := f.forwarder(t, nil, pb, func() time.Time { return bTime })
	bDone := forwardInBackground(f.s.Env.Ctx(), b)
	<-bSent
	token := platformtest.Value[string](f.s.Env, `SELECT claim_token FROM usage_inbox WHERE source_key = 't/1/1'`)

	close(aRelease) // the first forwarder records while the second holds the rows
	if r := <-aDone; r.n != 0 {
		t.Fatalf("the late forwarder recorded %d rows (%v), want none", r.n, r.err)
	}
	if f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE source_key = 't/1/1' AND claim_token = $1 AND forwarded_at IS NULL AND attempts = 0`, token) != 1 {
		t.Fatal("the late record changed a row that another forwarder holds")
	}
	close(bRelease)
	if r := <-bDone; r.n != 1 || r.err != nil {
		t.Fatalf("the second forwarder = %d, %v; want its row recorded", r.n, r.err)
	}
	if got := platformtest.Value[time.Time](f.s.Env, `SELECT forwarded_at FROM usage_inbox WHERE source_key = 't/1/1'`); !got.Equal(bTime) {
		t.Fatalf("forwarded_at = %v, want the second forwarder's %v", got, bTime)
	}
	logMu.Lock()
	defer logMu.Unlock()
	if !strings.Contains(logged.String(), "claim of rows ended") {
		t.Fatalf("the lost claim was not reported: %s", logged.String())
	}
}

// A replica of an older version ignores claims and may forward a claimed row. The claim's owner then leaves the row as that
// replica recorded it.
func TestARowForwardedByAnotherReplicaDuringAClaimKeepsThatResult(t *testing.T) {
	f := newFixture(t)
	f.ready(t)
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	p := newProbe(f.meter)
	sent, release := stall(p)
	w := f.forwarder(t, nil, p, func() time.Time { return f.now.Add(time.Hour) })
	done := forwardInBackground(f.s.Env.Ctx(), w)
	<-sent
	f.s.Env.Exec(`UPDATE usage_inbox SET forwarded_at = $1 WHERE source_key = 't/1/1'`, f.now) // the older replica's write
	close(release)
	if r := <-done; r.n != 0 {
		t.Fatalf("forward = %d, %v; want nothing recorded", r.n, r.err)
	}
	if got := platformtest.Value[time.Time](f.s.Env, `SELECT forwarded_at FROM usage_inbox WHERE source_key = 't/1/1'`); !got.Equal(f.now) {
		t.Fatalf("forwarded_at = %v, want the other replica's %v", got, f.now)
	}
}

// What the meter accepted is recorded even when the pass is cancelled right after the send, so it is not sent again for nothing.
func TestWhatTheMeterAcceptedIsRecordedWhenThePassIsCancelled(t *testing.T) {
	f := newFixture(t)
	f.ready(t)
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	ctx, cancel := context.WithCancel(f.s.Env.Ctx())
	defer cancel()
	p := newProbe(f.meter)
	p.afterOK = func(context.Context) { cancel() }
	w := f.forwarder(t, nil, p, func() time.Time { return f.now })
	if n, err := w.Forward(ctx); n != 1 || err != nil {
		t.Fatalf("forward = %d, %v; want the accepted row recorded", n, err)
	}
	if f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE forwarded_at IS NOT NULL AND claim_token IS NULL`) != 1 {
		t.Fatal("the accepted row was not recorded")
	}
}

// After the meter refused a batch, the events are sent one at a time, never more at once than the bound, and the refused one
// goes through the rejection path as before.
func TestTheSingleSendsAfterARefusedBatchRunInParallelWithinTheBound(t *testing.T) {
	f := newFixture(t)
	f.ready(t)
	for i := range 6 {
		f.inbox(t, fmt.Sprintf("t/1/%d", i), f.tn.Account.ID, 1000, "ok")
	}
	f.meter.Reject = map[string]bool{"t/1/3": true}
	p := newProbe(f.meter)
	p.delay = 50 * time.Millisecond
	w := f.forwarder(t, nil, p, func() time.Time { return f.now }, worker.WithParallelism(2))
	if n, err := w.Forward(f.s.Env.Ctx()); err != nil || n != 5 {
		t.Fatalf("forward = %d, %v; want the five valid events", n, err)
	}
	p.mu.Lock()
	most := p.most
	p.mu.Unlock()
	if most != 2 {
		t.Fatalf("%d sends at once, want the bound of 2 reached and never passed", most)
	}
	if platformtest.Value[int64](f.s.Env, `SELECT rejections FROM usage_inbox WHERE source_key = 't/1/3' AND forwarded_at IS NULL AND claim_token IS NULL`) != 1 {
		t.Fatal("the refused row was not held as a rejection with its claim cleared")
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}
