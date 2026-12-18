// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// Options says where the Platform API is and who is calling.
type Options struct {
	// Address is host:port of the API's gRPC endpoint.
	Address string
	// Token is the bearer credential, sent on every call. It is kept in memory only.
	Token string
	// CAFile is a PEM file with the CA that signed the server certificate; empty uses the system roots.
	CAFile string
}

// Client calls the services of the Platform API.
type Client struct {
	conn        *grpc.ClientConn
	Agents      controlplanev1.AgentsClient
	Deployments controlplanev1.DeploymentsClient
	Promotions  controlplanev1.PromotionsClient
	Fleets      controlplanev1.FleetsClient
	// Usage reads what an account has used of its allowance; UsageAdmin sets the allowance (platform administrators).
	Usage      controlplanev1.UsageClient
	UsageAdmin controlplanev1.UsageAdminClient
}

type bearer struct {
	token  string
	secure bool
}

func (b bearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + b.token}, nil
}
func (b bearer) RequireTransportSecurity() bool { return b.secure }

// IsLoopback reports whether an address names this machine only, the one place where the token
// may travel without TLS.
func IsLoopback(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// Dial connects to the Platform API. The connection is lazy. A token never travels in clear text
// except to a loopback address.
func Dial(o Options) (*Client, error) {
	if o.Address == "" || o.Token == "" {
		return nil, errors.New("an address and a token are required")
	}
	if _, _, err := net.SplitHostPort(o.Address); err != nil {
		return nil, fmt.Errorf("the address %q is not host:port: %w", o.Address, err)
	}
	secure := !IsLoopback(o.Address) || o.CAFile != ""
	transport := grpc.WithTransportCredentials(insecure.NewCredentials())
	if secure {
		creds := credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})
		if o.CAFile != "" {
			var err error
			if creds, err = credentials.NewClientTLSFromFile(o.CAFile, ""); err != nil {
				return nil, fmt.Errorf("load the CA certificate: %w", err)
			}
		}
		transport = grpc.WithTransportCredentials(creds)
	}
	conn, err := grpc.NewClient(o.Address, transport, grpc.WithPerRPCCredentials(bearer{token: o.Token, secure: secure}))
	if err != nil {
		return nil, fmt.Errorf("connect to the Platform API: %w", err)
	}
	return &Client{
		conn: conn, Agents: controlplanev1.NewAgentsClient(conn), Deployments: controlplanev1.NewDeploymentsClient(conn),
		Promotions: controlplanev1.NewPromotionsClient(conn), Fleets: controlplanev1.NewFleetsClient(conn),
		Usage: controlplanev1.NewUsageClient(conn), UsageAdmin: controlplanev1.NewUsageAdminClient(conn),
	}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }
