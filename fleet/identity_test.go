// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"bytes"
	"crypto/x509"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/internal/testpki"
)

const fleetUUID = "2f1f5a52-8f0c-4f7e-9c5e-0d5b6e7a1c11"

func certWithURIs(t *testing.T, uris ...string) *x509.Certificate {
	t.Helper()
	c := &x509.Certificate{}
	for _, u := range uris {
		parsed, err := url.Parse(u)
		if err != nil {
			t.Fatal(err)
		}
		c.URIs = append(c.URIs, parsed)
	}
	return c
}

func TestIdentityURIRoundTripsThroughACertificate(t *testing.T) {
	uri := fleet.IdentityURI(fleetUUID)
	if uri != "spiffe://robotelos.io/fleet/"+fleetUUID {
		t.Fatalf("IdentityURI = %q", uri)
	}
	id, ok := fleet.IDFromCertificate(certWithURIs(t, uri))
	if !ok || id != fleetUUID {
		t.Fatalf("IDFromCertificate = %q, %v", id, ok)
	}
}

func TestACertificateNamesAFleetOnlyThroughExactlyOneWellFormedURI(t *testing.T) {
	for name, uris := range map[string][]string{
		"no uri":                   nil,
		"another trust domain":     {"spiffe://evil.example/fleet/" + fleetUUID},
		"another kind":             {"spiffe://robotelos.io/user/" + fleetUUID},
		"not a uuid":               {"spiffe://robotelos.io/fleet/../../etc"},
		"trailing path":            {"spiffe://robotelos.io/fleet/" + fleetUUID + "/x"},
		"uppercase uuid":           {"spiffe://robotelos.io/fleet/" + strings.ToUpper(fleetUUID)},
		"query":                    {"spiffe://robotelos.io/fleet/" + fleetUUID + "?a=b"},
		"http scheme":              {"https://robotelos.io/fleet/" + fleetUUID},
		"two fleets are ambiguous": {fleet.IdentityURI(fleetUUID), fleet.IdentityURI("9d3c0e0e-1111-4222-8333-444455556666")},
	} {
		if id, ok := fleet.IDFromCertificate(certWithURIs(t, uris...)); ok {
			t.Errorf("%s: accepted as fleet %q", name, id)
		}
	}
	if _, ok := fleet.IDFromCertificate(nil); ok {
		t.Error("a nil certificate named a fleet")
	}
}

func FuzzIDFromCertificateNeverNamesAFleetItCannotRebuild(f *testing.F) {
	f.Add("spiffe://robotelos.io/fleet/" + fleetUUID)
	f.Add("spiffe://robotelos.io/fleet/")
	f.Add("")
	f.Fuzz(func(t *testing.T, raw string) {
		u, err := url.Parse(raw)
		if err != nil {
			return
		}
		id, ok := fleet.IDFromCertificate(&x509.Certificate{URIs: []*url.URL{u}})
		if ok && fleet.IdentityURI(id) != u.String() {
			t.Fatalf("%q was accepted as fleet %q, which does not rebuild the same URI", raw, id)
		}
	})
}

func TestClientTLSLoadsTheCertificateAndTheCAAndVerifiesNothingElse(t *testing.T) {
	ca := testpki.NewCA(t)
	dir := t.TempDir()
	certFile, keyFile := ca.Client(t, fleet.IdentityURI(fleetUUID)).WriteFiles(t, dir, "client")
	cfg, err := fleet.ClientTLS(fleet.TLSFiles{CAFile: ca.WriteCA(t, dir, "ca"), CertFile: certFile, KeyFile: keyFile})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MinVersion < 0x0303 || cfg.RootCAs == nil || cfg.InsecureSkipVerify {
		t.Fatalf("config = min %x, roots %v, skip verify %v", cfg.MinVersion, cfg.RootCAs != nil, cfg.InsecureSkipVerify)
	}
	got, err := cfg.GetClientCertificate(nil)
	if err != nil || got == nil || len(got.Certificate) == 0 {
		t.Fatalf("GetClientCertificate = %v, %v", got, err)
	}
}

func TestClientTLSWithoutAClientCertificateIsPlainServerAuthentication(t *testing.T) {
	cfg, err := fleet.ClientTLS(fleet.TLSFiles{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GetClientCertificate != nil || len(cfg.Certificates) != 0 {
		t.Fatal("a client certificate was configured that nobody provided")
	}
}

func TestClientTLSRefusesWhatCannotBeTrusted(t *testing.T) {
	ca := testpki.NewCA(t)
	dir := t.TempDir()
	certFile, keyFile := ca.Client(t, fleet.IdentityURI(fleetUUID)).WriteFiles(t, dir, "client")
	junk := filepath.Join(dir, "junk")
	if err := os.WriteFile(junk, []byte("not pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, files := range map[string]fleet.TLSFiles{
		"a cert without a key": {CertFile: certFile},
		"a key without a cert": {KeyFile: keyFile},
		"a CA that is not PEM": {CAFile: junk},
		"a missing CA":         {CAFile: filepath.Join(dir, "absent")},
		"a mismatched key":     {CertFile: certFile, KeyFile: func() string { _, k := testpki.NewCA(t).Client(t, "").WriteFiles(t, dir, "other"); return k }()},
		"an unreadable cert":   {CertFile: junk, KeyFile: keyFile},
	} {
		if _, err := fleet.ClientTLS(files); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestClientTLSPicksUpARenewedCertificateWithoutARestart(t *testing.T) {
	ca := testpki.NewCA(t)
	dir := t.TempDir()
	first := ca.Client(t, fleet.IdentityURI(fleetUUID))
	certFile, keyFile := first.WriteFiles(t, dir, "client")
	cfg, err := fleet.ClientTLS(fleet.TLSFiles{CAFile: ca.WriteCA(t, dir, "ca"), CertFile: certFile, KeyFile: keyFile})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := cfg.GetClientCertificate(nil)
	renewed := ca.Client(t, fleet.IdentityURI(fleetUUID))
	renewed.WriteFiles(t, dir, "client") // the rotation job replaces the files in place
	after, err := cfg.GetClientCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before.Certificate[0], after.Certificate[0]) || !bytes.Equal(after.Certificate[0], renewed.TLS.Certificate[0]) {
		t.Fatal("the next handshake did not use the renewed certificate")
	}
	// A broken replacement must not strand the agent: it keeps presenting the last good one.
	if err := os.WriteFile(certFile, []byte("half-written"), 0o600); err != nil {
		t.Fatal(err)
	}
	kept, err := cfg.GetClientCertificate(nil)
	if err != nil || !bytes.Equal(kept.Certificate[0], renewed.TLS.Certificate[0]) {
		t.Fatalf("with a corrupt file on disk: %v, want the last good certificate", err)
	}
}
