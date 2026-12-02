//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/fleetlink"
	"github.com/robotelos/robotelos/internal/testpki"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// Experiment E5: the fleet services through grpc-gateway, on HTTP/1.1, behind proxies. The contract test
// (TestEveryFleetTransportGivesTheSameAnswers) runs a "gateway" transport; these are the properties that
// a plain request/answer contract does not show: a stream that survives HTTP/1.1 and a proxy, a real agent
// converging over it, and the fail-closed behaviour of a proxy that terminates TLS.

func newGatewayClient(t *testing.T, base, credential string, cert *testpki.Pair, ca *testpki.CA) *fleetlink.GatewayClient {
	t.Helper()
	dir := t.TempDir()
	files := fleet.TLSFiles{CAFile: ca.WriteCA(t, dir, "ca")}
	if cert != nil {
		files.CertFile, files.KeyFile = cert.WriteFiles(t, dir, "client")
	}
	cfg, err := fleet.ClientTLS(files)
	if err != nil {
		t.Fatal(err)
	}
	c, err := fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: base, Credential: credential, TLS: cfg})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestWatchStreamsOverHTTP11ThroughAProxyAndAnAgentConvergesOverTheGateway(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ca := testpki.NewCA(t)
	rig := startTransports(t, s, ca, true)
	cert := ca.Client(t, fleet.IdentityURI(fl.ID))
	ctx := s.Env.Ctx()
	c := newGatewayClient(t, rig.url, fl.Token, &cert, ca)

	// A stream: the first event is the current revision, a change is announced, and a quiet stream says it is alive.
	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	snap, err := fleet.NewClientControl(c, c).Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// grpc-gateway sends the response headers with the first event, so Watch returns only once there is one: the
	// stream is opened in the background, as an agent holds it.
	events := make(chan *fleetv1.WatchEvent, 8)
	go func() {
		stream, err := c.Watch(wctx, &fleetv1.WatchRequest{After: snap.Revision})
		if err != nil {
			close(events)
			return
		}
		for {
			ev, err := stream.Recv()
			if err != nil {
				close(events)
				return
			}
			events <- ev
		}
	}()
	time.Sleep(300 * time.Millisecond)
	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	// The stream says it is open at once with a bookmark of the current revision; then the change arrives.
	deadline := time.After(15 * time.Second)
	for announced := false; !announced; {
		select {
		case ev := <-events:
			if ev == nil {
				t.Fatal("the stream ended")
			}
			announced = !ev.GetBookmark() && ev.GetRevision() > snap.Revision
		case <-deadline:
			t.Fatal("a change was not announced on the stream over HTTP/1.1")
		}
	}

	// A real agent, whose only path to the control plane is the gateway, converges and reports.
	st := newSiteOver(t, s, fl, fleet.NewClientControl(c, c))
	if err := st.agent.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got, ok := st.runtime.Loaded(key(tn.Account.ID, a.ID, "dev")); !ok || got.Generation != 1 {
		t.Fatalf("the agent over the gateway serves %+v (loaded=%v), want generation 1", got, ok)
	}
	if _, err := s.Reconciler.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if status, err := s.Deploy.Status(ctx, tn.Developer, a.ID, "dev"); err != nil || status.Phase != deploy.PhaseReady {
		t.Fatalf("status = %+v, %v, want Ready: the report arrived over the gateway", status, err)
	}
}

// A proxy that terminates TLS and speaks to the coordinator itself removes the fleet's certificate. The rule
// of mutual TLS then fails closed: the request is refused, never served as if the certificate had been seen.
func TestATLSTerminatingProxyInFrontOfTheGatewayFailsClosed(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ca := testpki.NewCA(t)
	rig := startTransports(t, s, ca, true)
	ctx := s.Env.Ctx()

	// The proxy has a certificate of its own, accepts the fleet's connection, and calls the gateway as a client of
	// its own, with the identity of another fleet: the coordinator never sees the fleet's certificate.
	proxyCert := ca.Server(t, "127.0.0.1")
	other := s.Env.NewFleet("nonprod", tn.Account)
	backend, _ := url.Parse(rig.url)
	rp := httputil.NewSingleHostReverseProxy(backend)
	rp.Transport = &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: ca.Pool(), MinVersion: tls.VersionTLS13, NextProtos: []string{"http/1.1"},
		Certificates: []tls.Certificate{ca.Client(t, fleet.IdentityURI(other.ID)).TLS},
	}}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{proxyCert.TLS}, MinVersion: tls.VersionTLS13, NextProtos: []string{"http/1.1"}})
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: rp, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	_, port, _ := net.SplitHostPort(l.Addr().String())
	c := newGatewayClient(t, "https://127.0.0.1:"+port, fl.Token, nil, ca)
	_, err = fleet.NewClientControl(c, c).Snapshot(ctx)
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a request that crossed a TLS-terminating proxy = %v, want PermissionDenied: the certificate the coordinator saw is not the fleet's", err)
	}
}
