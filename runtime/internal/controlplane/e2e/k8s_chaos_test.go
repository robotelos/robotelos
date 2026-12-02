//go:build integration && k8se2e

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/internal/testpki"
	"github.com/robotelos/robotelos/platform"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/k8s"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// pointerWatch samples a data database's pointer and keeps every state it saw, to prove afterwards
// that a fault never moved the fleet backwards and never made it serve something that was not published.
type pointerWatch struct {
	mu      sync.Mutex
	seen    []pointerState
	stop    chan struct{}
	stopped sync.WaitGroup
}

type pointerState struct {
	digest     string
	generation int64
	at         time.Time
}

func watchPointer(site *dataSite, account, agent, env string) *pointerWatch {
	w := &pointerWatch{stop: make(chan struct{})}
	w.stopped.Go(func() {
		for {
			select {
			case <-w.stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
			if d, _, g, _, ok := site.active(account, agent, env); ok {
				w.mu.Lock()
				if n := len(w.seen); n == 0 || w.seen[n-1].generation != g || w.seen[n-1].digest != d {
					w.seen = append(w.seen, pointerState{d, g, time.Now()})
				}
				w.mu.Unlock()
			}
		}
	})
	return w
}

func (w *pointerWatch) finish() []pointerState {
	close(w.stop)
	w.stopped.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]pointerState(nil), w.seen...)
}

