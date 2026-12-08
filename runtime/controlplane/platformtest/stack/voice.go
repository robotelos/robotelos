//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// VoiceProvider is a stand-in for the provider whose voice listing the catalog syncs. It answers what a test told it to,
// and answers an empty listing until then.
type VoiceProvider struct {
	server *httptest.Server
	mu     sync.Mutex
	status int
	body   string
}

func newVoiceProvider(t testing.TB) *VoiceProvider {
	p := &VoiceProvider{status: http.StatusOK, body: `{"voices":[]}`}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		status, body := p.status, p.body
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(p.server.Close)
	return p
}

// URL is the base URL of the provider.
func (p *VoiceProvider) URL() string { return p.server.URL }

// Respond sets the status and body of the next listings.
func (p *VoiceProvider) Respond(status int, body string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status, p.body = status, body
}
