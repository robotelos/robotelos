// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/mcpegress"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// sameOrigin is a request gate for these tests: a request may go only to the scheme, host and port of the server.
func sameOrigin(server *url.URL, r *http.Request) error {
	request := r.URL
	if server.Scheme != request.Scheme || server.Host != request.Host {
		return fmt.Errorf("%s is not the origin of the server", request.Host)
	}
	return nil
}

// counting is a server that records every request it gets and answers none of them usefully.
func counting(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var n atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(server.Close)
	return server, &n
}

// sseElsewhere is an SSE server whose endpoint event names messages, an address on another origin.
func sseElsewhere(t *testing.T, messages string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", messages)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	return server
}

func TestAGateRefusesTheMessageAddressAnSSEServerNamesOnAnotherOrigin(t *testing.T) {
	other, reached := counting(t)
	server := sseElsewhere(t, other.URL+"/messages")
	client := New(local(t), fast()).WithRequestGate(sameOrigin)

	_, err := client.CallToolKeyed(context.Background(), Target{URL: server.URL + "/sse", Transport: TransportSSE}, "echo", nil, "key")
	if !errors.Is(err, ErrRequestRefused) || !errors.Is(err, ErrNotSent) {
		t.Fatalf("err = %v, want a refused request that was not sent", err)
	}
	if n := reached.Load(); n != 0 {
		t.Fatalf("the other origin got %d requests, want none", n)
	}
}

func TestWithoutAGateTheMessageAddressOfAnSSEServerIsCalledAsBefore(t *testing.T) {
	other, reached := counting(t)
	server := sseElsewhere(t, other.URL+"/messages")
	client := New(local(t), fast())

	_, _ = client.CallToolKeyed(context.Background(), Target{URL: server.URL + "/sse", Transport: TransportSSE}, "echo", nil, "")
	if reached.Load() == 0 {
		t.Fatal("the other origin got no request: the control plane's client must stay unchanged")
	}
}

func TestAGateSeesEveryRequestOfACallOverBothTransports(t *testing.T) {
	server := httptest.NewServer(mcpmock.Handler())
	t.Cleanup(server.Close)
	for transport, path := range map[string]string{TransportStreamableHTTP: "/mcp", TransportSSE: "/sse"} {
		var seen atomic.Int64
		gate := func(s *url.URL, r *http.Request) error {
			seen.Add(1)
			return sameOrigin(s, r)
		}
		got, err := New(local(t), fast()).WithRequestGate(gate).CallTool(context.Background(), Target{URL: server.URL + path, Transport: transport}, "echo", map[string]any{"message": "hi"})
		if err != nil || got.Text != "hi" {
			t.Fatalf("%s: %+v, %v", transport, got, err)
		}
		// initialize, initialized and tools/call at least, each through the gate.
		if seen.Load() < 3 {
			t.Errorf("%s: the gate saw %d requests, want every one (at least 3)", transport, seen.Load())
		}
	}
}

func TestAGateThatRefusesTheServerSendsNothing(t *testing.T) {
	server, reached := counting(t)
	refuse := func(*url.URL, *http.Request) error { return errors.New("not listed") }
	for _, transport := range []string{TransportStreamableHTTP, TransportSSE} {
		_, err := New(local(t), fast()).WithRequestGate(refuse).CallTool(context.Background(), Target{URL: server.URL + "/mcp", Transport: transport}, "echo", nil)
		if !errors.Is(err, ErrRequestRefused) || !errors.Is(err, ErrNotSent) {
			t.Fatalf("%s: err = %v, want a refused request that was not sent", transport, err)
		}
	}
	if n := reached.Load(); n != 0 {
		t.Fatalf("the server got %d requests, want none", n)
	}
}

func TestARedirectIsNotFollowedWithAGate(t *testing.T) {
	target, reached := counting(t)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/mcp", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirector.Close)
	_, err := New(local(t), fast()).WithRequestGate(sameOrigin).CallTool(context.Background(), Target{URL: redirector.URL + "/mcp", Transport: TransportStreamableHTTP}, "echo", nil)
	if err == nil || !errors.Is(err, ErrNotSent) {
		t.Fatalf("err = %v, want a failure before tools/call", err)
	}
	if n := reached.Load(); n != 0 {
		t.Fatalf("the redirect target got %d requests, want none", n)
	}
}

func TestARequestRefusedOnceTheCallIsUnderwayIsAnUnknownOutcome(t *testing.T) {
	server := httptest.NewServer(mcpmock.Handler())
	t.Cleanup(server.Close)
	// The gate lets the session open, then refuses the requests of tools/call. The client decides by position, never by
	// the kind of the error: once tools/call is underway, a failure leaves open whether the tool ran.
	gate := func(_ *url.URL, r *http.Request) error {
		if _, underway := r.Context().Value(callStatusKey{}).(*callStatus); underway {
			return errors.New("refused late")
		}
		return nil
	}
	_, err := New(local(t), fast()).WithRequestGate(gate).CallTool(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}, "echo", map[string]any{"message": "x"})
	if !errors.Is(err, ErrOutcomeUnknown) || errors.Is(err, ErrNotSent) {
		t.Fatalf("err = %v, want an unknown outcome that is not not sent", err)
	}
}

func TestTheEngineRulesRefuseAnSSEMessageAddressOnAnotherListedOrAnUnlistedOrigin(t *testing.T) {
	listed, reachedListed := counting(t)
	unlisted, reachedUnlisted := counting(t)
	for _, messages := range []string{listed.URL + "/messages", unlisted.URL + "/messages"} {
		server := sseElsewhere(t, messages)
		rules, err := mcpegress.Parse(server.URL+","+listed.URL, true, "localhost")
		if err != nil {
			t.Fatal(err)
		}
		_, err = New(local(t), fast()).WithRequestGate(rules.Gate).CallToolKeyed(context.Background(), Target{URL: server.URL + "/sse", Transport: TransportSSE}, "echo", nil, "key")
		if !errors.Is(err, ErrRequestRefused) || !errors.Is(err, ErrNotSent) {
			t.Fatalf("%s: err = %v, want a refused request that was not sent", messages, err)
		}
	}
	if reachedListed.Load()+reachedUnlisted.Load() != 0 {
		t.Fatalf("requests reached the other origins: listed %d, unlisted %d", reachedListed.Load(), reachedUnlisted.Load())
	}
}
