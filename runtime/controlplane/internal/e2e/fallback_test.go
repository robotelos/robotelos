//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/fleetlink"
	"github.com/robotelos/robotelos/internal/testpki"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// transportRig is the coordinator reachable two ways, as a deployment offers it: gRPC, and the HTTP/1.1
// endpoint (the grpc-gateway mapping of the same services) on a second listener behind a proxy that passes
// TLS through. Both use TLS that verifies client certificates against the CA.
type transportRig struct {
	t        *testing.T
	s        *stack.Stack
	ca       *testpki.CA
	grpcAddr string
	// url is the HTTP/1.1 endpoint, behind a proxy that passes TLS through.
	url string
	// stopGRPC stops the gRPC listener, as a failure of that path does.
	stopGRPC func()
}

func startTransports(t *testing.T, s *stack.Stack, ca *testpki.CA, bind bool) *transportRig {
	t.Helper()
	return startTransportsOn(t, s, ca, bind, "127.0.0.1", []string{"127.0.0.1"})
}

// startTransportsOn serves the transports on listenHost, with a server certificate for hosts. A test
// whose agent runs in a container listens on every interface (0.0.0.0) and names the host by the
// name that the container reaches it by.
func startTransportsOn(t *testing.T, s *stack.Stack, ca *testpki.CA, bind bool, listenHost string, hosts []string) *transportRig {
	t.Helper()
	server := ca.Server(t, hosts...)
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{server.TLS}, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.Pool()}
	if bind {
		s.Coordinator.RequireFleetCertificate()
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	l, err := net.Listen("tcp", net.JoinHostPort(listenHost, "0"))
	if err != nil {
		t.Fatal(err)
	}
	gs := s.Coordinator.GRPCServer(logger, grpc.Creds(credentials.NewTLS(tlsConfig)))
	var wg sync.WaitGroup
	wg.Go(func() { _ = gs.Serve(l) })
	stop := func() { gs.Stop(); wg.Wait() }
	t.Cleanup(stop)

	// The grpc-gateway endpoint speaks HTTP/1.1 only and sits behind a proxy that copies bytes and does not
	// terminate TLS, as a network that cannot carry HTTP/2 offers it.
	gw, err := s.Coordinator.NewGateway(logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	gl, err := net.Listen("tcp", net.JoinHostPort(listenHost, "0"))
	if err != nil {
		t.Fatal(err)
	}
	gwTLS := tlsConfig.Clone()
	gwTLS.NextProtos = []string{"http/1.1"}
	gs2 := &http.Server{Handler: gw, TLSConfig: gwTLS, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = gs2.ServeTLS(gl, "", "") }()
	t.Cleanup(func() { _ = gs2.Close() })
	proxy := passthroughProxy(t, listenHost, gl.Addr().String())
	_, gport, _ := net.SplitHostPort(l.Addr().String())
	_, pport, _ := net.SplitHostPort(proxy)
	return &transportRig{
		t: t, s: s, ca: ca, grpcAddr: net.JoinHostPort(hosts[0], gport), url: "https://" + net.JoinHostPort(hosts[0], pport), stopGRPC: stop,
	}
}

// control dials one transport the way an agent does, with a client certificate when given.
func (r *transportRig) control(transport, credential string, cert *testpki.Pair, trust *testpki.CA) *fleet.GRPCControl {
	r.t.Helper()
	dir := r.t.TempDir()
	files := fleet.TLSFiles{CAFile: trust.WriteCA(r.t, dir, "ca")}
	if cert != nil {
		files.CertFile, files.KeyFile = cert.WriteFiles(r.t, dir, "client")
	}
	cfg, err := fleet.ClientTLS(files)
	if err != nil {
		r.t.Fatal(err)
	}
	var control *fleet.GRPCControl
	switch transport {
	case "grpc":
		control, err = fleet.Dial(fleet.DialOptions{Address: r.grpcAddr, Credential: credential, TLS: cfg})
	case "http":
		var c *fleetlink.GatewayClient
		if c, err = fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: r.url, Credential: credential, TLS: cfg}); err == nil {
			control = fleet.NewClientControl(c, c)
		}
	default:
		r.t.Fatalf("unknown transport %q", transport)
	}
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = control.Close() })
	return control
}

