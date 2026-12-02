//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/platform"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/oracle"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// The load and stability tests of the Platform API: the real gRPC server over the real services
// and PostgreSQL, driven by many concurrent clients with a mix of the endpoints a user and a
// pipeline call. They assert what must hold under load (no failure that is not a business
// outcome, bounded latency, no lost or doubled write) and, in the soak, under faults and over time
// (no leak, no drift, recovery after every fault). Opt in: ROBOTELOS_LOAD=1 for the load test,
// ROBOTELOS_SOAK=1 for the soak (ROBOTELOS_SOAK_SECONDS sets its length).

type opStats struct {
	mu      sync.Mutex
	samples []sample
}

func (o *opStats) record(op string, start time.Time, err error) {
	o.mu.Lock()
	o.samples = append(o.samples, sample{op: op, d: time.Since(start), err: err, at: start})
	o.mu.Unlock()
}

func (o *opStats) byOp(from, to time.Time) map[string][]time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[string][]time.Duration{}
	for _, s := range o.samples {
		if (from.IsZero() || !s.at.Before(from)) && (to.IsZero() || s.at.Before(to)) && businessOutcome(s.err) {
			out[s.op] = append(out[s.op], s.d)
		}
	}
	return out
}

func percentileOf(ds []time.Duration, p float64) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), ds...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[int(float64(len(sorted)-1)*p)]
}

func (o *opStats) table(elapsed time.Duration) string {
	var b strings.Builder
	by := o.byOp(time.Time{}, time.Time{})
	ops := make([]string, 0, len(by))
	total := 0
	for op, ds := range by {
		ops = append(ops, op)
		total += len(ds)
	}
	sort.Strings(ops)
	fmt.Fprintf(&b, "%d calls in %v (%.0f/s)\n", total, elapsed.Round(time.Millisecond), float64(total)/elapsed.Seconds())
	for _, op := range ops {
		ds := by[op]
		fmt.Fprintf(&b, "  %-18s n=%-6d p50=%-8v p95=%-8v p99=%-8v max=%v\n", op, len(ds), percentileOf(ds, 0.5).Round(time.Microsecond),
			percentileOf(ds, 0.95).Round(time.Microsecond), percentileOf(ds, 0.99).Round(time.Microsecond), percentileOf(ds, 1).Round(time.Microsecond))
	}
	return b.String()
}

// all returns a copy of what was recorded.
func (o *opStats) all() []sample {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]sample(nil), o.samples...)
}

// recordDatabase puts the database of a stack into the record of a run: its version, the pool size
// of the test and the values that must not reach a file.
func recordDatabase(run *stressRun, s *stack.Stack, poolMaxConns int) {
	if run == nil {
		return
	}
	schema := s.Env.Schema
	run.database(platformtest.Value[string](s.Env, `SHOW server_version`), poolMaxConns,
		os.Getenv("ROBOTELOS_TEST_DATABASE_URL"), schema.Admin, schema.App, schema.Control, schema.Fleet)
}

// unexpected lists the failures that are not business outcomes and that no fault excuses (see classify).
func (o *opStats) unexpected(spans []faultSpan, grace time.Duration) []sample {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, out := classify(o.samples, spans, grace)
	return out
}

// apiLoad drives the API.
type apiLoad struct {
	t       *testing.T
	s       *stack.Stack
	tn      stack.Tenant
	account string
	agents  []string // seeded agents, each with version 1
	stats   *opStats
	created atomic.Int64 // agents the API acknowledged
	failedC atomic.Int64 // creates that failed and may or may not have been stored
}

func newAPILoad(t *testing.T, s *stack.Stack, seeded int) *apiLoad {
	t.Helper()
	l := &apiLoad{t: t, s: s, tn: s.NewTenant(), stats: &opStats{}}
	l.account = l.tn.Account.ID
	for i := range seeded {
		a, _ := s.Publish(t, l.tn, fmt.Sprintf("seed-%d", i))
		l.agents = append(l.agents, a.ID)
	}
	return l
}

func (l *apiLoad) call(op string, fn func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := time.Now()
	err := fn(ctx)
	l.stats.record(op, start, err)
}

