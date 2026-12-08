// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package dispatch sends a Robotelos assignment to the harness hosting its
// execution. It ensures the host, resumes it if suspended, finds its endpoint,
// and calls Harness.Start. It stores nothing: durable dispatch intent belongs
// to the control plane's ledger, which is not built yet.
package dispatch

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts"
)

// Dialer turns an endpoint into a harness client.
type Dialer func(ctx context.Context, ep hosts.Endpoint) (execution.Harness, error)

// Dispatcher runs assignments against hosted harnesses.
type Dispatcher struct {
	host hosts.ExecutionHost
	dial Dialer
}

// New returns a Dispatcher that hosts executions with host and reaches
// them with dial.
func New(host hosts.ExecutionHost, dial Dialer) *Dispatcher {
	return &Dispatcher{host: host, dial: dial}
}

// Dispatch runs one assignment. Repeating a dispatch after a lost response is
// safe: the harness returns the original receipt for the same DispatchID.
// Ensure and Resume errors are returned as is, so callers can treat
// execution.ErrNoCapacity as pending placement rather than task failure.
func (d *Dispatcher) Dispatch(ctx context.Context, a execution.Assignment) (execution.Receipt, error) {
	if err := a.Validate(); err != nil {
		return execution.Receipt{}, err
	}
	actorID, err := d.host.Ensure(ctx, a.ExecutionID)
	if err != nil {
		return execution.Receipt{}, fmt.Errorf("ensure host for %s: %w", a.ExecutionID, err)
	}
	status, err := d.host.Inspect(ctx, actorID)
	if err != nil {
		return execution.Receipt{}, fmt.Errorf("inspect host %s: %w", actorID, err)
	}
	if status.State == execution.StateWaiting {
		if err := d.host.Resume(ctx, actorID); err != nil {
			return execution.Receipt{}, fmt.Errorf("resume host %s: %w", actorID, err)
		}
	}
	ep, err := d.host.Endpoint(ctx, actorID)
	if err != nil {
		return execution.Receipt{}, fmt.Errorf("endpoint for host %s: %w", actorID, err)
	}
	h, err := d.dial(ctx, ep)
	if err != nil {
		return execution.Receipt{}, fmt.Errorf("dial harness at %s: %w", ep.Address, err)
	}
	return h.Start(ctx, a)
}

// GRPCDialer dials harnesses over gRPC and reuses one connection per address.
// Each call carries the endpoint's metadata, which is how a shared ingress
// selects the actor.
type GRPCDialer struct {
	opts []grpc.DialOption
	// tunnelTLS secures the connection to the CONNECT proxy for endpoints that
	// set Tunnel. It is nil when the dialer has no TLS configuration.
	tunnelTLS *tls.Config

	mu    sync.Mutex
	conns map[string]*grpc.ClientConn
}

// NewGRPCDialer returns a dialer. The caller supplies transport credentials
// through opts.
func NewGRPCDialer(opts ...grpc.DialOption) *GRPCDialer {
	return &GRPCDialer{opts: opts, conns: make(map[string]*grpc.ClientConn)}
}

// Dial implements Dialer. Endpoints with Tunnel set are reached through an
// HTTP CONNECT tunnel; the gRPC connection runs inside it in plaintext, because
// the tunnel is already TLS to the proxy and the Harness serves plaintext gRPC.
func (g *GRPCDialer) Dial(_ context.Context, ep hosts.Endpoint) (execution.Harness, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := ep.Address
	if ep.Tunnel != nil {
		key = tunnelKey(ep)
	}
	conn, ok := g.conns[key]
	if !ok {
		var err error
		if ep.Tunnel != nil {
			conn, err = g.newTunnelConn(ep)
		} else {
			conn, err = grpc.NewClient(ep.Address, g.opts...)
		}
		if err != nil {
			return nil, fmt.Errorf("open connection to %s: %w", ep.Address, err)
		}
		g.conns[key] = conn
	}
	return &routedHarness{
		inner:    newGRPCHarness(harnessv1.NewHarnessClient(conn)),
		metadata: ep.Metadata,
	}, nil
}

// newTunnelConn creates a gRPC connection whose transport is a fresh CONNECT
// tunnel for ep, opened lazily by gRPC.
func (g *GRPCDialer) newTunnelConn(ep hosts.Endpoint) (*grpc.ClientConn, error) {
	if g.tunnelTLS == nil {
		return nil, errors.New("tunnel endpoints require a TLS-configured dialer")
	}
	tlsCfg := g.tunnelTLS
	tunnel := ep.Tunnel
	conn, err := grpc.NewClient("passthrough:///tunnel",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return dialConnectTunnel(ctx, ep.Address, tlsCfg, tunnel)
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("create tunnel connection to %s: %w", ep.Address, err)
	}
	return conn, nil
}

// Close closes every cached connection.
func (g *GRPCDialer) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var firstErr error
	for addr, conn := range g.conns {
		if err := conn.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		delete(g.conns, addr)
	}
	return firstErr
}

// routedHarness adds the endpoint metadata to every outgoing call.
type routedHarness struct {
	inner    execution.Harness
	metadata map[string]string
}

func (r *routedHarness) Start(ctx context.Context, a execution.Assignment) (execution.Receipt, error) {
	return r.inner.Start(r.withMetadata(ctx), a)
}

func (r *routedHarness) Inspect(ctx context.Context, id execution.ExecutionID) (execution.Status, error) {
	return r.inner.Inspect(r.withMetadata(ctx), id)
}

func (r *routedHarness) withMetadata(ctx context.Context) context.Context {
	if len(r.metadata) == 0 {
		return ctx
	}
	kv := make([]string, 0, 2*len(r.metadata))
	for k, v := range r.metadata {
		kv = append(kv, k, v)
	}
	return metadata.AppendToOutgoingContext(ctx, kv...)
}
