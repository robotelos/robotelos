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
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/internal/testpki"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// mtlsRig is a coordinator listening with mutual TLS, a CA that issues the certificates, and a
// helper that dials it the way a fleet agent does.
type mtlsRig struct {
	t    *testing.T
	s    *stack.Stack
	ca   *testpki.CA
	addr string
	stop func()
}

// startMTLS serves the real coordinator over TLS that verifies client certificates against ca.
// bind turns on the rule that a certificate must name the same fleet as the credential.
func startMTLS(t *testing.T, s *stack.Stack, ca *testpki.CA, bind bool) *mtlsRig {
	t.Helper()
	server := ca.Server(t, "127.0.0.1")
	creds := credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{server.TLS}, MinVersion: tls.VersionTLS13,
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.Pool(),
	})
	if bind {
		s.Coordinator.RequireFleetCertificate()
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := s.Coordinator.GRPCServer(slog.New(slog.NewTextHandler(io.Discard, nil)), grpc.Creds(creds))
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve(l) }()
	stop := func() { srv.Stop(); wg.Wait() }
	t.Cleanup(stop)
	return &mtlsRig{t: t, s: s, ca: ca, addr: l.Addr().String(), stop: stop}
}

// snapshot dials with the certificate (none when files is the zero value) and fetches a snapshot.
func (r *mtlsRig) snapshot(token string, trust *testpki.CA, client *testpki.Pair) (fleet.Snapshot, error) {
	r.t.Helper()
	dir := r.t.TempDir()
	files := fleet.TLSFiles{CAFile: trust.WriteCA(r.t, dir, "ca")}
	if client != nil {
		files.CertFile, files.KeyFile = client.WriteFiles(r.t, dir, "client")
	}
	cfg, err := fleet.ClientTLS(files)
	if err != nil {
		r.t.Fatal(err)
	}
	control, err := fleet.Dial(fleet.DialOptions{Address: r.addr, Credential: token, TLS: cfg})
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = control.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return control.Snapshot(ctx)
}

type mtlsFixture struct {
	s    *stack.Stack
	ca   *testpki.CA
	a, b platformtest.Fleet
}

func newMTLSFixture(t *testing.T) mtlsFixture {
	t.Helper()
	s := stack.New(t)
	tn := s.NewTenant()
	return mtlsFixture{s: s, ca: testpki.NewCA(t), a: s.Env.NewFleet("nonprod", tn.Account), b: s.Env.NewFleet("nonprod", tn.Account)}
}

func TestMutualTLSAFleetWithItsOwnCertificateAndCredentialIsServed(t *testing.T) {
	f := newMTLSFixture(t)
	rig := startMTLS(t, f.s, f.ca, true)
	cert := f.ca.Client(t, fleet.IdentityURI(f.a.ID))
	snap, err := rig.snapshot(f.a.Token, f.ca, &cert)
	if err != nil || snap.FleetID != f.a.ID {
		t.Fatalf("snapshot = %+v, %v, want fleet %s served", snap, err, f.a.ID)
	}
}

func TestMutualTLSRefusesAConnectionWithoutAValidClientCertificate(t *testing.T) {
	f := newMTLSFixture(t)
	rig := startMTLS(t, f.s, f.ca, true)
	foreign := testpki.NewCA(t)
	good := f.ca.Client(t, fleet.IdentityURI(f.a.ID))
	forged := foreign.Client(t, fleet.IdentityURI(f.a.ID))
	expired := f.ca.Client(t, fleet.IdentityURI(f.a.ID), testpki.Expired())
	for name, tc := range map[string]struct {
		client *testpki.Pair
		trust  *testpki.CA
	}{
		"no client certificate":                         {nil, f.ca},
		"a certificate from another CA":                 {&forged, f.ca},
		"an expired certificate":                        {&expired, f.ca},
		"a coordinator certificate the agent distrusts": {&good, foreign},
	} {
		if snap, err := rig.snapshot(f.a.Token, tc.trust, tc.client); err == nil {
			t.Errorf("%s: the connection was served: %+v", name, snap)
		}
	}
}

func TestMutualTLSBindsTheCertificateToTheCredentialsFleet(t *testing.T) {
	f := newMTLSFixture(t)
	rig := startMTLS(t, f.s, f.ca, true)
	ofB := f.ca.Client(t, fleet.IdentityURI(f.b.ID))
	anon := f.ca.Client(t, "")
	other := f.ca.Client(t, "spiffe://evil.example/fleet/"+f.a.ID)
	for name, cert := range map[string]*testpki.Pair{
		"the certificate of another fleet":      &ofB,
		"a certificate that names no fleet":     &anon,
		"a certificate of another trust domain": &other,
	} {
		_, err := rig.snapshot(f.a.Token, f.ca, cert)
		if status.Code(err) != codes.Unauthenticated && status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s with fleet A's credential: err = %v, want a refusal", name, err)
		}
	}
	// Fleet B's own certificate and credential still work: the refusal is about the mismatch.
	if _, err := rig.snapshot(f.b.Token, f.ca, &ofB); err != nil {
		t.Fatalf("fleet B with its own certificate: %v", err)
	}
	// A stolen certificate without the credential gets nothing either.
	if _, err := rig.snapshot("fleet-not-a-credential", f.ca, &ofB); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a valid certificate with an unknown credential: %v, want Unauthenticated", err)
	}
}

func TestMutualTLSWithoutTheBindingRuleStillAcceptsAnyCertificateTheCATrusts(t *testing.T) {
	f := newMTLSFixture(t)
	rig := startMTLS(t, f.s, f.ca, false)
	ofB := f.ca.Client(t, fleet.IdentityURI(f.b.ID))
	snap, err := rig.snapshot(f.a.Token, f.ca, &ofB)
	if err != nil || snap.FleetID != f.a.ID {
		t.Fatalf("without the binding rule the credential decides: %+v, %v", snap, err)
	}
}

func TestTheBindingRuleFailsClosedOnAConnectionWithoutClientCertificates(t *testing.T) {
	f := newMTLSFixture(t)
	f.s.Coordinator.RequireFleetCertificate()
	srv := startCoordinator(t, f.s, "127.0.0.1:0") // plain text: there can be no certificate
	control, err := fleet.Dial(fleet.DialOptions{Address: srv.addr, Credential: f.a.Token})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = control.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := control.Snapshot(ctx); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a plain text connection under the binding rule: %v, want Unauthenticated", err)
	}
}