var allTransports = []string{"grpc", "http"}

// Every transport must give the same answers: this is the contract of the fleet sync operations,
// run against gRPC and the HTTP/1.1 endpoint, with the real coordinator and PostgreSQL.
func TestEveryFleetTransportGivesTheSameAnswers(t *testing.T) {
	s := stack.New(t)
	s.Coordinator.SetPollInterval(10 * time.Millisecond)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	other := s.Env.NewFleet("nonprod", tn.Account)
	ca := testpki.NewCA(t)
	rig := startTransports(t, s, ca, true)
	good := ca.Client(t, fleet.IdentityURI(fl.ID))
	ctx := s.Env.Ctx()
	a, _ := s.Publish(t, tn, "support")

	for i, transport := range allTransports {
		t.Run(transport, func(t *testing.T) {
			c := rig.control(transport, fl.Token, &good, ca)

			snap, err := c.Snapshot(ctx)
			if err != nil || snap.FleetID != fl.ID {
				t.Fatalf("Snapshot = %+v, %v, want the fleet's own", snap, err)
			}
			if err := snap.Verify(); err != nil {
				t.Fatalf("the snapshot does not verify: %v", err)
			}

			// A wait with nothing new returns after the wait, with the current revision.
			start := time.Now()
			rev, err := c.WaitRevision(ctx, snap.Revision, 300*time.Millisecond)
			if err != nil || rev != snap.Revision || time.Since(start) < 250*time.Millisecond || time.Since(start) > 5*time.Second {
				t.Fatalf("an idle WaitRevision = %d, %v after %v, want the same revision after about 300 ms", rev, err, time.Since(start))
			}

			// A change wakes the wait early with the new revision.
			woke := make(chan int64, 1)
			go func() { r, _ := c.WaitRevision(ctx, snap.Revision, 20*time.Second); woke <- r }()
			time.Sleep(200 * time.Millisecond)
			v := s.Republish(t, tn, a.ID, 0.1+float64(i+1)/100)
			if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: v.Number, Environment: "dev", ExpectedGeneration: currentGeneration(t, s, tn, a.ID)}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Reconciler.Dispatch(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-woke:
				if got <= snap.Revision {
					t.Fatalf("the wait returned revision %d, want one above %d", got, snap.Revision)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("a deployment did not wake the wait")
			}

			// Reports are accepted and are the fleet's own.
			if err := c.ReportStatus(ctx, []fleet.StatusReport{{AccountID: tn.Account.ID, AgentID: a.ID, Environment: "dev", Generation: 1, Phase: "Applied", Digest: "sha256:x"}}); err != nil {
				t.Fatalf("ReportStatus: %v", err)
			}
			if err := c.ReportPools(ctx, nil); err != nil {
				t.Fatalf("ReportPools: %v", err)
			}
		})
	}

	// The refusals are the same too.
	otherCert := ca.Client(t, fleet.IdentityURI(other.ID))
	foreign := testpki.NewCA(t).Client(t, fleet.IdentityURI(fl.ID))
	for _, transport := range allTransports {
		t.Run(transport+"-refusals", func(t *testing.T) {
			if _, err := rig.control(transport, "fleet-not-a-credential", &good, ca).Snapshot(ctx); status.Code(err) != codes.Unauthenticated {
				t.Errorf("an unknown credential = %v, want Unauthenticated", err)
			}
			if _, err := rig.control(transport, fl.Token, &otherCert, ca).Snapshot(ctx); status.Code(err) != codes.PermissionDenied {
				t.Errorf("another fleet's certificate with this fleet's credential = %v, want PermissionDenied", err)
			}
			for name, cert := range map[string]*testpki.Pair{"no certificate": nil, "a certificate of another CA": &foreign} {
				snap, err := rig.control(transport, fl.Token, cert, ca).Snapshot(ctx)
				if err == nil {
					t.Errorf("%s was served: %+v", name, snap)
				}
			}
		})
	}
}

func currentGeneration(t *testing.T, s *stack.Stack, tn stack.Tenant, agent string) int64 {
	t.Helper()
	st, err := s.Deploy.Status(s.Env.Ctx(), tn.Developer, agent, "dev")
	if err != nil {
		return 0
	}
	return st.DesiredGeneration
}

// blackhole is an address where a TCP connection is accepted and nothing is ever answered, which
// is what a middlebox that breaks HTTP/2 looks like to a gRPC client.
func blackhole(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = l.Close()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
	})
	return l.Addr().String()
}

// runAgent runs a real fleet agent over the link, activating releases in a data database of its own.
func runAgent(t *testing.T, link *fleetlink.Link, data *platformtest.DataDB) {
	t.Helper()
	writer, err := releasestore.NewWriter(data.Writer)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := fleet.NewFileCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	opts := fast()
	opts.Marks = writer // the Writer stores revisions, so the agent reads its marks
	agent, err := fleet.New(link, writer, nil, cache, opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = agent.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
}

func (r *transportRig) link(t *testing.T, fl platformtest.Fleet, grpcAddr string) *fleetlink.Link {
	t.Helper()
	dir := t.TempDir()
	cert := r.ca.Client(t, fleet.IdentityURI(fl.ID))
	certFile, keyFile := cert.WriteFiles(t, dir, "fleet")
	cfg, err := fleet.ClientTLS(fleet.TLSFiles{CAFile: r.ca.WriteCA(t, dir, "ca"), CertFile: certFile, KeyFile: keyFile})
	if err != nil {
		t.Fatal(err)
	}
	l, err := fleetlink.Dial(fleetlink.Options{
		GRPCAddress: grpcAddr, URL: r.url, Credential: fl.Token, TLS: cfg,
		ProbeTimeout: 500 * time.Millisecond, RetryPreferredEvery: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// deployAndAwait deploys a version and waits until the fleet's data database points at it and
// the control plane has it Ready: the whole path, over whatever transport the agent uses.
func deployAndAwait(t *testing.T, s *stack.Stack, tn stack.Tenant, agent string, version int, data *platformtest.DataDB, digest string) {
	t.Helper()
	ctx := s.Env.Ctx()
	expected := currentGeneration(t, s, tn, agent)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: agent, VersionNumber: version, Environment: "dev", ExpectedGeneration: expected}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 30*time.Second, func() bool {
		var d string
		err := data.Admin.QueryRow(ctx, `SELECT digest FROM serving_releases WHERE account_id = $1 AND agent_id = $2 AND environment = 'dev'`, tn.Account.ID, agent).Scan(&d)
		st, serr := s.Deploy.Status(ctx, tn.Developer, agent, "dev")
		return err == nil && d == digest && serr == nil && st.Phase == deploy.PhaseReady
	})
}

func TestAFleetAgentKeepsSyncingWhenGRPCDoesNotWork(t *testing.T) {
	s := stack.New(t)
	s.Coordinator.SetPollInterval(10 * time.Millisecond)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ca := testpki.NewCA(t)
	rig := startTransports(t, s, ca, true)
	go func() { _ = s.Reconciler.Run(context.Background(), 25*time.Millisecond) }()

	data := platformtest.NewDataDB(t)
	link := rig.link(t, fl, blackhole(t)) // gRPC is preferred, and leads nowhere
	runAgent(t, link, data)

	a, v1 := s.Publish(t, tn, "support")
	deployAndAwait(t, s, tn, a.ID, 1, data, v1.Digest)
	if got := link.Active(); got != "http" {
		t.Fatalf("the agent used %q, want http", got)
	}
	// The next release arrives the same way, and what the agent reports comes back.
	v2 := s.Republish(t, tn, a.ID, 0.7)
	deployAndAwait(t, s, tn, a.ID, 2, data, v2.Digest)
	if reader, err := releasestore.NewReader(data.App); err != nil {
		t.Fatal(err)
	} else if got, err := reader.Admit(context.Background(), tn.Account.ID, a.ID, "dev"); err != nil || got.Digest != v2.Digest {
		t.Fatalf("admission after the second release = %+v, %v", got, err)
	}
}

func TestAFleetAgentMovesToAFallbackWhenGRPCBreaksWhileItRuns(t *testing.T) {
	s := stack.New(t)
	s.Coordinator.SetPollInterval(10 * time.Millisecond)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ca := testpki.NewCA(t)
	rig := startTransports(t, s, ca, true)
	go func() { _ = s.Reconciler.Run(context.Background(), 25*time.Millisecond) }()

	data := platformtest.NewDataDB(t)
	link := rig.link(t, fl, rig.grpcAddr)
	runAgent(t, link, data)

	a, v1 := s.Publish(t, tn, "support")
	deployAndAwait(t, s, tn, a.ID, 1, data, v1.Digest)
	if link.Active() != "grpc" {
		t.Fatalf("the agent used %q while gRPC worked, want grpc", link.Active())
	}
	rig.stopGRPC() // the gRPC path breaks
	v2 := s.Republish(t, tn, a.ID, 0.7)
	deployAndAwait(t, s, tn, a.ID, 2, data, v2.Digest)
	if link.Active() != "http" {
		t.Fatalf("the agent used %q after gRPC broke, want http", link.Active())
	}
}

func TestAnAgentUsesTheObservationStreamOverGRPCAndTheUnaryReportsOverHTTP(t *testing.T) {
	for name, viaGRPC := range map[string]bool{"gRPC carries the revision stream and the observation stream": true, "the HTTP endpoint carries the revision stream and sequenced unary reports, and everything still works": false} {
		t.Run(name, func(t *testing.T) {
			s := stack.New(t)
			s.Coordinator.SetPollInterval(time.Hour) // a wake can only be a notification or a stream
			s.Coordinator.SetSafetyInterval(time.Hour)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := s.Coordinator.StartNotifications(ctx); err != nil {
				t.Fatal(err)
			}
			tn := s.NewTenant()
			fl := s.Env.NewFleet("nonprod", tn.Account)
			rig := startTransports(t, s, testpki.NewCA(t), true)
			go func() { _ = s.Reconciler.Run(ctx, 25*time.Millisecond) }()

			data := platformtest.NewDataDB(t)
			grpcAddr := rig.grpcAddr
			if !viaGRPC {
				grpcAddr = blackhole(t)
			}
			link := rig.link(t, fl, grpcAddr)
			runAgent(t, link, data)

			a, v1 := s.Publish(t, tn, "support")
			started := time.Now()
			deployAndAwait(t, s, tn, a.ID, 1, data, v1.Digest)
			t.Logf("a deployment was applied and Ready in the control plane after %v over %s", time.Since(started).Round(time.Millisecond), link.Active())

			// Whatever carried it, the transition to Ready is on record as a fleet event, with no account's data mixed in.
			if n := platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_events WHERE fleet_id = $1 AND kind = 'release.phase' AND phase = 'Ready' AND agent_id = $2`, fl.ID, a.ID); n != 1 {
				t.Fatalf("%d Ready events for the release, want 1", n)
			}
			obs, err := s.Coordinator.Observed(ctx, fl.ID)
			if err != nil {
				t.Fatal(err)
			}
			if viaGRPC {
				if obs.Session.Epoch == "" || len(obs.Objects) != 1 || obs.Objects[0].Kind != "release" || obs.Objects[0].Phase != "Ready" || obs.Objects[0].Digest != v1.Digest {
					t.Fatalf("observed = %+v, want the Ready release that the agent reported on its stream", obs)
				}
			} else if obs.Session.Epoch == "" || obs.Session.LastSeq < 1 || len(obs.Objects) != 1 || obs.Objects[0].Phase != "Ready" || obs.Objects[0].Digest != v1.Digest || obs.Objects[0].Seq < 1 {
				// No stream, but the same meaning: the unary reports carry an epoch and a sequence, so the observation has an order and an age.
				t.Fatalf("observed = %+v, want the Ready release, with an epoch and a sequence, from the sequenced unary reports", obs)
			}
		})
	}
}

// passthroughProxy copies bytes between a client and target and never looks at them: a layer 4 proxy, which
// leaves TLS, and so the client certificate, between the fleet and the coordinator. It returns its address.
func passthroughProxy(t *testing.T, host, target string) string {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer in.Close() //nolint:errcheck // a proxy
				out, err := net.Dial("tcp", target)
				if err != nil {
					return
				}
				defer out.Close() //nolint:errcheck // a proxy
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(out, in); done <- struct{}{} }()
				go func() { _, _ = io.Copy(in, out); done <- struct{}{} }()
				<-done
			}()
		}
	}()
	return l.Addr().String()
}