// TestChaosFleetSyncSurvivesNetworkAndPodFaults runs the fleet agent as a pod in a kind cluster, with
// the control plane (PostgreSQL, coordinator, reconciler) and the data database on the host, and
// has Chaos Mesh break what lies between them and what lives in the cluster. What must hold is
// what the design promises: a cut off fleet keeps serving what it had, nothing it serves is ever
// older than before or unpublished, and once the fault is lifted it converges by itself.
//
// Prepare: scripts/k8s-e2e.sh up, then scripts/k8s-e2e.sh chaos. Run: ROBOTELOS_CHAOS=1.
func TestChaosFleetSyncSurvivesNetworkAndPodFaults(t *testing.T) {
	if os.Getenv("ROBOTELOS_CHAOS") == "" {
		t.Skip("set ROBOTELOS_CHAOS=1 to run the chaos tests")
	}
	cluster := k8s.RequireNamed(t, "NONPROD")
	cluster.RequireChaosMesh()

	s := stack.New(t)
	s.Coordinator.SetBookmarkInterval(5 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	if err := s.Coordinator.StartNotifications(ctx); err != nil {
		t.Fatal(err)
	}
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	ca := testpki.NewCA(t)
	// The agent is in a container: the coordinator listens on every interface and is named as the container reaches it.
	rig := startTransportsOn(t, s, ca, true, "0.0.0.0", []string{k8s.HostName, "127.0.0.1"})
	go func() { _ = s.Reconciler.Run(ctx, 25*time.Millisecond) }()

	data := platformtest.NewDataDB(t)
	reader, _ := releasestoreReader(t, data)
	site := &dataSite{data: data, reader: reader}
	fl := s.Env.NewFleet("nonprod", tn.Account)
	developer := dialAPI(t, api, tn.Developer.UserID)
	admin, err := platform.Dial(platform.Options{Address: api.Addr, Token: stack.Token(api.AdminID)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()

	profile, _ := structpb.NewStruct(map[string]any{"image": k8s.StubRuntimeImage})
	const pool = "pool-chaos"
	cluster.Delete("agentruntimepool", pool)
	t.Cleanup(func() { cluster.DeletePool(pool) })
	putPool := func(replicas int32) {
		t.Helper()
		if _, err := admin.Fleets.PutRuntimePool(ctx, &controlplanev1.PutRuntimePoolRequest{FleetId: fl.ID, Name: pool, Profile: profile, ReplicasMin: replicas, ReplicasMax: replicas}); err != nil {
			t.Fatalf("PutRuntimePool: %v", err)
		}
	}
	putPool(1)

	// The agent, in the cluster, with its credential, its certificate and the way to the data database.
	dir := t.TempDir()
	cert := ca.Client(t, fleet.IdentityURI(fl.ID))
	certFile, keyFile := cert.WriteFiles(t, dir, "fleet")
	read := func(p string) string { b, err := os.ReadFile(p); must(t, err); return string(b) }
	dbURL, err := url.Parse(data.WriterURL)
	must(t, err)
	_, dbPort, _ := net.SplitHostPort(dbURL.Host)
	dbURL.Host = net.JoinHostPort(k8s.HostName, dbPort)
	cluster.DeployAgent(k8s.AgentSettings{Address: rig.grpcAddr, URL: rig.url, Files: map[string]string{
		"credential": fl.Token, "ca.pem": string(ca.PEM), "tls.crt": read(certFile), "tls.key": read(keyFile), "data-database-url": dbURL.String(),
	}})
	fail := func(what string) {
		t.Helper()
		t.Fatalf("%s\n--- agent log ---\n%s", what, cluster.AgentLog())
	}
	cluster.Eventually(3*time.Minute, "the agent to connect to the control plane", func() bool {
		o, err := s.Coordinator.Observed(ctx, fl.ID)
		return err == nil && o.Session.Epoch != ""
	})

	// Four versions of one agent, deployed one after the other.
	a, v1 := s.Publish(t, tn, "support")
	versions := []string{v1.Digest}
	for i := range 3 {
		v := s.Republish(t, tn, a.ID, 0.2+float64(i)/10)
		versions = append(versions, v.Digest)
	}
	known := map[string]bool{}
	for _, d := range versions {
		known[d] = true
	}
	watch := watchPointer(site, tn.Account.ID, a.ID, "dev")

	var generation int64
	deployVersion := func(n int) {
		t.Helper()
		if _, err := developer.Deployments.DeployAgentRelease(ctx, &controlplanev1.DeployAgentReleaseRequest{AccountId: tn.Account.ID, AgentId: a.ID, Environment: "dev", Version: int32(n), ExpectedGeneration: generation}); err != nil {
			t.Fatalf("deploy v%d: %v", n, err)
		}
		generation++
	}
	pointerAt := func(n int) bool {
		d, _, g, st, ok := site.active(tn.Account.ID, a.ID, "dev")
		return ok && d == versions[n-1] && g == int64(n) && st == "ACTIVE"
	}
	ready := func() bool {
		st, err := developer.Deployments.GetDeploymentStatus(ctx, &controlplanev1.GetDeploymentStatusRequest{AccountId: tn.Account.ID, AgentId: a.ID, Environment: "dev"})
		return err == nil && st.GetPhase() == "Ready"
	}
	converge := func(n int, within time.Duration) time.Duration {
		t.Helper()
		start := time.Now()
		deadline := time.Now().Add(within)
		for time.Now().Before(deadline) {
			if pointerAt(n) && ready() {
				return time.Since(start)
			}
			time.Sleep(200 * time.Millisecond)
		}
		fail("the fleet did not converge on version " + string(rune('0'+n)) + " within " + within.String())
		return 0
	}

	// 0. Without faults.
	deployVersion(1)
	t.Logf("no fault: version 1 applied and Ready after %v", converge(1, 2*time.Minute).Round(time.Millisecond))
	cluster.Eventually(2*time.Minute, "the pool to be ready in the cluster", func() bool {
		d, ok := cluster.JSON("deployment", pool)
		return ok && k8s.Number(d, "status", "readyReplicas") >= 1
	})

	// 1. The network between the agent and the control plane is cut.
	exp := cluster.Partition("cut-agent-off", k8s.AgentLabel, []string{k8s.HostName}, 2*time.Minute)
	exp.WaitInjected()
	deployVersion(2)
	time.Sleep(16 * time.Second)
	if !pointerAt(1) {
		fail("a fleet that was cut off stopped serving version 1")
	}
	obs, _ := s.Coordinator.Observed(ctx, fl.ID)
	if age := time.Since(obs.Session.LastSeenAt); age < 8*time.Second {
		t.Fatalf("a fleet that is cut off was last seen %v ago: the control plane cannot tell that it has gone quiet", age)
	}
	t.Logf("cut off for 20 s: still serving version 1, and the control plane saw it had been silent for %v", time.Since(obs.Session.LastSeenAt).Round(time.Second))
	exp.Stop()
	t.Logf("partition lifted: version 2 applied and Ready after %v", converge(2, 3*time.Minute).Round(time.Millisecond))

	// 2. The network is slow and loses packets.
	exps := cluster.Degrade("bad-network", k8s.AgentLabel, []string{k8s.HostName}, time.Second, 300*time.Millisecond, 10, 3*time.Minute)
	for _, e := range exps {
		e.WaitInjected()
	}
	deployVersion(3)
	slow := converge(3, 5*time.Minute)
	t.Logf("1 s delay with jitter and 10%% loss: version 3 applied and Ready after %v", slow.Round(time.Millisecond))
	if slow < 1500*time.Millisecond {
		t.Fatalf("version 3 arrived after %v: the degraded network had no visible effect, so this experiment proved nothing", slow)
	}
	for _, e := range exps {
		e.Stop()
	}

	// 3. The agent pod is killed, and a deployment is made while it is gone. Its replacement has no
	// cache (the cache is an emptyDir), so it must fetch everything again.
	podName := func() string {
		out, _ := cluster.Kubectl("-n", k8s.Namespace, "get", "pod", "-l", "app="+k8s.AgentLabel, "-o", "jsonpath={.items[*].metadata.name}")
		return strings.TrimSpace(out)
	}
	before := podName()
	cluster.KillPod("kill-agent", k8s.AgentLabel).WaitInjected()
	cluster.Eventually(time.Minute, "the agent pod to be replaced", func() bool { return podName() != before })
	deployVersion(4)
	t.Logf("agent pod killed, version 4 deployed while it was gone: applied and Ready after %v", converge(4, 4*time.Minute).Round(time.Millisecond))
	if after := podName(); after == before || strings.Contains(after, before) {
		t.Fatalf("the agent pod is still %q: it was not replaced", after)
	}

	// 4. The operator pod is killed while the pool changes.
	putPool(2)
	cluster.KillPod("kill-operator", "robotelos-runtime-operator").WaitInjected()
	cluster.Eventually(4*time.Minute, "the pool to have two ready replicas after the operator restarted", func() bool {
		d, ok := cluster.JSON("deployment", pool)
		return ok && k8s.Number(d, "status", "readyReplicas") >= 2
	})
	cluster.Eventually(2*time.Minute, "the control plane to see the pool in sync with two ready", func() bool {
		p, err := admin.Fleets.GetRuntimePool(ctx, &controlplanev1.RuntimePoolRequest{FleetId: fl.ID, Name: pool})
		return err == nil && p.GetInSync() && p.GetReadyReplicas() >= 2
	})

	// What the faults must never have caused.
	states := watch.finish()
	var last int64
	for _, st := range states {
		if st.generation < last {
			t.Errorf("the pointer moved back from generation %d to %d", last, st.generation)
		}
		if !known[st.digest] {
			t.Errorf("the fleet served %s, which was never published", st.digest)
		}
		last = st.generation
	}
	if n := site.count(t, "compiled_releases"); n != 4 {
		t.Errorf("the data database holds %d compiled releases, want the 4 published ones, each once", n)
	}
	if o, err := developer.Overview(ctx, tn.Account.ID); err != nil || cell(t, o, "support", "dev").Sync != platform.Synced || cell(t, o, "support", "dev").Health != platform.Healthy {
		t.Errorf("after every fault the overview = %+v, %v, want Synced and Healthy", o.Counts, err)
	}
	if st, _ := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev"); st.Phase != deploy.PhaseReady || st.DesiredGeneration != 4 {
		t.Errorf("deployment status after every fault = %+v", st)
	}
	if log := cluster.AgentLog(); strings.Contains(log, "panic") {
		t.Errorf("the agent panicked:\n%s", log)
	}
	t.Logf("the pointer went through %d states, never backwards: %v", len(states), summarize(states))
}

func summarize(states []pointerState) []int64 {
	var out []int64
	for _, s := range states {
		out = append(out, s.generation)
	}
	return out
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
