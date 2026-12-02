// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"testing"

	"github.com/robotelos/robotelos/voice/gateway"
)

func TestURLAllowed(t *testing.T) {
	allowed := []string{"http://host.docker.internal", "https://fixed.example:8443"}
	for raw, want := range map[string]bool{
		"http://host.docker.internal:54321": true,  // no port in the entry: any port
		"ws://host.docker.internal:54321":   true,  // ws is the websocket form of http
		"host.docker.internal:54321":        true,  // gRPC addresses have no scheme
		"http://HOST.docker.internal:80":    true,  // host names compare case-insensitively
		"https://host.docker.internal:1":    false, // tls where the entry is plain
		"wss://host.docker.internal:1":      false,
		"http://evil.example:54321":         false, // another host
		"evil.example:54321":                false,
		"http://host.docker.internal.evil":  false, // a longer host is another host
		"https://fixed.example:8443":        true,  // exact port
		"wss://fixed.example:8443":          true,
		"https://fixed.example:9":           false, // an entry with a port is exact
		"https://fixed.example":             false,
		"ftp://host.docker.internal:1":      false, // not a Robotelos transport
		"::not a url":                       false,
		"":                                  false,
	} {
		if got := gateway.URLAllowed(raw, allowed); got != want {
			t.Errorf("URLAllowed(%q) = %v, want %v", raw, got, want)
		}
	}
	if gateway.URLAllowed("http://host.docker.internal:1", nil) {
		t.Error("an empty allow-list must allow nothing")
	}
}
