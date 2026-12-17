// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpegress

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
)

func TestSameOriginComparesNormalisedOrigins(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"https://mcp.example.com/mcp", "https://MCP.example.com:443/messages?x=1", true},
		{"http://127.0.0.1:8080/sse", "http://127.0.0.1:8080/messages", true},
		{"https://mcp.example.com", "https://mcp.example.com:8443", false},
		{"https://mcp.example.com", "http://mcp.example.com", false},
		{"https://mcp.example.com", "https://other.example.com", false},
		{"https://mcp.example.com", "https://user@mcp.example.com", false},
		{"ftp://mcp.example.com", "ftp://mcp.example.com", false},
	} {
		a, _ := url.Parse(c.a)
		b, _ := url.Parse(c.b)
		if got := SameOrigin(a, b); got != c.want {
			t.Errorf("SameOrigin(%s, %s) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
	if SameOrigin(nil, nil) {
		t.Error("SameOrigin(nil, nil) = true")
	}
}

func TestTheGateNeedsAListedOriginAndTheOriginOfTheServer(t *testing.T) {
	rules, err := Parse("http://127.0.0.1:8080,http://127.0.0.1:9090", true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	server, _ := url.Parse("http://127.0.0.1:8080/sse")
	for _, c := range []struct {
		request string
		ok      bool
	}{
		{"http://127.0.0.1:8080/messages?session=1", true},
		{"http://127.0.0.1:9090/messages", false}, // listed, but another origin than the server
		{"http://127.0.0.1:7070/messages", false}, // not listed
	} {
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, c.request, http.NoBody)
		err := rules.Gate(server, r)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrRefused)) {
			t.Errorf("Gate(%s) = %v, want ok=%v", c.request, err, c.ok)
		}
	}
	unlisted, _ := url.Parse("http://127.0.0.1:7070/sse")
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, unlisted.String(), http.NoBody)
	if err := rules.Gate(unlisted, r); !errors.Is(err, ErrRefused) {
		t.Errorf("a server that is not listed passed the gate: %v", err)
	}
	if err := rules.Gate(server, nil); !errors.Is(err, ErrRefused) {
		t.Errorf("no request passed the gate: %v", err)
	}
}
