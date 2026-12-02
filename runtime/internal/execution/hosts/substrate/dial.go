// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package substrate

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// roundRobinServiceConfig spreads RPCs across every address the headless
// ate-api Service resolves to, matching Substrate's own clients.
const roundRobinServiceConfig = `{"loadBalancingConfig": [{"round_robin":{}}]}`

// DialConfig describes how to reach ate-api-server. Files are read when they
// are needed, so kubelet-rotated certificates and tokens are picked up without
// a restart.
type DialConfig struct {
	// Address is the gRPC target, for example api.ate-system.svc:443.
	Address string
	// ServerName is the DNS name on the serving certificate, for example
	// api.ate-system.svc. It is required because Address is often an IP or
	// a port-forward address.
	ServerName string
	// CAFile is a PEM file with the CA that signs the serving certificate.
	CAFile string
	// ClientCredentialsFile is a PEM bundle with the client private key and
	// certificate chain for mutual TLS. Optional when TokenFile is set.
	ClientCredentialsFile string
	// TokenFile holds a bearer token sent as "authorization: Bearer ...".
	// Optional when ClientCredentialsFile is set.
	TokenFile string
}

// Client is an open connection to ate-api-server.
type Client struct {
	conn    *grpc.ClientConn
	Control ateapi.ControlClient
}

// Close releases the underlying connection.
func (c *Client) Close() error {
	return c.conn.Close()
}

// Dial creates a gRPC client for ate-api-server. The connection is lazy: it is
// established on the first RPC, so an unreachable server fails calls rather
// than Dial.
func Dial(cfg DialConfig) (*Client, error) {
	if cfg.Address == "" {
		return nil, errors.New("substrate: address is required")
	}
	if cfg.ServerName == "" {
		return nil, errors.New("substrate: server name is required")
	}
	if cfg.CAFile == "" {
		return nil, errors.New("substrate: CA file is required")
	}
	if cfg.ClientCredentialsFile == "" && cfg.TokenFile == "" {
		return nil, errors.New("substrate: client credentials or token file is required")
	}

	pool, err := loadCAPool(cfg.CAFile)
	if err != nil {
		return nil, err
	}
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
		RootCAs:    pool,
		ServerName: cfg.ServerName,
	}
	if cfg.ClientCredentialsFile != "" {
		tlsCfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			cert, err := loadClientCertificate(cfg.ClientCredentialsFile)
			if err != nil {
				return nil, err
			}
			return cert, nil
		}
	}

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)),
		grpc.WithDefaultServiceConfig(roundRobinServiceConfig),
	}
	if cfg.TokenFile != "" {
		opts = append(opts, grpc.WithPerRPCCredentials(fileTokenCredentials{path: cfg.TokenFile}))
	}

	conn, err := grpc.NewClient(cfg.Address, opts...)
	if err != nil {
		return nil, fmt.Errorf("substrate: create ate-api client for %q: %w", cfg.Address, err)
	}
	return &Client{conn: conn, Control: ateapi.NewControlClient(conn)}, nil
}

func loadCAPool(path string) (*x509.CertPool, error) {
	pemBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("substrate: read CA file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("substrate: CA file %q contains no PEM certificates", path)
	}
	return pool, nil
}

// loadClientCertificate reads a PEM bundle holding the private key followed by
// the certificate chain. tls.X509KeyPair selects each block by type, so the same
// bytes can be passed for both arguments.
func loadClientCertificate(path string) (*tls.Certificate, error) {
	bundle, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("substrate: read client credentials: %w", err)
	}
	cert, err := tls.X509KeyPair(bundle, bundle)
	if err != nil {
		return nil, fmt.Errorf("substrate: parse client credentials: %w", err)
	}
	return &cert, nil
}

// fileTokenCredentials sends the bearer token stored in a file on every RPC.
type fileTokenCredentials struct {
	path string
}

func (f fileTokenCredentials) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	raw, err := os.ReadFile(f.path)
	if err != nil {
		return nil, fmt.Errorf("substrate: read token file: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return nil, errors.New("substrate: token file is empty")
	}
	return map[string]string{"authorization": "Bearer " + token}, nil
}

// RequireTransportSecurity keeps tokens off plaintext connections.
func (fileTokenCredentials) RequireTransportSecurity() bool {
	return true
}