// step runs one call, chosen from a mix: mostly reads, some deployments, a few creations.
func (l *apiLoad) step(rng *rand.Rand, c *platform.Client) {
	agent := l.agents[rng.IntN(len(l.agents))]
	switch n := rng.IntN(100); {
	case n < 8:
		name := fmt.Sprintf("load-%d-%d", rng.Int64(), time.Now().UnixNano())
		l.call("CreateAgent+Publish", func(ctx context.Context) error {
			created, err := c.Agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: l.account, Name: name, Spec: &controlplanev1.AgentSpec{
				ModelVersionId: l.tn.Deps.ModelVersionID, PromptVersionId: l.tn.Deps.PromptVersionID,
			}})
			if err != nil {
				l.failedC.Add(1)
				return err //nolint:wrapcheck // the status is the caller's to classify
			}
			l.created.Add(1)
			_, err = c.Agents.CreateAgentRelease(ctx, &controlplanev1.CreateAgentReleaseRequest{AccountId: l.account, AgentId: created.GetAgent().GetId(), ExpectedRevision: created.GetDraft().GetRevision()})
			return err //nolint:wrapcheck // the status is the caller's to classify
		})
	case n < 28:
		l.call("Deploy", func(ctx context.Context) error {
			var gen int64
			if st, err := c.Deployments.GetDeploymentStatus(ctx, &controlplanev1.GetDeploymentStatusRequest{AccountId: l.account, AgentId: agent, Environment: "dev"}); err == nil {
				gen = st.GetDesiredGeneration()
			}
			_, err := c.Deployments.DeployAgentRelease(ctx, &controlplanev1.DeployAgentReleaseRequest{AccountId: l.account, AgentId: agent, Environment: "dev", Version: 1, ExpectedGeneration: gen})
			return err //nolint:wrapcheck // the status is the caller's to classify
		})
	case n < 68:
		l.call("GetDeploymentStatus", func(ctx context.Context) error {
			_, err := c.Deployments.GetDeploymentStatus(ctx, &controlplanev1.GetDeploymentStatusRequest{AccountId: l.account, AgentId: agent, Environment: "dev"})
			return err //nolint:wrapcheck // the status is the caller's to classify
		})
	case n < 80:
		l.call("Overview", func(ctx context.Context) error { _, err := c.Overview(ctx, l.account); return err })
	case n < 92:
		l.call("ListAgents", func(ctx context.Context) error {
			_, err := c.Agents.ListAgents(ctx, &controlplanev1.ListAgentsRequest{AccountId: l.account, PageSize: 50})
			return err //nolint:wrapcheck // the status is the caller's to classify
		})
	default:
		l.call("ListPromotions", func(ctx context.Context) error {
			_, err := c.Promotions.ListPromotions(ctx, &controlplanev1.ListPromotionsRequest{AccountId: l.account, PageSize: 50})
			return err //nolint:wrapcheck // the status is the caller's to classify
		})
	}
}

// run drives the API with workers until ctx ends.
func (l *apiLoad) run(ctx context.Context, clients []*platform.Client, workers int, think time.Duration) {
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(uint64(w)+1, uint64(time.Now().UnixNano())))
			c := clients[w%len(clients)]
			for ctx.Err() == nil {
				l.step(rng, c)
				if think > 0 {
					time.Sleep(think)
				}
			}
		})
	}
	wg.Wait()
}

func (l *apiLoad) clients(t *testing.T, api *stack.API, n int) []*platform.Client {
	t.Helper()
	out := make([]*platform.Client, n)
	for i := range out {
		out[i] = dialAPI(t, api, l.tn.Developer.UserID)
	}
	return out
}

// checkInvariants proves what must be true after any amount of load and faults: no deployment
// generation is missing or doubled, the active version is the newest generation, and no
// acknowledged agent was lost.
func (l *apiLoad) checkInvariants(t *testing.T, run *stressRun) {
	t.Helper()
	db := stdlib.OpenDBFromPool(l.s.Env.Admin)
	defer func() { _ = db.Close() }()
	// The control oracle: CP-G1 and CP-G2 (generations), CP-A1 (no acknowledged agent lost), and the rest of its rules.
	run.addOracle(oracle.Check(t, db, oracle.Scope{Account: l.account, Counts: []oracle.Count{{
		Table: "agents", Before: int64(len(l.agents)), Acknowledged: l.created.Load(), Ambiguous: l.failedC.Load()}}}))
}

func envSeconds(name string, def int) time.Duration {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return time.Duration(def) * time.Second
}

