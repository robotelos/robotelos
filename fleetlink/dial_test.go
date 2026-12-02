// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink_test

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleetlink"
)

func TestDialChecksWhatEachTransportNeeds(t *testing.T) {
	for name, tc := range map[string]struct {
		o    fleetlink.Options
		want string // empty: accepted
	}{
		"grpc with an address":             {fleetlink.Options{Transport: "grpc", GRPCAddress: "127.0.0.1:8443", Credential: "c"}, ""},
		"grpc without an address":          {fleetlink.Options{Transport: "grpc", URL: "https://h:1", Credential: "c"}, "address"},
		"http with a URL":                  {fleetlink.Options{Transport: "http", URL: "https://h:1", Credential: "c"}, ""},
		"http without a URL":               {fleetlink.Options{Transport: "http", GRPCAddress: "h:1", Credential: "c"}, "URL"},
		"ws is gone":                       {fleetlink.Options{Transport: "ws", URL: "https://h:1", Credential: "c"}, "unknown transport"},
		"auto with both":                   {fleetlink.Options{Transport: "auto", GRPCAddress: "h:1", URL: "https://h:2", Credential: "c"}, ""},
		"auto with a URL only":             {fleetlink.Options{Transport: "auto", URL: "https://h:2", Credential: "c"}, ""},
		"the default with a URL is auto":   {fleetlink.Options{GRPCAddress: "h:1", URL: "https://h:2", Credential: "c"}, ""},
		"the default with an address":      {fleetlink.Options{GRPCAddress: "h:1", Credential: "c"}, ""},
		"nothing to connect to":            {fleetlink.Options{Transport: "auto", Credential: "c"}, "address or a URL"},
		"no credential":                    {fleetlink.Options{Transport: "grpc", GRPCAddress: "h:1"}, "credential"},
		"an unknown transport":             {fleetlink.Options{Transport: "carrier-pigeon", GRPCAddress: "h:1", Credential: "c"}, "carrier-pigeon"},
		"a plain http URL beyond loopback": {fleetlink.Options{Transport: "http", URL: "http://control.example.com", Credential: "c"}, "loopback"},
		"a plain http URL on loopback":     {fleetlink.Options{Transport: "http", URL: "http://127.0.0.1:8080", Credential: "c"}, ""},
	} {
		l, err := fleetlink.Dial(tc.o)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			_ = l.Close()
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			if err == nil {
				_ = l.Close()
			}
			t.Errorf("%s: err = %v, want it to contain %q", name, err, tc.want)
		}
	}
}

func TestAutoDialOrdersTheTransportsGRPCFirst(t *testing.T) {
	l, err := fleetlink.Dial(fleetlink.Options{GRPCAddress: "127.0.0.1:1", URL: "https://127.0.0.1:2", Credential: "c"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if got := strings.Join(l.Transports(), ","); got != "grpc,http" {
		t.Fatalf("transports = %s, want grpc,http", got)
	}
}
