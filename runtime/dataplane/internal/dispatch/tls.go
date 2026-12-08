// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// NewTLSGRPCDialer returns a Substrate ingress dialer that verifies the router
// service certificate and presents the allowlisted podidentity client cert.
func NewTLSGRPCDialer(caFile, serverName, clientCredentialsFile string) (*GRPCDialer, error) {
	if caFile == "" || serverName == "" || clientCredentialsFile == "" {
		return nil, errors.New("ingress CA, server name, and client credentials are required")
	}
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read ingress CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("ingress CA file %q contains no PEM certificates", caFile)
	}
	bundle, err := os.ReadFile(clientCredentialsFile)
	if err != nil {
		return nil, fmt.Errorf("read ingress client credentials: %w", err)
	}
	certificate, err := tls.X509KeyPair(bundle, bundle)
	if err != nil {
		return nil, fmt.Errorf("parse ingress client credentials: %w", err)
	}
	tlsConfig := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		RootCAs:      roots,
		ServerName:   serverName,
		Certificates: []tls.Certificate{certificate},
	}
	dialer := NewGRPCDialer(grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)))
	dialer.tunnelTLS = tlsConfig
	return dialer, nil
}