// TestLoadPlatformAPIEndpoints runs many concurrent clients against the API for a while and
// requires: no failure that is not a business outcome, bounded latency per endpoint, and the
// invariants of the data afterwards. The latency limits are generous: they catch a collapse, and
// the numbers in the log are the measurement.
func TestLoadPlatformAPIEndpoints(t *testing.T) {
	if os.Getenv("ROBOTELOS_LOAD") == "" {
		t.Skip("set ROBOTELOS_LOAD=1 to run the load tests")
	}
	run := startRun(t, "cp-load-api", "load", "grpc", map[string]string{"accounts": "1", "workers": "24", "clients": "4", "seeded_agents": "30"})
	s := stack.New(t, platformtest.WithMaxConns(32))
	recordDatabase(run, s, 32)
	api := s.ServeAPI(t, "")
	load := newAPILoad(t, s, 30)
	site := newSite(t, s, "nonprod", load.tn.Account)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = s.Reconciler.Run(ctx, 25*time.Millisecond) }()
	go func() { _ = site.agent.Run(ctx) }()

	clients := load.clients(t, api, 4)
	duration := envSeconds("ROBOTELOS_LOAD_SECONDS", 10)
	start := time.Now()
	runCtx, stop := context.WithTimeout(ctx, duration)
	defer stop()
	load.run(runCtx, clients, 24, 0)
	elapsed := time.Since(start)
	t.Log("\n" + load.stats.table(elapsed))
	run.addMetrics(latencyMetrics(load.stats.all(), nil, 0, elapsed)...)

	if bad := load.stats.unexpected(nil, 0); len(bad) > 0 {
		for i, b := range bad {
			if i < 5 {
				t.Errorf("%s failed after %v: %v", b.op, b.d, b.err)
			}
		}
		t.Fatalf("%d calls failed for a reason that is not a business outcome", len(bad))
	}
	by := load.stats.byOp(time.Time{}, time.Time{})
	limits := map[string]time.Duration{
		"GetDeploymentStatus": time.Second, "Deploy": 2 * time.Second, "ListAgents": 2 * time.Second,
		"ListPromotions": time.Second, "CreateAgent+Publish": 3 * time.Second, "Overview": 6 * time.Second,
	}
	for op, limit := range limits {
		if p := percentileOf(by[op], 0.95); p > limit {
			t.Errorf("%s p95 = %v, want at most %v", op, p, limit)
		}
	}
	total := 0
	for _, ds := range by {
		total += len(ds)
	}
	if rate := float64(total) / elapsed.Seconds(); rate < 100 {
		t.Errorf("throughput = %.0f calls/s, want at least 100", rate)
	}

	// Let the fleets and the reconciler finish, then check what the load left behind.
	waitForTheOutbox(t, s)
	load.checkInvariants(t, run)
}

