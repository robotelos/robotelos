// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package netaddr

import "testing"

func TestIsLoopback(t *testing.T) {
	tests := map[string]bool{
		"127.0.0.1:8787":            true,
		"127.1.2.3:1":               true,
		"localhost:8787":            true,
		"[::1]:8787":                true,
		":8787":                     false,
		"0.0.0.0:8787":              false,
		"[::]:8787":                 false,
		"10.0.0.5:8787":             false,
		"robotelos.example.com:443": false,
	}
	for address, want := range tests {
		got, err := IsLoopback(address)
		if err != nil || got != want {
			t.Errorf("IsLoopback(%q) = %v, %v; want %v", address, got, err, want)
		}
	}
	for _, bad := range []string{"", "no-port", "127.0.0.1"} {
		if _, err := IsLoopback(bad); err == nil {
			t.Errorf("IsLoopback(%q) accepted an address without host:port", bad)
		}
	}
}
