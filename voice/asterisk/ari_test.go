// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestExternalMediaChannelLifecycle(t *testing.T) {
	steps := []struct {
		method, path string
		query        url.Values
		status       int
		body         string
	}{
		{http.MethodPost, "/ari/channels/externalMedia", url.Values{
			"app": {"lab"}, "channelId": {"assistant-1"}, "external_host": {"127.0.0.1:20000"},
			"format": {"ulaw"}, "encapsulation": {"rtp"}, "transport": {"udp"},
			"connection_type": {"client"}, "direction": {"both"},
		}, 200, `{"id":"assistant-1"}`},
		{http.MethodGet, "/ari/channels/assistant-1", nil, 200, `{"id":"assistant-1"}`},
		{http.MethodGet, "/ari/channels/assistant-1/variable", url.Values{"variable": {"UNICASTRTP_LOCAL_ADDRESS"}}, 200, `{"value":"127.0.0.1"}`},
		{http.MethodGet, "/ari/channels/assistant-1/variable", url.Values{"variable": {"UNICASTRTP_LOCAL_PORT"}}, 200, `{"value":"12345"}`},
		{http.MethodPost, "/ari/bridges/humans/addChannel", url.Values{"channel": {"assistant-1"}}, 204, ""},
		{http.MethodGet, "/ari/bridges/humans", nil, 200, `{"channels":["a","b","assistant-1"]}`},
		{http.MethodDelete, "/ari/channels/assistant-1", nil, 204, ""},
		{http.MethodGet, "/ari/channels/assistant-1", nil, 404, ""},
		{http.MethodGet, "/ari/bridges/humans", nil, 200, `{"channels":["a","b"]}`},
		{http.MethodDelete, "/ari/channels/assistant-1", nil, 404, ""},
	}
	at := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := at
		at++
		if n >= len(steps) {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		user, password, ok := r.BasicAuth()
		if !ok || user != "lab" || password != "test-only" {
			t.Error("missing ARI authorization")
		}
		want := steps[n]
		if r.Method != want.method || r.URL.Path != want.path || r.URL.Query().Encode() != want.query.Encode() {
			t.Errorf("request %d = %s %s, want %s %s?%s", n, r.Method, r.URL, want.method, want.path, want.query.Encode())
		}
		w.WriteHeader(want.status)
		_, _ = io.WriteString(w, want.body)
	}))
	t.Cleanup(server.Close)

	c, err := New(server.URL+"/ari", "lab", "test-only", "lab")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	id := "assistant-1"
	if err := c.Create(ctx, id, netip.MustParseAddrPort("127.0.0.1:20000")); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Exists(ctx, id); err != nil || !ok {
		t.Fatalf("channel exists=%t, err=%v", ok, err)
	}
	if peer, err := c.Peer(ctx, id); err != nil || peer.String() != "127.0.0.1:12345" {
		t.Fatalf("peer=%v, err=%v", peer, err)
	}
	if err := c.Attach(ctx, "humans", id); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Attached(ctx, "humans", id); err != nil || !ok {
		t.Fatalf("attached=%t, err=%v", ok, err)
	}
	if err := c.Remove(ctx, id); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Exists(ctx, id); err != nil || ok {
		t.Fatalf("removed channel exists=%t, err=%v", ok, err)
	}
	if ok, err := c.Attached(ctx, "humans", id); err != nil || ok {
		t.Fatalf("removed channel attached=%t, err=%v", ok, err)
	}
	if err := c.Remove(ctx, id); err != nil {
		t.Fatal(err)
	}
}

