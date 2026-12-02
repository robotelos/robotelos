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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// waitMode is one way the coordinator waits for a fleet's revision to change.
type waitMode struct {
	name  string
	apply func(*testing.T, *fleetsync.Coordinator)
}

// idleResult is what one run of the idle fleets measured.
type idleResult struct {
	mode          string
	fleets        int
	txPerSecond   float64
	propagation   []time.Duration
	allDelivered  bool
	deliveredWith time.Duration
}

func (r idleResult) percentile(p float64) time.Duration {
	if len(r.propagation) == 0 {
		return 0
	}
	i := int(float64(len(r.propagation)-1) * p)
	return r.propagation[i]
}

func dbTransactions(t *testing.T, e *platformtest.Env) int64 {
	t.Helper()
	var n int64
	if err := e.Admin.QueryRow(context.Background(), `SELECT sum(xact_commit + xact_rollback)::bigint FROM pg_stat_database WHERE datname = current_database()`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// measureIdleFleets runs n fleets that each wait for a revision change, as agents do, and
// measures what that costs the database while nothing changes and how long a change takes to
// reach all of them. The waiters call the coordinator directly: the cost measured is the
// coordinator's and the database's, not the network's.
func measureIdleFleets(t *testing.T, run *stressRun, n int, mode waitMode) idleResult {
	t.Helper()
	s := stack.New(t, platformtest.WithMaxConns(16))
	recordDatabase(run, s, 16)
	mode.apply(t, s.Coordinator)
	tn := s.NewTenant()
	ids := make([]string, n)
	for i := range ids {
		ids[i] = s.Env.NewFleet("nonprod", tn.Account).ID
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type arrival struct {
		fleet int
		at    time.Time
	}
	arrivals := make(chan arrival, n*2)
	var ready sync.WaitGroup
	var wg sync.WaitGroup
	for i, id := range ids {
		ready.Add(1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			after := int64(0)
			announced := false
			for ctx.Err() == nil {
				if !announced {
					announced = true
					ready.Done()
				}
				rev, err := s.Coordinator.WaitRevision(ctx, id, after, 30*time.Second)
				if err != nil {
					return
				}
				if rev > after {
					arrivals <- arrival{i, time.Now()}
					after = rev
				}
			}
		}()
	}
	ready.Wait()
	time.Sleep(2 * time.Second) // let every waiter settle into waiting

	// Idle: nothing changes. How much does waiting cost the database?
	const window = 5 * time.Second
	before := dbTransactions(t, s.Env)
	time.Sleep(window)
	idle := float64(dbTransactions(t, s.Env)-before) / window.Seconds()

	// A change: publish and deploy, and let the reconciler tell every fleet.
	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	// The clock starts before the reconciler commits the change: both modes pay for the dispatch itself,
	// and what differs is how long the fleets take to notice.
	start := time.Now()
	for {
		res, err := s.Reconciler.Dispatch(s.Env.Ctx())
		if err != nil {
			t.Fatal(err)
		}
		if res.Events == 0 {
			break
		}
	}

	got := map[int]time.Duration{}
	deadline := time.After(60 * time.Second)
collect:
	for len(got) < n {
		select {
		case a := <-arrivals:
			if _, seen := got[a.fleet]; !seen && a.at.After(start) {
				got[a.fleet] = a.at.Sub(start)
			}
		case <-deadline:
			break collect
		}
	}
	cancel()
	wg.Wait()
	res := idleResult{mode: mode.name, fleets: n, txPerSecond: idle, allDelivered: len(got) == n}
	for _, d := range got {
		res.propagation = append(res.propagation, d)
	}
	sort.Slice(res.propagation, func(i, j int) bool { return res.propagation[i] < res.propagation[j] })
	op := fmt.Sprintf("%s %d fleets", mode.name, n)
	// A fleet that never learned of the change is what the test fails on.
	run.addMetrics(durationsMetric("propagation", op, res.propagation, n-len(got), 0), valueMetric("idle_db_transactions", op, "tx/s", idle))
	return res
}

func (r idleResult) String() string {
	return fmt.Sprintf("%-22s fleets=%-5d idle db transactions/s=%-8.0f propagation p50=%-8v p95=%-8v max=%-8v delivered=%v",
		r.mode, r.fleets, r.txPerSecond, r.percentile(0.5).Round(time.Millisecond), r.percentile(0.95).Round(time.Millisecond), r.percentile(1).Round(time.Millisecond), r.allDelivered)
}

func loadSizes(t *testing.T) []int {
	t.Helper()
	if os.Getenv("ROBOTELOS_LOAD") == "" {
		t.Skip("set ROBOTELOS_LOAD=1 to run the load tests")
	}
	if v := os.Getenv("ROBOTELOS_LOAD_FLEETS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			t.Fatalf("ROBOTELOS_LOAD_FLEETS=%q", v)
		}
		return []int{n}
	}
	return []int{100, 400}
}

var (
	pollingMode = waitMode{"polling every 200 ms", func(_ *testing.T, c *fleetsync.Coordinator) { c.SetPollInterval(200 * time.Millisecond) }}
	notifyMode  = waitMode{"notifications", func(t *testing.T, c *fleetsync.Coordinator) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		if err := c.StartNotifications(ctx); err != nil {
			t.Fatal(err)
		}
	}}
)

// TestLoadIdleFleetsPollingAgainstNotifications runs the same idle fleets under both ways of
// waiting and compares them: what waiting costs the database while nothing changes, and how long
// a change takes to reach every fleet. Opt in with ROBOTELOS_LOAD=1; ROBOTELOS_LOAD_FLEETS sets one size.
func TestLoadIdleFleetsPollingAgainstNotifications(t *testing.T) {
	sizes := loadSizes(t)
	names := make([]string, len(sizes))
	for i, n := range sizes {
		names[i] = strconv.Itoa(n)
	}
	run := startRun(t, "cp-load-idle-fleets", "load", "in-process", map[string]string{"accounts": "1", "fleets": strings.Join(names, ",")})
	for _, n := range sizes {
		t.Run(fmt.Sprintf("%d fleets", n), func(t *testing.T) {
			polling := measureIdleFleets(t, run, n, pollingMode)
			notify := measureIdleFleets(t, run, n, notifyMode)
			t.Log(polling)
			t.Log(notify)
			if !polling.allDelivered || !notify.allDelivered {
				t.Fatalf("not every fleet learned of the change: polling %v, notifications %v", polling.allDelivered, notify.allDelivered)
			}
			t.Logf("improvement: idle database transactions %.0f/s -> %.1f/s (%.0fx fewer); change reaches 95%% of fleets in %v instead of %v",
				polling.txPerSecond, notify.txPerSecond, polling.txPerSecond/max(notify.txPerSecond, 0.1),
				notify.percentile(0.95).Round(time.Millisecond), polling.percentile(0.95).Round(time.Millisecond))
			// The point of the change, stated as limits that leave room for a noisy machine.
			if notify.txPerSecond > polling.txPerSecond/10 {
				t.Errorf("idle cost with notifications = %.0f tx/s, want at most a tenth of polling's %.0f", notify.txPerSecond, polling.txPerSecond)
			}
			if notify.percentile(0.95) > polling.percentile(0.95)+50*time.Millisecond {
				t.Errorf("propagation p95 with notifications = %v, polling's = %v", notify.percentile(0.95), polling.percentile(0.95))
			}
		})
	}
}
