// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"time"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
)

// The transports an agent can use, by name.
const (
	TransportAuto = "auto"
	TransportGRPC = "grpc"
	// TransportHTTP is the coordinator's grpc-gateway endpoint: JSON over HTTP/1.1, for networks that do not carry HTTP/2.
	TransportHTTP = "http"
)

// Options says how an agent reaches the coordinator.
type Options struct {
	// Transport is auto, grpc or http. Empty is auto when a URL is given and grpc otherwise.
	Transport string
	// GRPCAddress is host:port of the coordinator's gRPC endpoint.
	GRPCAddress string
	// URL is the base URL of the coordinator's HTTP/1.1 endpoint (the grpc-gateway mapping of the same services).
	URL string
	// Credential is the fleet's enrollment credential.
	Credential string
	// TLS is the client side of the connection for every transport (see fleet.ClientTLS).
	TLS *tls.Config
	// ProbeTimeout and RetryPreferredEvery tune auto (see AutoOptions).
	ProbeTimeout        time.Duration
	RetryPreferredEvery time.Duration
	// OnSwitch is called when auto changes transport (see AutoOptions).
	OnSwitch func(from, to string, cause error)
}

// Link is a fleet.Control over the chosen transport or over several with failover.
type Link struct {
	*fleet.GRPCControl
	auto  *Auto
	names []string
	// grpc has the streams of the gRPC connection, when there is one, and http those of the HTTP/1.1
	// endpoint (Watch only). They are offered only while their transport is the one in use. Observe is
	// gRPC's alone: over HTTP/1.1 the agent reports with the unary calls, and says so with fleet.ErrNoStream.
	grpc, http *fleet.GRPCControl
}

var (
	_ fleet.Watcher  = (*Link)(nil)
	_ fleet.Observer = (*Link)(nil)
)

// Watch implements fleet.Watcher over the transport in use, when it holds streams.
func (l *Link) Watch(ctx context.Context, after int64) (fleet.WatchStream, error) {
	switch l.auto.Active() {
	case TransportGRPC:
		if l.grpc != nil {
			return l.grpc.Watch(ctx, after) //nolint:wrapcheck // the stream's own errors
		}
	case TransportHTTP:
		if l.http != nil {
			return l.http.Watch(ctx, after) //nolint:wrapcheck // the stream's own errors
		}
	}
	return nil, fleet.ErrNoStream
}

// Observe implements fleet.Observer over the gRPC connection while it is the transport in use.
func (l *Link) Observe(ctx context.Context, epoch, agentVersion string) (fleet.ObserveSession, error) {
	if l.grpc == nil || l.auto.Active() != TransportGRPC {
		return nil, fleet.ErrNoStream
	}
	return l.grpc.Observe(ctx, epoch, agentVersion) //nolint:wrapcheck // the stream's own errors
}

// Active names the transport that served the last call.
func (l *Link) Active() string { return l.auto.Active() }

// Transports lists the transports the link can use, most preferred first.
func (l *Link) Transports() []string { return append([]string(nil), l.names...) }

// Dial prepares the transports. Connections are made on the first call.
func Dial(o Options) (*Link, error) {
	if o.Credential == "" {
		return nil, errors.New("a credential is required")
	}
	mode := o.Transport
	if mode == "" {
		mode = TransportGRPC
		if o.URL != "" {
			mode = TransportAuto
		}
	}
	want := map[string]bool{}
	switch mode {
	case TransportAuto:
		want[TransportGRPC], want[TransportHTTP] = o.GRPCAddress != "", o.URL != ""
		if o.GRPCAddress == "" && o.URL == "" {
			return nil, errors.New("auto needs a gRPC address or a URL")
		}
	case TransportGRPC:
		if o.GRPCAddress == "" {
			return nil, errors.New("the grpc transport needs a gRPC address")
		}
		want[TransportGRPC] = true
	case TransportHTTP:
		if o.URL == "" {
			return nil, fmt.Errorf("the %s transport needs a URL", mode)
		}
		want[mode] = true
	default:
		return nil, fmt.Errorf("unknown transport %q: use auto, grpc or http", mode)
	}

	var (
		cands   []Candidate
		streams *fleet.GRPCControl
		httpCtl *fleet.GRPCControl
	)
	closeAll := func() {
		for _, c := range cands {
			if c.Closer != nil {
				_ = c.Closer.Close()
			}
		}
	}
	if want[TransportGRPC] {
		clients, err := fleet.DialAll(fleet.DialOptions{Address: o.GRPCAddress, Credential: o.Credential, TLS: o.TLS})
		if err != nil {
			return nil, err
		}
		streams = clients.Control()
		cands = append(cands, Candidate{Name: TransportGRPC, Client: clients.Sync, Closer: clients.Closer})
	}
	if want[TransportHTTP] {
		c, err := NewGatewayClient(ClientOptions{URL: o.URL, Credential: o.Credential, TLS: o.TLS})
		if err != nil {
			closeAll()
			return nil, err
		}
		httpCtl = fleet.NewStreamControl(c, c)
		cands = append(cands, Candidate{Name: TransportHTTP, Client: c, Closer: c})
	}
	auto, err := NewAuto(cands, AutoOptions{ProbeTimeout: o.ProbeTimeout, RetryPreferredEvery: o.RetryPreferredEvery, OnSwitch: o.OnSwitch})
	if err != nil {
		closeAll()
		return nil, err
	}
	names := make([]string, len(cands))
	for i, c := range cands {
		names[i] = c.Name
	}
	var client fleetv1.FleetSyncClient = auto
	return &Link{GRPCControl: fleet.NewClientControl(client, auto), auto: auto, names: names, grpc: streams, http: httpCtl}, nil
}
