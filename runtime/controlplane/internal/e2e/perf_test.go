//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformtest/fakes"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// ---- fuzz: the application's rule and the database's rule must be the same rule --------------

// FuzzAgentNameRuleMatchesTheDatabase: a name the application accepts the database must accept,
// and the other way round. A gap either way is a bug: one would let a name past validation and
// fail in a write, the other would refuse a name the schema allows.
func FuzzAgentNameRuleMatchesTheDatabase(f *testing.F) {
	env := platformtest.New(f)
	acct := env.NewAccount()
	for _, seed := range []string{"support", "a", "a-b", "a--b", "-a", "a-", "A", "a b", "", "é", "a\x00b", "0", "9-lives", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b", "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		ctx := context.Background()
		tx, err := env.Admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		_, dbErr := tx.Exec(ctx, `INSERT INTO agents (account_id, name) VALUES ($1, $2)`, acct.ID, name)
		appOK := agents.ValidName(name)
		if appOK != (dbErr == nil) {
			t.Fatalf("name %q: the application says valid=%v, the database says error=%v", name, appOK, dbErr)
		}
	})
}

// ---- benchmarks, on PostgreSQL ---------------------------------------------------------------------

func BenchmarkCreateVersion(b *testing.B) {
	s := stack.New(b)
	tn := s.NewTenant()
	a, d, err := s.Agents.CreateAgent(s.Env.Ctx(), tn.Owner, agents.CreateAgent{Name: "bench", Spec: agents.Spec{
		ModelVersionID: tn.Deps.ModelVersionID, PromptVersionID: tn.Deps.PromptVersionID,
		SkillVersionIDs: []string{tn.Deps.SkillVersionID}, Servers: []agents.ServerPin{{ServerID: tn.Deps.ServerID, ServerVersionID: tn.Deps.ServerVersionID, Tools: []string{tn.Deps.ToolName}}},
	}})
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	rev := d.Revision
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		spec := d.Spec
		t := 0.1 + float64(i%1000)/1000
		spec.Temperature = &t
		cur, err := s.Agents.UpdateDraft(ctx, tn.Owner, a.ID, rev, spec)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := s.Agents.CreateRelease(ctx, tn.Owner, a.ID, cur.Revision); err != nil {
			b.Fatal(err)
		}
		rev = cur.Revision
		d.Spec = cur.Spec
	}
}

func BenchmarkDeploy(b *testing.B) {
	s := stack.New(b)
	tn := s.NewTenant()
	ids := make([]string, b.N)
	for i := range ids {
		a, _ := s.Publish(b, tn, fmt.Sprintf("agent-%d", i))
		ids[i] = a.ID
	}
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: ids[i], VersionNumber: 1, Environment: "dev"}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDispatch(b *testing.B) {
	s := stack.New(b)
	tn := s.NewTenant()
	s.Env.NewFleet("nonprod", tn.Account)
	a, _ := s.Publish(b, tn, "bench")
	ctx := context.Background()
	for i := 0; i < b.N; i++ {
		s.Env.Exec(`INSERT INTO outbox_events (account_id, event_type, payload) VALUES ($1, 'deployment.changed', '{"environment":"dev"}')`, tn.Account.ID)
	}
	_ = a
	b.ResetTimer()
	handled := 0
	for handled < b.N {
		res, err := s.Reconciler.Dispatch(ctx)
		if err != nil {
			b.Fatal(err)
		}
		if res.Events == 0 {
			break
		}
		handled += res.Events
	}
	b.ReportMetric(float64(handled)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkSnapshotViaServices measures building a fleet's complete desired state: the cost that
// grows with the number of releases a fleet serves.
func BenchmarkSnapshotViaServices(b *testing.B) {
	for _, n := range []int{10, 50, 200, 1000} {
		b.Run(fmt.Sprintf("releases=%d", n), func(b *testing.B) {
			s := stack.New(b)
			tn := s.NewTenant()
			fleet := s.Env.NewFleet("nonprod", tn.Account)
			for i := 0; i < n; i++ {
				a, _ := s.Publish(b, tn, fmt.Sprintf("agent-%d", i))
				if _, err := s.Deploy.Deploy(context.Background(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
					b.Fatal(err)
				}
			}
			ctx := context.Background()
			var bytes int
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				snap, err := s.Coordinator.Snapshot(ctx, fleet.ID)
				if err != nil || len(snap.Items) != n {
					b.Fatalf("snapshot: %d items, %v", len(snap.Items), err)
				}
				bytes = len(fleetsync.SnapshotToProto(snap).String())
			}
			// The size on the wire is about the size of the text of its messages; reported to decide whether a manifest is needed.
			b.ReportMetric(float64(bytes), "bytes/snapshot")
		})
	}
}

// ---- load test -------------------------------------------------------------------------------------------

// TestLoadControlPlane drives the whole control plane at once: concurrent authors publish,
// concurrent operators deploy, the reconciler and several fleet agents converge it, and the
// invariants are checked at the end. It is opt-in (ROBOTELOS_LOAD=1) because it is slow. Size it with
// ROBOTELOS_LOAD_ACCOUNTS, ROBOTELOS_LOAD_AGENTS (per account) and ROBOTELOS_LOAD_FLEETS.
func TestLoadControlPlane(t *testing.T) {
	if os.Getenv("ROBOTELOS_LOAD") != "1" {
		t.Skip("set ROBOTELOS_LOAD=1 to run the load test")
	}
	accounts, agentsPer, fleets := intEnv("ROBOTELOS_LOAD_ACCOUNTS", 8), intEnv("ROBOTELOS_LOAD_AGENTS", 10), intEnv("ROBOTELOS_LOAD_FLEETS", 3)
	run := startRun(t, "cp-load-controlplane", "load", "in-process", map[string]string{
		"accounts": strconv.Itoa(accounts), "agents_per_account": strconv.Itoa(agentsPer), "fleets": strconv.Itoa(fleets),
	})
	s := stack.New(t, platformtest.WithMaxConns(32))
	recordDatabase(run, s, 32)
	s.Coordinator.SetPollInterval(20 * time.Millisecond)

	tenants := make([]stack.Tenant, accounts)
	var accts []platformtest.Account
	for i := range tenants {
		tenants[i] = s.NewTenant()
		accts = append(accts, tenants[i].Account)
	}
	sites := make([]*site, fleets)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var bg sync.WaitGroup
	for i := range sites {
		sites[i] = newSite(t, s, "nonprod", accts...)
		bg.Add(1)
		go func() { defer bg.Done(); _ = sites[i].agent.Run(ctx) }()
	}
	bg.Add(1)
	go func() { defer bg.Done(); _ = s.Reconciler.Run(ctx, 20*time.Millisecond) }()
	defer func() { cancel(); bg.Wait() }()

	type created struct {
		tn    stack.Tenant
		agent string
	}
	var mu sync.Mutex
	var publishLat, deployLat []time.Duration
	var all []created
	var wg sync.WaitGroup
	start := time.Now()
	for _, tn := range tenants {
		for j := 0; j < agentsPer; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				t0 := time.Now()
				a, d, err := s.Agents.CreateAgent(ctx, tn.Owner, agents.CreateAgent{Name: fmt.Sprintf("agent-%d", j), Spec: agents.Spec{ModelVersionID: tn.Deps.ModelVersionID, PromptVersionID: tn.Deps.PromptVersionID}})
				if err == nil {
					_, err = s.Agents.CreateRelease(ctx, tn.Owner, a.ID, d.Revision)
				}
				if err != nil {
					t.Errorf("publish: %v", err)
					return
				}
				appendLocked(&mu, &publishLat, time.Since(t0))
				t1 := time.Now()
				if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
					t.Errorf("deploy: %v", err)
					return
				}
				appendLocked(&mu, &deployLat, time.Since(t1))
				mu.Lock()
				all = append(all, created{tn, a.ID})
				mu.Unlock()
			}()
		}
	}
	wg.Wait()
	total := accounts * agentsPer
	published := time.Since(start)
	run.addMetrics(durationsMetric("latency", "publish", publishLat, 0, published), durationsMetric("latency", "deploy", deployLat, 0, published))

	waitFor(t, 2*time.Minute, func() bool {
		return s.Env.Count(`SELECT count(*) FROM agent_rollout_revisions WHERE status = 'completed'`) == int64(total)
	})
	converged := time.Since(start)
	cancel()
	bg.Wait()

	t.Logf("accounts=%d agents/account=%d fleets=%d  total releases=%d", accounts, agentsPer, fleets, total)
	t.Logf("publish+first deploy of everything: %v;  fully converged on every fleet: %v", published, converged)
	t.Logf("publish   %s", percentiles(publishLat))
	t.Logf("deploy    %s", percentiles(deployLat))

	if n := s.Env.Count(`SELECT count(*) FROM outbox_events WHERE processed_at IS NULL`); n != 0 {
		t.Errorf("%d outbox events were never handled", n)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agent_rollout_revisions WHERE status <> 'completed'`); n != 0 {
		t.Errorf("%d deployments did not complete", n)
	}
	for i, st := range sites {
		if got := len(st.runtime.Keys()); got != total {
			t.Errorf("fleet %d serves %d releases, want %d", i, got, total)
		}
		for _, c := range all {
			want := platformtest.Value[string](s.Env, `SELECT r.digest FROM agent_rollouts a JOIN agent_releases r ON r.id = a.release_id WHERE a.agent_id = $1`, c.agent)
			if l, ok := st.runtime.Loaded(key(c.tn.Account.ID, c.agent, "dev")); !ok || l.Digest != want {
				t.Errorf("fleet %d serves the wrong release for %s", i, c.agent)
				break
			}
		}
	}
	_ = fakes.ErrUnreachable
	_ = fleet.Options{}
}

func appendLocked(mu *sync.Mutex, s *[]time.Duration, d time.Duration) {
	mu.Lock()
	defer mu.Unlock()
	*s = append(*s, d)
}

func percentiles(ds []time.Duration) string {
	if len(ds) == 0 {
		return "no samples"
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	at := func(p float64) time.Duration { return ds[int(float64(len(ds)-1)*p)] }
	return fmt.Sprintf("n=%d p50=%v p95=%v p99=%v max=%v", len(ds), at(0.50), at(0.95), at(0.99), ds[len(ds)-1])
}

func intEnv(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}