// TestStabilityPlatformAPISoak runs a moderate load for a longer time while faults are injected:
// every few seconds the database connections of the API are killed, and now and then the API
// server is restarted on the same address. It requires that the API recovers after every fault, that
// no failure happens outside a fault window, that the data stays consistent, and that nothing leaks
// or slows down over time.
func TestStabilityPlatformAPISoak(t *testing.T) {
	if os.Getenv("ROBOTELOS_SOAK") == "" {
		t.Skip("set ROBOTELOS_SOAK=1 to run the soak test (ROBOTELOS_SOAK_SECONDS sets its length, default 40)")
	}
	run := startRun(t, "cp-soak-api", "soak", "grpc", map[string]string{"accounts": "1", "workers": "8", "clients": "3", "seeded_agents": "20", "sites": "2", "think": "15ms"})
	s := stack.New(t, platformtest.WithMaxConns(16))
	recordDatabase(run, s, 16)
	api := s.ServeAPI(t, "")
	addr := api.Addr
	load := newAPILoad(t, s, 20)
	sites := []*site{newSite(t, s, "nonprod", load.tn.Account), newSite(t, s, "nonprod", load.tn.Account)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = s.Reconciler.Run(ctx, 25*time.Millisecond) }()
	for _, st := range sites {
		go func() { _ = st.agent.Run(ctx) }()
	}
	clients := load.clients(t, api, 3)

	duration := envSeconds("ROBOTELOS_SOAK_SECONDS", 40)
	warmup := min(5*time.Second, duration/4)
	runCtx, stop := context.WithTimeout(ctx, duration)
	defer stop()
	loadDone := make(chan struct{})
	start := time.Now()
	go func() { defer close(loadDone); load.run(runCtx, clients, 8, 15*time.Millisecond) }()

	// Faults, after the warm-up, each followed by a quiet time that is longer than the grace.
	var faults []faultSpan
	var kinds []string // what each fault was, for the record
	var faultMu sync.Mutex
	var recoveries []time.Duration
	probe := dialAPI(t, api, load.tn.Developer.UserID)
	recovered := func() time.Duration {
		begin := time.Now()
		for time.Since(begin) < 20*time.Second {
			pctx, pcancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, err := probe.Deployments.ListEnvironments(pctx, &controlplanev1.ListEnvironmentsRequest{AccountId: load.account})
			pcancel()
			if err == nil {
				return time.Since(begin)
			}
			time.Sleep(50 * time.Millisecond)
		}
		return -1
	}
	var baseline struct {
		goroutines int
		heap       uint64
	}
	faultsDone := make(chan struct{})
	go func() {
		defer close(faultsDone)
		time.Sleep(warmup)
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		baseline.goroutines, baseline.heap = runtime.NumGoroutine(), m.HeapInuse
		for i := 0; runCtx.Err() == nil; i++ {
			select {
			case <-runCtx.Done():
				return
			case <-time.After(6 * time.Second):
			}
			kind := "pg_terminate_backend"
			if i%3 == 2 {
				kind = "api_restart"
			}
			faultMu.Lock()
			faults, kinds = append(faults, faultSpan{start: time.Now()}), append(kinds, kind)
			faultMu.Unlock()
			if i%3 == 2 {
				api.Stop()
				api = s.ServeAPI(t, addr)
			} else {
				s.Env.Exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()
					AND query NOT LIKE 'LISTEN%' AND usename IS NOT NULL`)
			}
			d := recovered()
			now := time.Now()
			faultMu.Lock()
			if d >= 0 {
				faults[len(faults)-1].recovered = now
			}
			recoveries = append(recoveries, d)
			faultMu.Unlock()
		}
	}()
	<-loadDone
	elapsed := time.Since(start)
	t.Log("\n" + load.stats.table(elapsed))

	// A fault still being probed when the load ended gets its recovery, or its failure, first.
	<-faultsDone
	faultMu.Lock()
	fs, rs := append([]faultSpan(nil), faults...), append([]time.Duration(nil), recoveries...)
	for i, f := range fs {
		run.addFault(kinds[i], f)
	}
	faultMu.Unlock()
	run.addMetrics(latencyMetrics(load.stats.all(), fs, soakGrace, elapsed)...)
	bad := load.stats.unexpected(fs, soakGrace)
	excused, _ := classify(load.stats.samples, fs, soakGrace) // the load has ended: no more writers
	t.Logf("%d faults injected; time to recover after each: %v; %d calls failed during a fault (excused), %d outside", len(fs), rs, len(excused), len(bad))
	if len(fs) < 3 {
		t.Fatalf("only %d faults were injected: the soak is too short to mean anything", len(fs))
	}
	for i, r := range rs {
		if r < 0 || r > 10*time.Second {
			t.Errorf("fault %d: the API did not recover (took %v)", i, r)
		}
	}
	if len(bad) > 0 {
		for i, b := range bad {
			if i < 5 {
				t.Errorf("%s failed outside any fault window: at +%v, after %v: %v", b.op, b.at.Sub(start), b.d, b.err)
			}
		}
		for i, f := range fs {
			t.Logf("fault %d: from +%v to recovery at +%v", i, f.start.Sub(start), f.recovered.Sub(start))
		}
		t.Fatalf("%d calls failed outside a fault window", len(bad))
	}

	// Drift: the last third of the run is not much slower than the first third. Both include their
	// faults: the median of the answered calls is compared, not the tail. The status read is the one
	// that is steady enough to compare.
	third := elapsed / 3
	early := load.stats.byOp(start.Add(warmup), start.Add(warmup+third))["GetDeploymentStatus"]
	late := load.stats.byOp(start.Add(2*third), start.Add(elapsed))["GetDeploymentStatus"]
	if len(early) > 20 && len(late) > 20 && percentileOf(late, 0.5) > 4*percentileOf(early, 0.5)+50*time.Millisecond {
		t.Errorf("median status latency drifted from %v to %v", percentileOf(early, 0.5), percentileOf(late, 0.5))
	}

	// Leaks: after the load stops, goroutines and heap return near where they were.
	time.Sleep(3 * time.Second)
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("goroutines %d -> %d, heap in use %d MiB -> %d MiB", baseline.goroutines, runtime.NumGoroutine(), baseline.heap>>20, m.HeapInuse>>20)
	if g := runtime.NumGoroutine(); baseline.goroutines > 0 && g > baseline.goroutines+60 {
		t.Errorf("goroutines grew from %d to %d over the soak", baseline.goroutines, g)
	}
	if baseline.heap > 0 && m.HeapInuse > 3*baseline.heap+64<<20 {
		t.Errorf("heap in use grew from %d MiB to %d MiB over the soak", baseline.heap>>20, m.HeapInuse>>20)
	}
	if n := s.Env.Count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()`); n > 120 {
		t.Errorf("%d database connections are open after the soak", n)
	}

	// The fleets catch up and the data is consistent.
	waitForTheOutbox(t, s)
	load.checkInvariants(t, run)
}

// waitForTheOutbox waits until the control oracle's CP-O1 holds: the reconciler has handled every event.
func waitForTheOutbox(t *testing.T, s *stack.Stack) {
	t.Helper()
	db := stdlib.OpenDBFromPool(s.Env.Admin)
	defer func() { _ = db.Close() }()
	waitFor(t, 60*time.Second, func() bool {
		ok, err := oracle.Clean(context.Background(), db, "CP-O1", oracle.Scope{})
		if err != nil {
			t.Fatalf("control oracle: %v", err)
		}
		return ok
	})
}
