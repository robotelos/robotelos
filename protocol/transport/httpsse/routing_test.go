// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package httpsse

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

func TestReplicaRoutingAcceptsOnlyConfiguredWorkloadOrdinals(t *testing.T) {
	routing, err := NewReplicaRouting("gateway-0", "gateway-peers.data.svc.cluster.local", 8787)
	if err != nil {
		t.Fatal(err)
	}
	suffix := "." + protocol.NewID("cn")
	if owner, ok := routing.destination("gateway-12" + suffix); !ok || owner != "gateway-12" {
		t.Fatalf("valid local workload owner = %q, valid = %t", owner, ok)
	}
	for _, id := range []string{
		"another-workload-12" + suffix,
		"gateway-12.other-namespace" + suffix,
		"gateway-001" + suffix,
		"gateway-123456789012" + suffix,
		"gateway-12.cn_short",
		"gateway-12.cn_0123456789abcdef0123456789abcdeg",
	} {
		if owner, ok := routing.destination(id); ok {
			t.Errorf("unexpected route to %q for %q", owner, id)
		}
	}
}

func TestReplicaRoutingRejectsIncompleteSettings(t *testing.T) {
	for _, cfg := range []struct {
		owner, domain string
		port          uint16
	}{
		{"gateway", "gateway-peers.data.svc.cluster.local", 8787},
		{"gateway-0", "", 8787},
		{"", "gateway-peers.data.svc.cluster.local", 8787},
		{"gateway-0", "gateway-peers.data.svc.cluster.local", 0},
		{"gateway-0", "gateway-peers.data.svc:8787", 8787},
	} {
		if _, err := NewReplicaRouting(cfg.owner, cfg.domain, cfg.port); err == nil {
			t.Errorf("accepted invalid settings %+v", cfg)
		}
	}
}

// The pod that owns the stream decides about the request again, so it needs both tokens of a gateway.
func TestTheRelayBringsTheEndUsersTokenToTheOwner(t *testing.T) {
	got := make(chan http.Header, 1)
	owner := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got <- r.Header }))
	defer owner.Close()
	routing, err := NewReplicaRouting("gateway-1", "gateway-peers.data.svc.cluster.local", 8787)
	if err != nil {
		t.Fatal(err)
	}
	peer := routing.transport.(*http.Transport)
	peer.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, owner.Listener.Addr().String())
	}
	defer peer.CloseIdleConnections()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/rpc", http.NoBody)
	r.Header.Set("Authorization", "Bearer gateway")
	r.Header.Set("X-Auth-Identity", "Bearer una")
	routing.relay(httptest.NewRecorder(), r, "gateway-0", []byte("{}"))
	h := <-got
	if h.Get("Authorization") != "Bearer gateway" || h.Get("X-Auth-Identity") != "Bearer una" {
		t.Fatalf("the owner received %v", h)
	}
}
