//go:build integration && k8se2e

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/internal/testpki"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/k8s"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// These tests run the control plane (real Postgres, real gRPC coordinator, reconciler) and the
// fleet agent on the host, against a kind cluster that runs the real operator. Prepare the
// cluster with `make test-k8s-e2e` or scripts/k8s-e2e.sh up. They skip without ROBOTELOS_K8S_CONTEXT.

const kindWait = 90 * time.Second

type kindHarness struct {
	*stack.Stack
	Cluster  *k8s.Cluster
	Tenant   stack.Tenant
	Fleet    platformtest.Fleet
	Admin    fleets.Admin
	Pools    *fleets.Service
	Releases string
	Coord    *mtlsRig
	pki      *testpki.CA
	agent    *k8s.FleetAgent
	cache    string
}

func newKindHarness(t *testing.T) *kindHarness {
	t.Helper()
	cluster := k8s.Require(t)
	s := stack.New(t)
	s.Coordinator.SetPollInterval(20 * time.Millisecond)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	adminID := uuid.NewString()
	pools, err := fleets.New(s.Env.Control, func(id string) bool { return id == adminID })
	if err != nil {
		t.Fatal(err)
	}
	h := &kindHarness{
		Stack: s, Cluster: cluster, Tenant: tn, Fleet: fl, Admin: fleets.Admin{UserID: adminID}, Pools: pools,
		Releases: t.TempDir(), cache: t.TempDir(),
	}
	// The agent authenticates as in production: a fleet certificate bound to the credential.
	h.pki = testpki.NewCA(t)
	h.Coord = startMTLS(t, s, h.pki, true)
	// The reconciler runs for the whole test, as it does in the reconciler role.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Reconciler.Run(ctx, 25*time.Millisecond) }()
	t.Cleanup(func() { cancel(); <-done })
	return h
}

// PutPool declares a shared pool of the stub runtime and arranges its removal from the cluster.
func (h *kindHarness) PutPool(t *testing.T, name string, lo, hi int) fleets.Pool {
	t.Helper()
	profile, _ := json.Marshal(map[string]any{"image": k8s.StubRuntimeImage})
	t.Cleanup(func() { h.Cluster.DeletePool(name) }) // runs after the agent is stopped
	p, err := h.Pools.PutRuntimePool(h.Env.Ctx(), h.Admin, h.Fleet.ID, fleets.PoolSpec{Name: name, Profile: profile, ReplicasMin: lo, ReplicasMax: hi})
	if err != nil {
		t.Fatalf("PutRuntimePool: %v", err)
	}
	return p
}

// StartAgent runs the fleet agent process against the coordinator and the cluster.
func (h *kindHarness) StartAgent(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	certFile, keyFile := h.pki.Client(t, fleet.IdentityURI(h.Fleet.ID)).WriteFiles(t, dir, "fleet")
	h.agent = h.Cluster.StartFleetAgent(k8s.AgentConfig{
		Coordinator: h.Coord.addr, Credential: h.Fleet.Token, ReleaseDir: h.Releases, CacheDir: h.cache,
		CAFile: h.pki.WriteCA(t, dir, "ca"), CertFile: certFile, KeyFile: keyFile,
	})
}

