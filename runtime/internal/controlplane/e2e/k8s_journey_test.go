//go:build integration && k8se2e

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/internal/testpki"
	"github.com/robotelos/robotelos/platform"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/k8s"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// clusterFleet is one fleet that lives in one kind cluster: a real fleet agent process with that
// cluster's credentials, the operator in the cluster, and a data database of its own.
type clusterFleet struct {
	cluster *k8s.Cluster
	fleet   platformtest.Fleet
	data    *dataSite
	pool    string // the shared runtime pool of this fleet
	poolID  string // its id in the control plane
	// workload is the generation of the pool's Deployment, to show that releases never touch it.
	workload int
}

func (c *clusterFleet) poolObject(t *testing.T, name string) (map[string]any, bool) {
	t.Helper()
	return c.cluster.JSON("agentruntimepool", name)
}

func (c *clusterFleet) deploymentGeneration(t *testing.T) (generation, ready int) {
	t.Helper()
	d, ok := c.cluster.JSON("deployment", c.pool)
	if !ok {
		return 0, 0
	}
	return k8s.Number(d, "metadata", "generation"), k8s.Number(d, "status", "readyReplicas")
}

// TestKindJourneyAcrossANonprodAndAProdCluster runs the whole journey with two real Kubernetes
// clusters standing for the two fleet classes. robotelos-nonprod serves dev and stg and robotelos-prod
// serves prod. In each runs the real operator; next to each runs a real fleet agent binary that
// holds only that cluster's credentials and writes releases into that cluster's own data
// database. The control plane, with PostgreSQL, runs in the test process, and the agents reach it
// over mutual TLS bound to their fleet. Prepare the clusters with `make test-k8s-e2e`.
func TestKindJourneyAcrossANonprodAndAProdCluster(t *testing.T) {
	nonprodCluster := k8s.RequireNamed(t, "NONPROD")
	prodCluster := k8s.RequireNamed(t, "PROD")
	if nonprodCluster.Context == prodCluster.Context {
		t.Fatalf("the nonprod and prod clusters must be two clusters, both are %s", nonprodCluster.Context)
	}

	s := stack.New(t)
	s.Coordinator.SetPollInterval(20 * time.Millisecond)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	ca := testpki.NewCA(t)
	rig := startTransports(t, s, ca, true)

	// The reconciler runs for the whole test, as it does in the reconciler role.
	runReconciler(t, s)
	// A real cluster is slower than the test process: the calls get a deadline of their own.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	mk := func(cluster *k8s.Cluster, class, pool string) *clusterFleet {
		data := platformtest.NewDataDB(t)
		reader, err := releasestore.NewReader(data.App)
		if err != nil {
			t.Fatal(err)
		}
		return &clusterFleet{cluster: cluster, fleet: s.Env.NewFleet(class, tn.Account), data: &dataSite{data: data, reader: reader}, pool: pool}
	}
	nonprod := mk(nonprodCluster, "nonprod", "pool-nonprod")
	prod := mk(prodCluster, "prod", "pool-prod")

	// Each fleet's pool intent is declared in the control plane by a platform administrator.
	admin, err := platform.Dial(platform.Options{Address: api.Addr, Token: stack.Token(api.AdminID)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()
	profile, _ := structpb.NewStruct(map[string]any{"image": k8s.StubRuntimeImage})
	for _, f := range []*clusterFleet{nonprod, prod} {
		t.Cleanup(func() { f.cluster.DeletePool(f.pool) }) // runs after the agent has stopped
		p, err := admin.Fleets.PutRuntimePool(ctx, &controlplanev1.PutRuntimePoolRequest{FleetId: f.fleet.ID, Name: f.pool, Profile: profile, ReplicasMin: 1, ReplicasMax: 1})
		if err != nil {
			t.Fatalf("PutRuntimePool %s: %v", f.pool, err)
		}
		f.poolID = p.GetId()
	}

	// One real fleet agent per cluster. The nonprod agent speaks gRPC. The prod agent is told that
	// gRPC does not work on its network and uses the WebSocket fallback, with the same credential
	// and the same fleet certificate.
	agents := map[*clusterFleet]*k8s.FleetAgent{}
	for _, f := range []*clusterFleet{nonprod, prod} {
		dir := t.TempDir()
		certFile, keyFile := ca.Client(t, fleet.IdentityURI(f.fleet.ID)).WriteFiles(t, dir, "fleet")
		cfg := k8s.AgentConfig{
			Credential: f.fleet.Token, CacheDir: t.TempDir(), DataDatabaseURL: f.data.data.WriterURL,
			CAFile: ca.WriteCA(t, dir, "ca"), CertFile: certFile, KeyFile: keyFile,
		}
		if f == prod {
			cfg.Transport, cfg.URL = "http", rig.url
		} else {
			cfg.Coordinator = rig.grpcAddr
		}
		agents[f] = f.cluster.StartFleetAgent(cfg)
	}
	await := func(t *testing.T, what string, cond func() bool) {
		t.Helper()
		nonprodCluster.Eventually(2*kindWait, what, cond)
	}

	// Each cluster builds its own pool, from its own fleet's intent, and nothing of the other's.
	checkClusters := func(t *testing.T, checkpoint string) {
		t.Helper()
		for _, f := range []*clusterFleet{nonprod, prod} {
			other := prod
			if f == prod {
				other = nonprod
			}
			await(t, f.pool+" to be ready in "+f.cluster.Context, func() bool { _, ready := f.deploymentGeneration(t); return ready >= 1 })
			obj, ok := f.poolObject(t, f.pool)
			if !ok {
				t.Fatalf("%s: %s has no pool %s", checkpoint, f.cluster.Context, f.pool)
			}
			if uid, _ := k8s.Path(obj, "spec", "sourceUID"); uid != f.poolID {
				t.Fatalf("%s: the pool in %s names source %v, want its fleet's pool %s from the control plane", checkpoint, f.cluster.Context, uid, f.poolID)
			}
			if _, found := f.poolObject(t, other.pool); found {
				t.Fatalf("%s: %s holds the pool %s of the other cluster", checkpoint, f.cluster.Context, other.pool)
			}
			// Releases are data, not infrastructure: the pool's workload never changes because of them.
			generation, _ := f.deploymentGeneration(t)
			if f.workload == 0 {
				f.workload = generation
			} else if generation != f.workload {
				t.Fatalf("%s: the workload of %s changed generation from %d to %d because of a release", checkpoint, f.pool, f.workload, generation)
			}
		}
		await(t, "the control plane to see both pools ready", func() bool {
			for _, f := range []*clusterFleet{nonprod, prod} {
				p, err := admin.Fleets.GetRuntimePool(ctx, &controlplanev1.RuntimePoolRequest{FleetId: f.fleet.ID, Name: f.pool})
				if err != nil || !p.GetInSync() || p.GetReadyReplicas() < 1 {
					return false
				}
			}
			return true
		})
	}
	checkClusters(t, "before the first deployment")
	// Each agent reached the coordinator over the transport it was given.
	if log := agents[nonprod].Log(); !strings.Contains(log, `"transports":["grpc"]`) {
		t.Fatalf("the nonprod agent did not start on gRPC:\n%s", log)
	}
	if log := agents[prod].Log(); !strings.Contains(log, `"transports":["ws"]`) {
		t.Fatalf("the prod agent did not start on WebSocket:\n%s", log)
	}

	j := &journey{
		s: s, tn: tn, api: api, nonprod: nonprod.data, prod: prod.data,
		until: func(t *testing.T, what string, cond func() bool) { t.Helper(); await(t, what, cond) },
		quiet: func(t *testing.T) { t.Helper(); time.Sleep(2 * time.Second) },
		hook:  func(t *testing.T, checkpoint string) { t.Helper(); checkClusters(t, checkpoint) },
	}
	j.run(t)
}

// runReconciler runs the control plane's reconciler until the test ends.
func runReconciler(t *testing.T, s *stack.Stack) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Reconciler.Run(ctx, 25*time.Millisecond) }()
	t.Cleanup(func() { cancel(); <-done })
}
