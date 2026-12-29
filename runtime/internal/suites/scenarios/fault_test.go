//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proc"
	"github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/faultkit/record"
	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Phase 1 of the fault-injection strategy (docs/architecture/fault-injection-strategy.md):
// the engine's own commit boundaries under fault. The single crashes (after the
// intent, after the dispatch, during planning) are scenarios S1 above. These tests
// add what those cannot show: an engine that is frozen and wakes up after another
// has taken its run (fencing), a decision made on facts that changed (fact_seq), a
// commit whose acknowledgement is lost, a refused commit, backends terminated by the
// database, and a real process killed with SIGKILL.

const (
	faultAccount = "acct_1"
	faultText    = "Book a table for two at 19:00"
)

// faultRig is a schema with one submitted run and the fakes around the engine.
type faultRig struct {
	t       *testing.T
	ctx     context.Context
	base    string // the database server of this test binary (pgtest.Run)
	sch     pgtest.Schema
	admin   *sql.DB
	model   *ScriptedModel
	rest    *Restaurant
	report  *reportRecorder
	policy  *AllowAll
	catalog Catalog
	runID   string
	watcher *engineWatcher
	stops   []func()
	lease   time.Duration // the engines' lease; short by default so a stopped one is replaced quickly
}

// reportRecorder is the provider of the conversation.post capability: it records
// the calls and has nothing else to do.
type reportRecorder struct{ n atomic.Int32 }

func (r *reportRecorder) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	r.n.Add(1)
	return json.RawMessage(`{}`), nil
}

func (r *reportRecorder) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func newFaultRig(t *testing.T, catalog Catalog) *faultRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	base := pgtest.BaseURL(t)
	sch := pgtest.NewDatabase(t, base, pgtest.MigrationsDir(t))
	r := &faultRig{
		t: t, ctx: ctx, base: base, sch: sch, admin: pgtest.OpenDB(t, sch.Admin, 4),
		model: NewScriptedModel(ReserveProposal), rest: &Restaurant{}, report: &reportRecorder{},
		policy: &AllowAll{}, catalog: catalog, lease: 300 * time.Millisecond,
	}
	id, _, err := engine.Submit(ctx, pgtest.OpenDB(t, sch.App, 2), engine.Request{
		AccountID: faultAccount, ConversationID: "conv_fault", TriggerEventID: "evt_fault", AgentID: "concierge", Text: faultText,
	})
	if err != nil {
		t.Fatal(err)
	}
	r.runID = id
	r.watcher = watchEngine(t, r.admin) // the engine's invariants, checked while the test runs and at its end
	return r
}

func (r *faultRig) providers(restaurant engine.Provider) map[string]engine.Provider {
	return map[string]engine.Provider{"restaurant.reserve": restaurant, engine.ReportCapability: r.report}
}

