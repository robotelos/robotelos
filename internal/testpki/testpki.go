// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package testpki issues throw-away certificates for tests: a CA, a server certificate and
// client certificates that carry an identity, optionally expired or issued by another CA. Keys
// are ECDSA P-256 and live only in memory or in the test's temporary directory.
package testpki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// CA is a certificate authority that signs the test's certificates.
type CA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	// PEM is the CA certificate, as a trust anchor file holds it.
	PEM []byte
}

// NewCA creates a CA valid for a day.
func NewCA(tb testing.TB) *CA {
	tb.Helper()
	key := newKey(tb)
	tpl := &x509.Certificate{
		SerialNumber: serial(tb), Subject: pkix.Name{CommonName: "robotelos test CA"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		tb.Fatalf("create CA: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		tb.Fatal(err)
	}
	return &CA{cert: cert, key: key, PEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// Pool returns the CA as a set of trust anchors.
func (c *CA) Pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(c.cert)
	return p
}

// Pair is a certificate with its private key.
type Pair struct {
	CertPEM, KeyPEM []byte
	TLS             tls.Certificate
}

// Option changes how a certificate is issued.
type Option func(*x509.Certificate)

// Expired issues a certificate whose validity ended an hour ago.
func Expired() Option {
	return func(c *x509.Certificate) {
		c.NotBefore, c.NotAfter = time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	}
}

// ValidFor issues a certificate that is valid from now for d.
func ValidFor(d time.Duration) Option {
	return func(c *x509.Certificate) { c.NotBefore, c.NotAfter = time.Now().Add(-time.Minute), time.Now().Add(d) }
}

// Server issues a server certificate for the hosts (names or IP addresses).
func (c *CA) Server(tb testing.TB, hosts ...string) Pair {
	tb.Helper()
	tpl := &x509.Certificate{Subject: pkix.Name{CommonName: "robotelos test server"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tpl.IPAddresses = append(tpl.IPAddresses, ip)
		} else {
			tpl.DNSNames = append(tpl.DNSNames, h)
		}
	}
	return c.issue(tb, tpl)
}

// Client issues a client certificate whose only identity is the URI, or none when uri is empty.
func (c *CA) Client(tb testing.TB, uri string, opts ...Option) Pair {
	tb.Helper()
	tpl := &x509.Certificate{Subject: pkix.Name{CommonName: "robotelos test client"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	if uri != "" {
		u, err := url.Parse(uri)
		if err != nil {
			tb.Fatalf("parse %q: %v", uri, err)
		}
		tpl.URIs = []*url.URL{u}
	}
	return c.issue(tb, tpl, opts...)
}

func (c *CA) issue(tb testing.TB, tpl *x509.Certificate, opts ...Option) Pair {
	tb.Helper()
	key := newKey(tb)
	tpl.SerialNumber = serial(tb)
	tpl.NotBefore, tpl.NotAfter = time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	tpl.KeyUsage = x509.KeyUsageDigitalSignature
	for _, o := range opts {
		o(tpl)
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, c.cert, &key.PublicKey, c.key)
	if err != nil {
		tb.Fatalf("issue certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		tb.Fatal(err)
	}
	p := Pair{
		CertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		KeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
	}
	if p.TLS, err = tls.X509KeyPair(p.CertPEM, p.KeyPEM); err != nil {
		tb.Fatal(err)
	}
	return p
}

// WriteFiles writes the certificate and key into dir and returns their paths.
func (p Pair) WriteFiles(tb testing.TB, dir, name string) (certFile, keyFile string) {
	tb.Helper()
	certFile, keyFile = filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key")
	if err := os.WriteFile(certFile, p.CertPEM, 0o600); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(keyFile, p.KeyPEM, 0o600); err != nil {
		tb.Fatal(err)
	}
	return certFile, keyFile
}

// WriteCA writes the CA certificate into dir and returns its path.
func (c *CA) WriteCA(tb testing.TB, dir, name string) string {
	tb.Helper()
	f := filepath.Join(dir, name+".pem")
	if err := os.WriteFile(f, c.PEM, 0o600); err != nil {
		tb.Fatal(err)
	}
	return f
}

func newKey(tb testing.TB) *ecdsa.PrivateKey {
	tb.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	return k
}

func serial(tb testing.TB) *big.Int {
	tb.Helper()
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		tb.Fatal(err)
	}
	return n
}
