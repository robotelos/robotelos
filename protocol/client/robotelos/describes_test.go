// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos

import (
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

func TestDescribesTargetOnlyWhenTheDocumentListsTheTargetsOwnAddress(t *testing.T) {
	doc := protocol.Discovery{Transports: []protocol.DiscoveredTransport{
		{Transport: "ws", URL: "wss://Gw.Example.com/p/v1/ws"},
		{Transport: "sse", URL: "https://gw.example.com/p"},
		{Transport: "grpc", URL: "gw.example.com:50051"},
	}}
	cases := []struct {
		name, target string
		want         bool
	}{
		{"the ws address", "wss://gw.example.com/p/v1/ws", true},
		{"the ws address, other letter case and a slash", "WSS://GW.example.com/p/v1/ws/", true},
		{"the sse base", "https://gw.example.com/p", true},
		{"the grpc address", "GW.example.com:50051", true},
		{"another host", "wss://evil.example.com/p/v1/ws", false},
		{"another port", "wss://gw.example.com:8443/p/v1/ws", false},
		{"another scheme", "ws://gw.example.com/p/v1/ws", false},
		{"another path", "wss://gw.example.com/q/v1/ws", false},
		{"another grpc port", "gw.example.com:1", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DescribesTarget(doc, tc.target); got != tc.want {
				t.Errorf("DescribesTarget(%q) = %v, want %v", tc.target, got, tc.want)
			}
		})
	}
	if DescribesTarget(protocol.Discovery{}, "wss://gw.example.com/p/v1/ws") {
		t.Error("an empty document describes nothing")
	}
}