// engine builds an engine process. The lease is short so a stopped one is replaced
// within a fraction of a second.
func (r *faultRig) engine(owner string, db *sql.DB, hooks engine.Hooks, restaurant engine.Provider) *engine.Engine {
	r.t.Helper()
	e, err := engine.New(engine.Config{
		DB: db, Owner: owner, Lease: r.lease, Poll: 25 * time.Millisecond, AbandonPoll: 25 * time.Millisecond,
		Model: r.model, Catalog: r.catalog, Policy: r.policy, Providers: r.providers(restaurant), Hooks: hooks,
		Progress: engine.ProgressPolicy{Off: true}, Logger: slog.New(slog.NewTextHandler(debugSink(), nil)),
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return e
}

func debugSink() io.Writer {
	if os.Getenv("FAULT_DEBUG") != "" {
		return os.Stderr
	}
	return io.Discard
}

// run starts the engine until the test ends and returns its result channel.
func (r *faultRig) run(e *engine.Engine) <-chan error {
	done := make(chan error, 1)
	finished := make(chan struct{})
	ctx, cancel := context.WithCancel(r.ctx)
	r.t.Cleanup(cancel)
	r.stops = append(r.stops, func() { cancel(); <-finished })
	go func() { done <- e.Run(ctx); close(finished) }()
	return done
}

// stopEngines ends every engine this rig started and waits until none is running.
func (r *faultRig) stopEngines() {
	for _, stop := range r.stops {
		stop()
	}
	r.stops = nil
}

func (r *faultRig) engineDB() *sql.DB { return pgtest.OpenDB(r.t, r.sch.Engine, 4) }

func (r *faultRig) str(q string) string {
	r.t.Helper()
	var s sql.NullString
	if err := r.admin.QueryRowContext(r.ctx, q).Scan(&s); err != nil {
		r.t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

func (r *faultRig) status() string { return r.str(`SELECT status FROM robotelos_engine_runs`) }

func (r *faultRig) capState() string {
	return r.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`)
}

func (r *faultRig) attempt() string {
	return r.str(`SELECT attempt::text FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`)
}

func (r *faultRig) waitStatus(want string) {
	r.t.Helper()
	defer func() {
		if r.t.Failed() {
			r.t.Logf("run: status=%s epoch=%s owner=%q lease_until=%s wake_at=%s fact_seq=%s ops=%s", r.status(),
				r.str(`SELECT epoch::text FROM robotelos_engine_runs`), r.str(`SELECT owner FROM robotelos_engine_runs`),
				r.str(`SELECT lease_until::text FROM robotelos_engine_runs`), r.str(`SELECT wake_at::text FROM robotelos_engine_runs`),
				r.str(`SELECT fact_seq::text FROM robotelos_engine_runs`),
				r.str(`SELECT string_agg(op_key || '=' || state || '/' || attempt, ', ') FROM robotelos_engine_operations`))
		}
	}()
	wait.Eventually(r.t, "the run to be "+want, 30*time.Second, func() bool { return r.status() == want })
}

// requireDoneOnce asserts what every variant must reach: the run completed, every
// Operation succeeded, and the reservation took effect once.
func (r *faultRig) requireDoneOnce() {
	r.t.Helper()
	r.waitStatus("COMPLETED")
	if got := r.str(`SELECT count(*) FILTER (WHERE state <> 'SUCCEEDED')::text FROM robotelos_engine_operations`); got != "0" {
		r.t.Errorf("%s operations did not succeed", got)
	}
	if n, _ := r.rest.Counts(); n != 1 {
		r.t.Errorf("%d reservations took effect, want exactly 1", n)
	}
}

// providerTables creates the shared provider's tables.
func (r *faultRig) providerTables() {
	r.t.Helper()
	for _, q := range []string{
		`CREATE TABLE fault_bookings (idem_key text PRIMARY KEY, result json NOT NULL)`,
		`CREATE TABLE fault_invocations (n bigserial PRIMARY KEY, idem_key text NOT NULL)`,
	} {
		if _, err := r.admin.ExecContext(r.ctx, q); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *faultRig) evidence() {
	record.KeepOnFailure(r.t, func() map[string][]byte {
		out := map[string][]byte{}
		rows, err := r.admin.QueryContext(context.Background(), `SELECT op_key, state, attempt, dispatch_epoch, error FROM robotelos_engine_operations ORDER BY op_key`)
		if err == nil {
			var sb strings.Builder
			for rows.Next() {
				var k, s, e string
				var a, d int
				if rows.Scan(&k, &s, &a, &d, &e) == nil {
					fmt.Fprintf(&sb, "%s state=%s attempt=%d dispatch_epoch=%d error=%q\n", k, s, a, d, e)
				}
			}
			_ = rows.Close()
			out["operations.txt"] = []byte(sb.String())
		}
		out["run.txt"] = []byte(fmt.Sprintf("status=%s epoch=%s fact_seq=%s progress=%s pause=%q",
			r.str(`SELECT status FROM robotelos_engine_runs`), r.str(`SELECT epoch::text FROM robotelos_engine_runs`),
			r.str(`SELECT fact_seq::text FROM robotelos_engine_runs`), r.str(`SELECT progress_version::text FROM robotelos_engine_runs`),
			r.str(`SELECT pause_reason FROM robotelos_engine_runs`)))
		return out
	})
}

// crashAfterDispatch makes an engine die once after its first capability call.
func crashAfterDispatch() engine.Hooks {
	var once sync.Once
	return engine.Hooks{AfterDispatch: func(key string) error {
		var err error
		if strings.HasPrefix(key, "c/") {
			once.Do(func() { err = engine.ErrCrash })
		}
		return err
	}}
}

// forgetful is a provider whose evidence is gone: Lookup never finds anything. The
// first Lookup can be held (a stalled engine) and reports through started; onLookup
// runs on every call. Invoke is the restaurant's.
type forgetful struct {
	*Restaurant
	started chan struct{} // closed on the first Lookup; nil for none
	release chan struct{} // the first Lookup waits for it; nil for no wait
	once    sync.Once
	lookups atomic.Int32
	onFirst func()
}

func (f *forgetful) Lookup(ctx context.Context, _ engine.Call) (json.RawMessage, bool, error) {
	f.lookups.Add(1)
	first := false
	f.once.Do(func() { first = true })
	if first {
		if f.onFirst != nil {
			f.onFirst()
		}
		if f.started != nil {
			close(f.started)
		}
		if f.release != nil {
			select {
			case <-f.release:
			case <-ctx.Done():
			}
		}
	}
	return nil, false, nil
}

// An engine that stopped (no heartbeat) and wakes up after another has taken the
// run must not change it: its commit is fenced by the epoch. Without the fence it
// would put a finished Operation back to AUTHORIZED and have it sent again.
func TestEngineFrozenPastItsLeaseIsFenced(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	f := &forgetful{Restaurant: r.rest, started: make(chan struct{}), release: make(chan struct{})}

	// Epoch 1 sends the reservation and dies before it records the result.
	crashed := r.run(r.engine("engine-A", r.engineDB(), crashAfterDispatch(), f))
	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v, want the simulated crash", err)
	}
	if n, _ := r.rest.Counts(); n != 1 {
		t.Fatalf("the reservation should have happened before the crash, got %d", n)
	}

	// Epoch 2 takes the run, marks the Operation UNKNOWN and asks for evidence. Its
	// Lookup stalls: this engine is frozen at the point between reading and committing.
	zombie := r.run(r.engine("engine-Z", r.engineDB(), engine.Hooks{}, f))
	select {
	case <-f.started:
	case <-time.After(20 * time.Second):
		t.Fatal("engine Z never asked for evidence")
	}

	// Its lease runs out; epoch 3 takes the run and finishes it. (The provider has no
	// evidence, so the retry-safe Operation is sent again under the same key.)
	r.run(r.engine("engine-B", r.engineDB(), engine.Hooks{}, f))
	r.requireDoneOnce()
	if got := r.capState(); got != "SUCCEEDED" {
		t.Fatalf("the Operation is %s before the frozen engine wakes up, want SUCCEEDED", got)
	}

	// The frozen engine wakes with a decision it computed under epoch 2: UNKNOWN
	// without evidence and retry-safe, so back to AUTHORIZED. The fence must refuse it.
	close(f.release)
	select {
	case err := <-zombie:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Logf("engine Z ended with %v", err)
		}
	default:
	}
	wait.Consistently(t, "the finished Operation to stay finished after the frozen engine woke", 1500*time.Millisecond, func() bool {
		return r.capState() == "SUCCEEDED" && r.status() == "COMPLETED"
	})
	if _, inv := r.rest.Counts(); inv != 2 {
		t.Errorf("the provider was called %d times, want 2 (the first epoch, and the retry of epoch 3), not a third", inv)
	}
	if got := r.attempt(); got != "2" {
		t.Errorf("attempt %s, want 2", got)
	}
}

// heldInvoke is the restaurant whose first call takes effect and then does not return
// until released: an engine that is slow to learn the outcome of its own call.
type heldInvoke struct {
	*Restaurant
	started chan struct{} // closed once the first call has taken effect
	release chan struct{}
	once    sync.Once
}

func (h *heldInvoke) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	res, err := h.Restaurant.Invoke(ctx, c)
	first := false
	h.once.Do(func() { first = true })
	if first {
		close(h.started)
		select {
		case <-h.release:
		case <-ctx.Done():
			return nil, fmt.Errorf("held invoke: %w", ctx.Err())
		}
	}
	return res, err
}

// An engine takes over a run whose lease ran out and reads the Operation as DISPATCHING.
// Before it acts, the first engine records the success. The second one holds the right
// epoch and a stale view: it must not change the succeeded Operation or send it again.
func TestAStaleEngineNeverChangesASucceededOperation(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()

	// Every change of a succeeded Operation is written down by the database itself, so
	// that a state which is left and reached again cannot go unseen.
	for _, q := range []string{
		`CREATE TABLE fault_left_succeeded (n bigserial PRIMARY KEY, state text NOT NULL, attempt int NOT NULL)`,
		fmt.Sprintf(`CREATE FUNCTION fault_note_left_succeeded() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$
			BEGIN
				INSERT INTO %s.fault_left_succeeded (state, attempt) VALUES (NEW.state, NEW.attempt);
				RETURN NULL;
			END $$`, r.sch.Name),
		`CREATE TRIGGER fault_note_left_succeeded AFTER UPDATE ON robotelos_engine_operations
			FOR EACH ROW WHEN (OLD.state = 'SUCCEEDED') EXECUTE FUNCTION fault_note_left_succeeded()`,
	} {
		if _, err := r.admin.ExecContext(r.ctx, q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	held := &heldInvoke{Restaurant: r.rest, started: make(chan struct{}), release: make(chan struct{})}
	x := r.engine("engine-X", r.engineDB(), engine.Hooks{}, held)
	y := r.engine("engine-Y", r.engineDB(), engine.Hooks{}, &forgetful{Restaurant: r.rest})

	ctx, cancel := context.WithCancel(r.ctx)
	var engines sync.WaitGroup
	var lock *sql.Tx
	releaseX := sync.OnceFunc(func() { close(held.release) })
	t.Cleanup(func() {
		if lock != nil {
			_ = lock.Rollback() // a second rollback only returns sql.ErrTxDone
		}
		releaseX()
		cancel()
		engines.Wait()
	})
	runOnce := func(e *engine.Engine) <-chan error {
		done := make(chan error, 1)
		engines.Go(func() {
			_, err := e.RunOnce(ctx)
			done <- err
		})
		return done
	}
	finish := func(name string, done <-chan error) {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s did not return", name)
		}
	}

	xDone := runOnce(x)
	select {
	case <-held.started:
	case err := <-xDone:
		t.Fatalf("engine X returned before it called the provider: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("engine X never called the provider")
	}
	wait.Eventually(t, "the lease of engine X to run out", 10*time.Second, func() bool {
		return r.str(`SELECT (lease_until < now())::text FROM robotelos_engine_runs`) == "true"
	})

	// Hold engine Y between its read of the Operations and its decision: loading the
	// approvals comes after, and it reads the table locked here.
	var err error
	lock, err = r.admin.BeginTx(r.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var locker int
	if err := lock.QueryRowContext(r.ctx, `SELECT pg_backend_pid()`).Scan(&locker); err != nil {
		t.Fatal(err)
	}
	if _, err := lock.ExecContext(r.ctx, `LOCK TABLE robotelos_engine_waits IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	yDone := runOnce(y)
	wait.Eventually(t, "engine Y to wait for the locked table", 20*time.Second, func() bool {
		return r.str(fmt.Sprintf(`SELECT count(*)::text FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND %d = ANY(pg_blocking_pids(pid)) AND query LIKE '%%robotelos_engine_waits%%'`, locker)) == "1"
	})
	if got := r.capState(); got != "DISPATCHING" {
		t.Fatalf("the Operation is %s when engine Y has read it, want DISPATCHING", got)
	}

	// Engine X learns the outcome and records it; recording does not read the locked table.
	releaseX()
	wait.Eventually(t, "engine X to record the success", 20*time.Second, func() bool { return r.capState() == "SUCCEEDED" })

	if err := lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	finish("engine Y", yDone)
	finish("engine X", xDone)

	if got := r.str(`SELECT coalesce(string_agg(state || '/' || attempt, ', ' ORDER BY n), '') FROM fault_left_succeeded`); got != "" {
		t.Errorf("the succeeded Operation was changed afterwards, to (state/attempt): %s", got)
	}
	if got := r.capState(); got != "SUCCEEDED" {
		t.Errorf("the Operation is %s, want SUCCEEDED", got)
	}
	if got := r.attempt(); got != "1" {
		t.Errorf("attempt %s, want 1", got)
	}
	if _, inv := r.rest.Counts(); inv != 1 {
		t.Errorf("the provider was called %d times, want 1: a succeeded Operation is never sent again", inv)
	}
}

// A decision is bound to the facts it read. When a fact arrives while the decision is
// being made, the commit is refused and the decision is made again from the new state.
// Here the capability cannot be repeated and the provider has no evidence, so the
// right decision is to pause, and nothing is sent again.
func TestDecisionOnSupersededFactsIsMadeAgain(t *testing.T) {
	catalog := RestaurantCatalog()
	reserve := catalog["restaurant.reserve"]
	reserve.RetrySafe = false
	catalog["restaurant.reserve"] = reserve
	r := newFaultRig(t, catalog)
	r.evidence()
	f := &forgetful{Restaurant: r.rest, onFirst: func() {
		// A fact is recorded by someone else while this decision is being made.
		if _, err := r.admin.ExecContext(context.Background(), `UPDATE robotelos_engine_runs SET fact_seq = fact_seq + 1`); err != nil {
			t.Errorf("record a fact: %v", err)
		}
	}}

	crashed := r.run(r.engine("engine-A", r.engineDB(), crashAfterDispatch(), f))
	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v", err)
	}
	r.run(r.engine("engine-B", r.engineDB(), engine.Hooks{}, f))
	r.waitStatus("PAUSED")

	// Evidence is read, never written: once for the decision that was discarded, once for the one that
	// was made again and told the person that the run stops, once more for the one that pauses it.
	if got := f.lookups.Load(); got != 3 {
		t.Errorf("the provider was asked for evidence %d times, want 3: the first decision was discarded and made again", got)
	}
	if reason := r.str(`SELECT pause_reason FROM robotelos_engine_runs`); !strings.Contains(reason, "cannot safely be repeated") {
		t.Errorf("pause reason %q", reason)
	}
	if _, inv := r.rest.Counts(); inv != 1 {
		t.Errorf("the provider was called %d times, want 1: an unknown outcome is never sent again", inv)
	}
	if got := r.capState(); got != "UNKNOWN" {
		t.Errorf("the Operation is %s, want UNKNOWN", got)
	}
}

// wireRig puts a proxy between the engine and PostgreSQL.
func (r *faultRig) wireEngineDB(px *proxy.Proxy) *sql.DB {
	r.t.Helper()
	u, err := url.Parse(r.sch.Engine)
	if err != nil {
		r.t.Fatal(err)
	}
	u.Host = px.Addr()
	return pgtest.OpenDB(r.t, u.String(), 4)
}

func (r *faultRig) newProxy() *proxy.Proxy {
	r.t.Helper()
	u, err := url.Parse(r.base)
	if err != nil {
		r.t.Fatal(err)
	}
	return proxy.New(r.t, u.Host)
}

// The commit that marks an Operation DISPATCHING is applied, and its acknowledgement
// is lost. The engine sees an error and does not know whether it may send. It must not
// send blindly: the next epoch finds the Operation DISPATCHING, asks for evidence, finds
// none, and only then sends, once.
func TestLostAcknowledgementOfTheDispatchMark(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	px := r.newProxy()
	var armed atomic.Bool
	hooks := engine.Hooks{AfterIntent: func(key string) error {
		if strings.HasPrefix(key, "c/") && armed.CompareAndSwap(false, true) {
			// the next commit of the connection that names the Operation is the dispatch mark; the engine's clock commits on its own
			// connection beside it
			px.CutAfterClientBytesFollowing(key, "commit\x00", 50*time.Millisecond)
		}
		return nil
	}}
	r.run(r.engine("engine-1", r.wireEngineDB(px), hooks, r.rest))
	r.requireDoneOnce()
	wait.Eventually(t, "the fault to be recovered", 5*time.Second, func() bool { return !px.Active() })
	if px.Triggered() != 1 {
		t.Fatalf("the fault fired %d times, want 1", px.Triggered())
	}
	if _, inv := r.rest.Counts(); inv != 1 {
		t.Errorf("the provider was called %d times, want 1: the first mark's ack was lost before anything was sent", inv)
	}
	if got := r.attempt(); got != "2" {
		t.Errorf("attempt %s, want 2: the mark was committed once and the retry marked it again", got)
	}
}

// The commit that records the result is applied and its acknowledgement is lost. The
// engine sees an error after the call took effect. The result is durable, so the next
// pass finds the Operation finished and sends nothing.
func TestLostAcknowledgementOfTheRecordedResult(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	px := r.newProxy()
	var armed atomic.Bool
	hooks := engine.Hooks{AfterDispatch: func(key string) error {
		if strings.HasPrefix(key, "c/") && armed.CompareAndSwap(false, true) {
			// the next commit of the connection that names the Operation records the result
			px.CutAfterClientBytesFollowing(key, "commit\x00", 50*time.Millisecond)
		}
		return nil
	}}
	r.run(r.engine("engine-1", r.wireEngineDB(px), hooks, r.rest))
	r.requireDoneOnce()
	wait.Eventually(t, "the fault to be recovered", 5*time.Second, func() bool { return !px.Active() })
	if px.Triggered() != 1 {
		t.Fatalf("the fault fired %d times, want 1", px.Triggered())
	}
	if _, inv := r.rest.Counts(); inv != 1 {
		t.Errorf("the provider was called %d times, want 1: the result was durable", inv)
	}
	if got := r.attempt(); got != "1" {
		t.Errorf("attempt %s, want 1", got)
	}
}

// The database refuses the commit that records an Operation's intent (a deferred
// constraint trigger raises at COMMIT). Nothing of that transaction remains and
// nothing was sent; when the fault is gone the engine creates the Operation once.
func TestRefusedCommitOfTheIntentLeavesNothingAndIsRetried(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	for _, q := range []string{
		`CREATE TABLE fault_control (armed boolean NOT NULL)`,
		`INSERT INTO fault_control VALUES (true)`,
		fmt.Sprintf(`CREATE FUNCTION fault_refuse_intent() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$
			BEGIN
				IF NEW.op_key LIKE 'c/%%' AND (SELECT armed FROM %s.fault_control) THEN
					RAISE EXCEPTION 'injected: commit refused' USING ERRCODE = '40001';
				END IF;
				RETURN NULL;
			END $$`, r.sch.Name),
		`CREATE CONSTRAINT TRIGGER fault_refuse_intent AFTER INSERT ON robotelos_engine_operations
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fault_refuse_intent()`,
	} {
		if _, err := r.admin.ExecContext(r.ctx, q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	r.run(r.engine("engine-1", r.engineDB(), engine.Hooks{}, r.rest))

	// The planning decision commits, the intent commit is refused, the run is released and
	// claimed again: wait for the second claim, then check nothing was left behind.
	wait.Eventually(t, "the intent to be refused and the run claimed again", 30*time.Second, func() bool {
		return r.str(`SELECT epoch::text FROM robotelos_engine_runs`) >= "3" && r.str(`SELECT plan IS NOT NULL FROM robotelos_engine_runs`) == "true"
	})
	if got := r.str(`SELECT count(*)::text FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "0" {
		t.Fatalf("%s capability Operations remain from a refused commit, want 0", got)
	}
	if n, inv := r.rest.Counts(); n != 0 || inv != 0 {
		t.Fatalf("nothing may be sent before the intent is durable: %d reservations, %d calls", n, inv)
	}
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE fault_control SET armed = false`); err != nil {
		t.Fatal(err)
	}
	r.requireDoneOnce()
	if _, inv := r.rest.Counts(); inv != 1 {
		t.Errorf("the provider was called %d times, want 1", inv)
	}
	if got := r.str(`SELECT count(*)::text FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "1" {
		t.Errorf("%s capability Operations, want exactly 1", got)
	}
}

// The database terminates the engine's connections while a run is in progress (a
// failover, an operator). The run still ends once: the reservation took effect once.
func TestEngineConnectionsTerminatedDuringARun(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	u, err := url.Parse(r.sch.Engine)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("application_name", "engine_under_test")
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	db := pgtest.OpenDB(t, u.String(), 4)

	stop := make(chan struct{})
	var killed atomic.Int32
	var killer sync.WaitGroup
	killer.Go(func() {
		// Terminate the engine's sessions a few times, quickly, so that some fall inside a
		// transaction; the run is short, so wait for the first claim and start from there.
		for killed.Load() < 4 {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				var n int
				_ = r.admin.QueryRowContext(context.Background(),
					`SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE application_name = 'engine_under_test' AND pid <> pg_backend_pid()`).Scan(&n)
				killed.Add(int32(n))
			}
		}
	})
	t.Cleanup(func() { close(stop); killer.Wait() })
	r.run(r.engine("engine-1", db, engine.Hooks{}, r.rest))
	r.requireDoneOnce()
	if killed.Load() == 0 {
		t.Fatal("no backend was terminated: the test did not exercise the fault")
	}
	t.Logf("%d backends terminated", killed.Load())
}

// ---- a real engine process ------------------------------------------------------

const engineHelperEnv = "ROBOTELOS_FAULT_ENGINE_MODE"

// dbProvider is a restaurant that keeps its state in PostgreSQL, so that two processes
// share it: fault_bookings holds the effects by idempotency key, fault_invocations every
// call. With hold set, Invoke announces itself on stdout and does not return.
type dbProvider struct {
	db   *sql.DB
	hold string // "": return the result; "forever": announce and never return; "stdin": announce, wait for a line on stdin, then return
}

func (p dbProvider) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	if _, err := p.db.ExecContext(ctx, `INSERT INTO fault_invocations (idem_key) VALUES ($1)`, c.IdempotencyKey); err != nil {
		return nil, fmt.Errorf("record invocation: %w", err)
	}
	res := json.RawMessage(`{"status":"confirmed","reservation_id":"R-1"}`)
	if _, err := p.db.ExecContext(ctx, `INSERT INTO fault_bookings (idem_key, result) VALUES ($1, $2) ON CONFLICT (idem_key) DO NOTHING`, c.IdempotencyKey, string(res)); err != nil {
		return nil, fmt.Errorf("record booking: %w", err)
	}
	switch p.hold {
	case "forever":
		fmt.Println("INVOKED")
		<-ctx.Done() // the process is killed here, after the effect and before the result
		return nil, fmt.Errorf("held: %w", ctx.Err())
	case "stdin":
		fmt.Println("INVOKED")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n') // the test freezes the process, then lets it go on
		fmt.Println("RETURNING")
	}
	return res, nil
}

func (p dbProvider) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	var res []byte
	err := p.db.QueryRowContext(ctx, `SELECT result FROM fault_bookings WHERE idem_key = $1`, c.IdempotencyKey).Scan(&res)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("look up booking: %w", err)
	}
	return res, true, nil
}

// TestHelperEngineProcess is the child process: an engine that sends the reservation
// and then waits, to be killed. It does nothing in a normal run.
func TestHelperEngineProcess(t *testing.T) {
	if os.Getenv(engineHelperEnv) == "" {
		t.Skip("helper process only")
	}
	engDB, err := sql.Open("pgx", os.Getenv("ROBOTELOS_FAULT_ENGINE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	provDB, err := sql.Open("pgx", os.Getenv("ROBOTELOS_FAULT_PROVIDER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(engine.Config{
		DB: engDB, Owner: "engine-child", Lease: 300 * time.Millisecond, Poll: 25 * time.Millisecond, AbandonPoll: 25 * time.Millisecond,
		Model: NewScriptedModel(ReserveProposal), Catalog: RestaurantCatalog(), Policy: &AllowAll{},
		Providers: map[string]engine.Provider{
			"restaurant.reserve":    dbProvider{db: provDB, hold: os.Getenv(engineHelperEnv)},
			engine.ReportCapability: &reportRecorder{},
		},
		Progress: engine.ProgressPolicy{Off: true}, Logger: slog.New(slog.NewTextHandler(os.Stderr, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("READY")
	_ = e.Run(context.Background())
}

// An engine process is killed with SIGKILL after the provider acted and before the
// result was recorded. Nothing in memory survives. Another process takes the run after
// the lease, finds the Operation DISPATCHING, and resolves it from the provider's
// evidence instead of sending again.
func TestEngineProcessKilledAfterTheProviderActed(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	r.providerTables()
	w := proc.Start(t, proc.Options{
		TestRun: "TestHelperEngineProcess",
		Env:     []string{engineHelperEnv + "=forever", "ROBOTELOS_FAULT_ENGINE_URL=" + r.sch.Engine, "ROBOTELOS_FAULT_PROVIDER_URL=" + r.sch.Admin},
	})
	w.Expect(t, "READY", 60*time.Second)
	w.Expect(t, "INVOKED", 60*time.Second) // the effect is durable, the result is not recorded
	if err := w.Kill(); err != nil {
		t.Fatal(err)
	}
	if got := r.capState(); got != "DISPATCHING" {
		t.Fatalf("the Operation is %s after the kill, want DISPATCHING (outcome unknown)", got)
	}

	r.run(r.engine("engine-B", r.engineDB(), engine.Hooks{}, dbProvider{db: pgtest.OpenDB(t, r.sch.Admin, 2)}))
	r.waitStatus("COMPLETED")
	if got := r.str(`SELECT count(*)::text FROM fault_bookings`); got != "1" {
		t.Errorf("%s bookings, want exactly 1", got)
	}
	if got := r.str(`SELECT count(*)::text FROM fault_invocations`); got != "1" {
		t.Errorf("the provider was called %s times, want 1: unknown must be resolved by evidence, not by sending again", got)
	}
	if got := r.capState(); got != "SUCCEEDED" {
		t.Errorf("the Operation is %s, want SUCCEEDED", got)
	}
}

// An engine process is frozen (SIGSTOP) after the provider acted, long enough for its
// lease to run out, and another process finishes the run. When the frozen process is
// resumed it goes on from where it stopped, with everything it knew before: it must
// not change what the new process committed, and must not send again.
func TestEngineProcessFrozenThenResumed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("freezing a process needs SIGSTOP, which Windows does not have")
	}
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	r.providerTables()
	w := proc.Start(t, proc.Options{
		TestRun: "TestHelperEngineProcess",
		Env:     []string{engineHelperEnv + "=stdin", "ROBOTELOS_FAULT_ENGINE_URL=" + r.sch.Engine, "ROBOTELOS_FAULT_PROVIDER_URL=" + r.sch.Admin},
	})
	w.Expect(t, "READY", 60*time.Second)
	w.Expect(t, "INVOKED", 60*time.Second)
	if err := w.Stop(); err != nil {
		if errors.Is(err, proc.ErrUnsupported) {
			t.Skip("this system cannot freeze a process with a signal (SIGSTOP), which is what the test needs; run it on Linux or macOS")
		}
		t.Fatal(err)
	}

	r.run(r.engine("engine-B", r.engineDB(), engine.Hooks{}, dbProvider{db: pgtest.OpenDB(t, r.sch.Admin, 2)}))
	r.waitStatus("COMPLETED")
	finalEpoch := r.str(`SELECT epoch::text FROM robotelos_engine_runs`)
	finalFacts := r.str(`SELECT fact_seq::text FROM robotelos_engine_runs`)

	if err := w.Continue(); err != nil {
		t.Fatal(err)
	}
	if err := w.Send("go"); err != nil {
		t.Fatal(err)
	}
	w.Expect(t, "RETURNING", 30*time.Second) // the resumed process goes on to record its result
	wait.Consistently(t, "the finished run to stay as the new process left it", 2*time.Second, func() bool {
		return r.status() == "COMPLETED" && r.capState() == "SUCCEEDED" && r.str(`SELECT epoch::text FROM robotelos_engine_runs`) == finalEpoch &&
			r.str(`SELECT fact_seq::text FROM robotelos_engine_runs`) == finalFacts &&
			r.str(`SELECT count(*)::text FROM fault_invocations`) == "1" && r.str(`SELECT count(*)::text FROM fault_bookings`) == "1"
	})
}

// slowProvider takes its time before it acts, so that runs overlap in time.
type slowProvider struct {
	engine.Provider
	delay time.Duration
}

func (s slowProvider) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		return nil, fmt.Errorf("slow provider: %w", ctx.Err())
	}
	return s.Provider.Invoke(ctx, c)
}

// Two engines poll the claim query at once. Every run is claimed by one of them at a
// time, finishes once, and each reservation takes effect once. The provider is slow, so
// that a second engine would have time to claim a run that is still being worked on.
func TestTwoEnginesPollingTheSameRuns(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	const runs = 8
	app := pgtest.OpenDB(t, r.sch.App, 2)
	for i := 1; i < runs; i++ {
		if _, _, err := engine.Submit(r.ctx, app, engine.Request{
			AccountID: faultAccount, ConversationID: fmt.Sprintf("conv_fault_%d", i), TriggerEventID: fmt.Sprintf("evt_fault_%d", i),
			AgentID: "concierge", Text: faultText,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, owner := range []string{"engine-1", "engine-2"} {
		r.run(r.engine(owner, r.engineDB(), engine.Hooks{}, slowProvider{Provider: r.rest, delay: 150 * time.Millisecond}))
	}
	wait.Eventually(t, "every run to complete", 60*time.Second, func() bool {
		return r.str(`SELECT count(*) FILTER (WHERE status = 'COMPLETED')::text FROM robotelos_engine_runs`) == strconv.Itoa(runs)
	})
	if got := r.str(`SELECT count(*) FILTER (WHERE state <> 'SUCCEEDED')::text FROM robotelos_engine_operations`); got != "0" {
		t.Errorf("%s operations did not succeed", got)
	}
	if n, inv := r.rest.Counts(); n != runs || inv != runs {
		t.Errorf("%d reservations and %d calls for %d runs, want one of each per run", n, inv, runs)
	}
	t.Logf("epochs per run: %s", r.str(`SELECT string_agg(epoch::text, ',' ORDER BY run_id) FROM robotelos_engine_runs`))
	if got := r.report.n.Load(); got != runs {
		t.Errorf("%d reports for %d runs, want one per run", got, runs)
	}
}

// An engine that is idle polls the claim query all the time. It must not take a run
// whose lease another engine holds, however long that engine's work takes.
func TestIdleEngineDoesNotTakeARunThatIsBeingWorkedOn(t *testing.T) {
	r := newFaultRig(t, RestaurantCatalog())
	r.evidence()
	r.lease = 10 * time.Second // far longer than the run: only the lease check keeps the second engine away
	slow := slowProvider{Provider: r.rest, delay: 300 * time.Millisecond}
	for _, owner := range []string{"engine-1", "engine-2"} {
		r.run(r.engine(owner, r.engineDB(), engine.Hooks{}, slow))
	}
	r.requireDoneOnce()
	if _, inv := r.rest.Counts(); inv != 1 {
		t.Errorf("the provider was called %d times, want 1: the second engine took a run that was being worked on", inv)
	}
	if got := r.str(`SELECT epoch::text FROM robotelos_engine_runs`); got != "1" {
		t.Errorf("epoch %s, want 1: the run was claimed once", got)
	}
}
