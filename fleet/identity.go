// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
)

// identityPrefix is how a fleet names itself in a client certificate: one URI subject
// alternative name, in the SPIFFE form, carrying the fleet's id.
const identityPrefix = "spiffe://robotelos.io/fleet/"

var fleetIDFormat = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IdentityURI is the URI a client certificate must carry to act for the fleet.
func IdentityURI(fleetID string) string { return identityPrefix + fleetID }

// IDFromCertificate returns the fleet a client certificate names. A certificate names a fleet
// only through exactly one URI of the form IdentityURI, with a canonical lower-case id and
// nothing after it; anything else (another trust domain, a path, a query, two fleets) names none.
func IDFromCertificate(cert *x509.Certificate) (string, bool) {
	if cert == nil {
		return "", false
	}
	var found string
	for _, u := range cert.URIs {
		if u == nil || len(u.String()) <= len(identityPrefix) || u.String()[:len(identityPrefix)] != identityPrefix {
			continue
		}
		id := u.String()[len(identityPrefix):]
		if !fleetIDFormat.MatchString(id) || IdentityURI(id) != u.String() {
			return "", false
		}
		if found != "" {
			return "", false // two fleet identities: ambiguous
		}
		found = id
	}
	return found, found != ""
}

// TLSFiles names the files of a fleet's transport security. All are optional: without CAFile the
// system roots verify the coordinator, and without CertFile and KeyFile the agent presents no
// client certificate (the coordinator then decides whether it accepts that).
type TLSFiles struct {
	CAFile   string // PEM trust anchors for the coordinator's certificate
	CertFile string // the fleet's client certificate
	KeyFile  string // its private key
}

// ClientTLS builds the agent's TLS configuration. The client certificate is read again at every
// handshake, so a rotation job that replaces the files takes effect on the next connection with
// no restart; if the replacement is unreadable the last good certificate keeps being used.
func ClientTLS(f TLSFiles) (*tls.Config, error) {
	if (f.CertFile == "") != (f.KeyFile == "") {
		return nil, errors.New("a client certificate needs both its certificate file and its key file")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13}
	if f.CAFile != "" {
		pem, err := os.ReadFile(f.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read the CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("the CA file holds no certificate")
		}
		cfg.RootCAs = pool
	}
	if f.CertFile == "" {
		return cfg, nil
	}
	current, err := tls.LoadX509KeyPair(f.CertFile, f.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load the client certificate: %w", err)
	}
	var mu sync.Mutex
	cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		if next, err := tls.LoadX509KeyPair(f.CertFile, f.KeyFile); err == nil {
			current = next
		}
		c := current
		return &c, nil
	}
	return cfg, nil
}
