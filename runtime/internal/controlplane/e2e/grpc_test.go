//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// coordinatorServer runs the real coordinator gRPC server on a fixed address, so a test can
// stop it (an outage) and start it again where the agent expects it.
type coordinatorServer struct {
	t      *testing.T
	s      *stack.Stack
	addr   string
	server *grpc.Server
	wg     sync.WaitGroup
}

func startCoordinator(t *testing.T, s *stack.Stack, addr string) *coordinatorServer {
	t.Helper()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("listen on %s: %v", addr, err)
	}
	cs := &coordinatorServer{t: t, s: s, addr: l.Addr().String(), server: s.Coordinator.GRPCServer(slog.New(slog.NewTextHandler(io.Discard, nil)))}
	cs.wg.Add(1)
	go func() { defer cs.wg.Done(); _ = cs.server.Serve(l) }()
	t.Cleanup(cs.stop)
	return cs
}

func (c *coordinatorServer) stop() { c.server.Stop(); c.wg.Wait() }

func TestAFleetAgentFollowsTheControlPlaneOverTheNetworkAndThroughARealOutage(t *testing.T) {
	s := stack.New(t)
	s.Coordinator.SetPollInterval(10 * time.Millisecond)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	srv := startCoordinator(t, s, "127.0.0.1:0")
	addr := srv.addr

	control, err := fleet.Dial(fleet.DialOptions{Address: addr, Credential: fl.Token})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	releases := t.TempDir()
	rt, err := fleet.NewDirRuntime(releases)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := fleet.NewFileCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	agent, err := fleet.New(control, rt, nil, cache, fleet.Options{WaitTimeout: 100 * time.Millisecond, ResyncEvery: time.Hour, MinBackoff: 10 * time.Millisecond, MaxBackoff: 40 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx := s.Env.Ctx()

	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err := agent.Reconcile(ctx); err != nil {
		t.Fatalf("Reconcile over gRPC: %v", err)
	}
	releaseFile := filepath.Join(releases, tn.Account.ID, a.ID, "dev.release.json")
	got, err := os.ReadFile(releaseFile)
	if err != nil || fleet.ReleaseDigest(got) != v1.Digest {
		t.Fatalf("the release on disk = %v, %v, want the compiled artifact with digest %s", err, fleet.ReleaseDigest(got), v1.Digest)
	}
	// The fleet's report reaches the database after Reconcile returns, so settling right away can see "no fleet has
	// reported yet": settle and read again until the report is there.
	var st deploy.Status
	waitFor(t, 10*time.Second, func() bool {
		if _, err := s.Reconciler.Settle(ctx); err != nil {
			t.Fatal(err)
		}
		st, _ = s.Deploy.Status(ctx, tn.Developer, a.ID, "dev")
		return st.Phase == deploy.PhaseReady
	})
	if st.Phase != deploy.PhaseReady {
		t.Fatalf("status = %+v, want Ready, reported over the network", st)
	}

	// The network is cut: the server stops. The fleet keeps what it has, and says it is unreachable.
	srv.stop()
	v2 := s.Republish(t, tn, a.ID, 0.3)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err := agent.Reconcile(ctx); err == nil {
		t.Fatal("a reconcile with the server down reported success")
	}
	if got, _ := os.ReadFile(releaseFile); fleet.ReleaseDigest(got) != v1.Digest {
		t.Fatal("the fleet stopped serving R1 during the outage")
	}

	// The server returns on the same address; the running agent loop converges by itself.
	startCoordinator(t, s, addr)
	loop, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); _ = agent.Run(loop) }()
	waitFor(t, 15*time.Second, func() bool {
		got, _ := os.ReadFile(releaseFile)
		st, err := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev")
		return fleet.ReleaseDigest(got) == v2.Digest && err == nil && st.Phase == deploy.PhaseReady && st.DesiredGeneration == 2
	})
	cancel()
	<-done
	if _, err := s.Reconciler.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev"); st.Phase != deploy.PhaseReady || st.DesiredGeneration != 2 {
		t.Fatalf("after the outage status = %+v, want Ready at generation 2", st)
	}
}

func TestTheCoordinatorAuthenticatesEveryCallAndScopesItToTheCredentialsFleet(t *testing.T) {
	s := stack.New(t)
	t1, t2 := s.NewTenant(), s.NewTenant()
	mine := s.Env.NewFleet("nonprod", t1.Account)
	theirs := s.Env.NewFleet("nonprod", t2.Account)
	srv := startCoordinator(t, s, "127.0.0.1:0")
	ctx := s.Env.Ctx()
	for _, c := range []struct {
		tn stack.Tenant
		n  string
	}{{t1, "one"}, {t2, "two"}} {
		a, _ := s.Publish(t, c.tn, c.n)
		if _, err := s.Deploy.Deploy(ctx, c.tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
			t.Fatal(err)
		}
	}

	for name, token := range map[string]string{"no credential": "x", "a wrong credential": "fleet-wrong"} {
		c, _ := fleet.Dial(fleet.DialOptions{Address: srv.addr, Credential: token})
		_, err := c.Snapshot(ctx)
		if status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s: err = %v, want Unauthenticated", name, err)
		}
		_ = c.Close()
	}
	c, _ := fleet.Dial(fleet.DialOptions{Address: srv.addr, Credential: mine.Token})
	defer func() { _ = c.Close() }()
	snap, err := c.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.FleetID != mine.ID || len(snap.Items) != 1 || snap.Items[0].AccountID != t1.Account.ID {
		t.Fatalf("the snapshot a credential gets = %+v: it must be its own fleet's and nobody else's", snap)
	}
	if err := snap.Verify(); err != nil {
		t.Fatalf("a snapshot does not verify after a round trip over gRPC: %v", err)
	}
	// Reporting for an account that fleet was not granted is refused, whatever the request says.
	foreign := t2.Account.ID
	err = c.ReportStatus(ctx, []fleet.StatusReport{{AccountID: foreign, AgentID: "00000000-0000-0000-0000-000000000001", Environment: "dev", Generation: 1, Phase: "Ready"}})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a report for another account = %v, want PermissionDenied", err)
	}
	_ = theirs
	if !strings.HasPrefix(snap.Digest, "sha256:") {
		t.Fatal("no digest")
	}
}