func (h *kindHarness) PoolStatus(t *testing.T, name string) fleets.Pool {
	t.Helper()
	p, err := h.Pools.GetRuntimePool(h.Env.Ctx(), h.Admin, h.Fleet.ID, name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (h *kindHarness) WaitDeploymentReady(t *testing.T, name string, replicas int) {
	t.Helper()
	h.Cluster.Eventually(kindWait, "deployment "+name+" to have ready replicas", func() bool {
		d, ok := h.Cluster.JSON("deployment", name)
		return ok && k8s.Number(d, "status", "readyReplicas") >= replicas
	})
}

func TestKindPoolIsProjectedBuiltByTheOperatorAndReportedBack(t *testing.T) {
	h := newKindHarness(t)
	p := h.PutPool(t, "shared-a", 1, 2)
	h.StartAgent(t)

	// The projector wrote the intent; it names where it came from.
	h.Cluster.Eventually(kindWait, "the AgentRuntimePool to exist", func() bool { _, ok := h.Cluster.JSON("agentruntimepool", "shared-a"); return ok })
	crd, _ := h.Cluster.JSON("agentruntimepool", "shared-a")
	if uid, _ := k8s.Path(crd, "spec", "sourceUID"); uid != p.ID {
		t.Fatalf("spec.sourceUID = %v, want the control plane's pool id %s", uid, p.ID)
	}
	// The operator, running in the cluster, built exactly one workload for the pool.
	h.WaitDeploymentReady(t, "shared-a", 1)
	if _, ok := h.Cluster.JSON("service", "shared-a"); !ok {
		t.Fatal("the operator created no Service for the pool")
	}
	if _, ok := h.Cluster.JSON("horizontalpodautoscaler", "shared-a"); !ok {
		t.Fatal("min != max must give the pool an autoscaler")
	}
	// What the cluster observed comes back to the control plane as status, keyed by generation.
	h.Cluster.Eventually(kindWait, "the control plane to learn the pool is ready", func() bool {
		got := h.PoolStatus(t, "shared-a")
		return got.InSync && got.ReadyReplicas >= 1
	})
}

func TestKindPoolChangesAndRemovalFollowTheControlPlane(t *testing.T) {
	h := newKindHarness(t)
	h.PutPool(t, "shared-b", 1, 1)
	h.StartAgent(t)
	h.WaitDeploymentReady(t, "shared-b", 1)

	profile, _ := json.Marshal(map[string]any{"image": k8s.StubRuntimeImage})
	if _, err := h.Pools.PutRuntimePool(h.Env.Ctx(), h.Admin, h.Fleet.ID, fleets.PoolSpec{Name: "shared-b", Profile: profile, ReplicasMin: 2, ReplicasMax: 2}); err != nil {
		t.Fatal(err)
	}
	h.WaitDeploymentReady(t, "shared-b", 2)
	h.Cluster.Eventually(kindWait, "the new generation to be observed", func() bool {
		got := h.PoolStatus(t, "shared-b")
		return got.InSync && got.Generation == 2 && got.ReadyReplicas == 2
	})

	if err := h.Pools.DeleteRuntimePool(h.Env.Ctx(), h.Admin, h.Fleet.ID, "shared-b"); err != nil {
		t.Fatal(err)
	}
	h.Cluster.Eventually(kindWait, "the pool and its workload to be removed", func() bool {
		_, pool := h.Cluster.JSON("agentruntimepool", "shared-b")
		_, dep := h.Cluster.JSON("deployment", "shared-b")
		return !pool && !dep
	})
}

func TestKindADeploymentIsReadyWhileAPoolServes(t *testing.T) {
	h := newKindHarness(t)
	h.PutPool(t, "shared-c", 1, 1)
	h.StartAgent(t)
	ctx := h.Env.Ctx()

	a, v1 := h.Publish(t, h.Tenant, "support")
	if _, err := h.Deploy.Deploy(ctx, h.Tenant.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	releaseFile := filepath.Join(h.Releases, h.Tenant.Account.ID, a.ID, "dev.release.json")
	h.Cluster.Eventually(kindWait, "the fleet to serve the release and the control plane to report Ready", func() bool {
		got, _ := os.ReadFile(releaseFile)
		st, err := h.Deploy.Status(ctx, h.Tenant.Developer, a.ID, "dev")
		return fleet.ReleaseDigest(got) == v1.Digest && err == nil && st.Phase == deploy.PhaseReady
	})
	// A release is not infrastructure: deploying it changed no workload in the cluster.
	h.WaitDeploymentReady(t, "shared-c", 1)
	if d, _ := h.Cluster.JSON("deployment", "shared-c"); k8s.Number(d, "metadata", "generation") != 1 {
		t.Fatalf("the pool's Deployment changed generation after a release deploy: %v", d["metadata"])
	}
}

func TestKindPoolsKeepServingThroughAControlPlaneOutageAndAnOperatorRestart(t *testing.T) {
	h := newKindHarness(t)
	h.PutPool(t, "shared-d", 1, 1)
	h.StartAgent(t)
	h.WaitDeploymentReady(t, "shared-d", 1)

	// The control plane's coordinator goes away. Nothing in the cluster may change.
	h.Coord.stop()
	time.Sleep(3 * time.Second)
	if d, _ := h.Cluster.JSON("deployment", "shared-d"); k8s.Number(d, "status", "readyReplicas") != 1 {
		t.Fatal("the pool stopped serving when the control plane became unreachable")
	}

	// The operator pod is killed. Kubernetes restarts it, and the pool is intact and still owned.
	if _, err := h.Cluster.Kubectl("-n", k8s.Namespace, "delete", "pod", "-l", "app=robotelos-runtime-operator", "--wait=true"); err != nil {
		t.Fatal(err)
	}
	h.Cluster.Eventually(kindWait, "the operator to be running again", func() bool {
		d, ok := h.Cluster.JSON("deployment", "robotelos-runtime-operator")
		return ok && k8s.Number(d, "status", "readyReplicas") == 1
	})
	if d, _ := h.Cluster.JSON("deployment", "shared-d"); k8s.Number(d, "status", "readyReplicas") != 1 {
		t.Fatal("the pool was disturbed by an operator restart")
	}
}
