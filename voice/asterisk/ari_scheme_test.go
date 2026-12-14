// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import "testing"

// TestNewAllowsPlainHTTPOnlyOnLoopback keeps ARI credentials, sent with basic
// authentication on every request, off unencrypted links beyond the host.
func TestNewAllowsPlainHTTPOnlyOnLoopback(t *testing.T) {
	for _, tc := range []struct {
		endpoint string
		ok       bool
	}{
		{"http://localhost:8088/ari", true},
		{"http://LOCALHOST:8088/ari", true},
		{"http://127.0.0.1:8088/ari", true},
		{"http://127.10.20.30/ari", true},
		{"http://[::1]:8088/ari", true},
		{"https://asterisk.example:8089/ari", true},
		{"https://192.0.2.10/ari", true},
		{"https://127.0.0.1/ari", true},
		{"http://asterisk.example:8088/ari", false},
		{"http://192.0.2.10:8088/ari", false},
		{"http://10.0.0.5/ari", false},
		{"http://[2001:db8::1]:8088/ari", false},
		{"http://[::ffff:192.0.2.10]/ari", false},
		{"http://0.0.0.0:8088/ari", false},
		{"http://localhost.example/ari", false},
		{"http://127.0.0.1.example/ari", false},
	} {
		_, err := New(tc.endpoint, "lab", "test-only", "lab")
		if got := err == nil; got != tc.ok {
			t.Errorf("New(%q) accepted=%v, want %v (err=%v)", tc.endpoint, got, tc.ok, err)
		}
	}
}