func TestCreateDoesNotFollowRedirectOrRetryOnFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/externalMedia"):
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		case strings.HasSuffix(r.URL.Path, "/assistant-1"):
			w.WriteHeader(http.StatusBadGateway)
		default:
			t.Error("ARI client followed a redirect")
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(server.Close)
	c, err := New(server.URL+"/ari", "lab", "test-only", "lab")
	if err != nil {
		t.Fatal(err)
	}
	var status *StatusError
	err = c.Create(t.Context(), "assistant-1", netip.MustParseAddrPort("127.0.0.1:20000"))
	if !errors.As(err, &status) || status.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected redirect status, got %v", err)
	}
	if ok, err := c.Exists(t.Context(), "assistant-1"); ok || !errors.As(err, &status) || status.Code != http.StatusBadGateway {
		t.Fatalf("a server error leaves channel existence unknown: exists=%t err=%v", ok, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Remove(ctx, "assistant-1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestChannelIDSupportsAsteriskDialogIdentifiers(t *testing.T) {
	if !validID.MatchString("1730000000.17") {
		t.Fatal("expected an Asterisk-generated channel ID to be accepted")
	}
	for _, id := range []string{"", ".", "..", "a/b", "a%2fb"} {
		if validID.MatchString(id) {
			t.Errorf("accepted a non-channel path segment %q", id)
		}
	}
}

func TestInvalidARIInputsStopBeforeSendingRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected ARI request: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)

	for _, endpoint := range []string{"%invalid", "http://", "ftp://localhost/ari", server.URL + "?x=y", server.URL + "#fragment"} {
		if _, err := New(endpoint, "lab", "test-only", "lab"); err == nil {
			t.Errorf("accepted invalid endpoint %q", endpoint)
		}
	}
	if _, err := New(server.URL, "lab", "", "lab"); err == nil {
		t.Error("accepted a missing password")
	}
	c, err := New(server.URL, "lab", "test-only", "lab")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	invalid := "../escape"
	if err := c.Create(ctx, "assistant", netip.MustParseAddrPort("224.0.0.1:20000")); err == nil {
		t.Error("accepted multicast RTP destination")
	}
	if present, err := c.Exists(ctx, invalid); present || err == nil {
		t.Errorf("invalid channel existence: present=%t err=%v", present, err)
	}
	if peer, err := c.Peer(ctx, invalid); peer.IsValid() || err == nil {
		t.Errorf("invalid channel peer: peer=%v err=%v", peer, err)
	}
	if err := c.Attach(ctx, invalid, "assistant"); err == nil {
		t.Error("accepted invalid bridge on attachment")
	}
	if present, err := c.Attached(ctx, "humans", invalid); present || err == nil {
		t.Errorf("invalid membership lookup: present=%t err=%v", present, err)
	}
	if err := c.Remove(ctx, invalid); err == nil {
		t.Error("accepted an invalid channel on removal")
	}
}

func TestPeerRejectsUnusableProviderResponses(t *testing.T) {
	for _, tc := range []struct {
		name, address, port string
		addressStatus       int
		portStatus          int
	}{
		{"address HTTP error", "", "", http.StatusBadGateway, http.StatusOK},
		{"port HTTP error", `{"value":"127.0.0.1"}`, "", http.StatusOK, http.StatusBadGateway},
		{"malformed JSON", `{`, "", http.StatusOK, http.StatusOK},
		{"invalid address", `{"value":"unusable"}`, `{"value":"1234"}`, http.StatusOK, http.StatusOK},
		{"invalid port", `{"value":"127.0.0.1"}`, `{"value":"65536"}`, http.StatusOK, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("variable") {
				case "UNICASTRTP_LOCAL_ADDRESS":
					w.WriteHeader(tc.addressStatus)
					_, _ = io.WriteString(w, tc.address)
				case "UNICASTRTP_LOCAL_PORT":
					w.WriteHeader(tc.portStatus)
					_, _ = io.WriteString(w, tc.port)
				default:
					t.Errorf("unexpected ARI request: %s", r.URL)
					w.WriteHeader(http.StatusInternalServerError)
				}
			}))
			t.Cleanup(server.Close)
			c, err := New(server.URL, "lab", "test-only", "lab")
			if err != nil {
				t.Fatal(err)
			}
			if peer, err := c.Peer(t.Context(), "assistant"); peer.IsValid() || err == nil {
				t.Fatalf("unusable provider peer: peer=%v err=%v", peer, err)
			}
		})
	}
}
