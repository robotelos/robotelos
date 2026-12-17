// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
)

type countingCloser struct{ closed atomic.Int32 }

func (c *countingCloser) Close() error { c.closed.Add(1); return nil }

type nopConversation struct{ voice.Conversation }

// A gateway that is stopping refuses new sessions with 503 and reports that it is not ready, while its health check stays 200. The readiness
// check, like the health check, needs no token.
func TestAStoppingGatewayRefusesNewSessionsAndIsNotReady(t *testing.T) {
	opened := 0
	g := gateway.New(gateway.Config{
		APIKey: "k", APISecret: "s", LiveKitURL: "wss://lk.example", APIToken: "s3cret",
		OpenConversation: func(context.Context, gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			opened++
			return nil, nil, errors.New("not needed here")
		},
	})
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	do := func(method, path, auth, body string) int {
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if s := do(http.MethodGet, "/readyz", "", ""); s != http.StatusOK {
		t.Fatalf("readyz before Close: %d", s)
	}
	g.Close()
	if s := do(http.MethodGet, "/readyz", "", ""); s != http.StatusServiceUnavailable {
		t.Errorf("readyz while stopping: %d, want 503", s)
	}
	if s := do(http.MethodGet, "/healthz", "", ""); s != http.StatusOK {
		t.Errorf("healthz while stopping: %d, want 200", s)
	}
	if s := do(http.MethodPost, "/v1/sessions", "Bearer s3cret", `{"conversation_id":"c","robotelos_token":"t"}`); s != http.StatusServiceUnavailable {
		t.Errorf("start while stopping: %d, want 503", s)
	}
	if opened != 0 {
		t.Errorf("a stopping gateway opened %d conversations", opened)
	}
	if _, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: "c", RobotelosToken: "t"}); !errors.Is(err, gateway.ErrStopping) {
		t.Errorf("Start while stopping: %v, want ErrStopping", err)
	}
}

// Close can come while a start is opening the conversation over the network. The session is then refused, not left running after Close
// returned, and what the start opened is closed.
func TestAStartThatCrossesCloseIsRefusedAndReleasesWhatItOpened(t *testing.T) {
	closer := &countingCloser{}
	theCall := &call{done: make(chan struct{})}
	var g *gateway.Gateway
	g = gateway.New(gateway.Config{
		APIKey: "k", APISecret: "s", LiveKitURL: "wss://lk.example",
		NewTransport: func(string) voice.Transport { return theCall },
		OpenConversation: func(context.Context, gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			g.Close() // the gateway starts to stop while the conversation is opened
			return nopConversation{}, closer, nil
		},
	})
	if _, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: "c", RobotelosToken: "t"}); !errors.Is(err, gateway.ErrStopping) {
		t.Fatalf("Start: %v, want ErrStopping", err)
	}
	if g.Active() != 0 {
		t.Errorf("%d sessions run after Close", g.Active())
	}
	if closer.closed.Load() != 1 {
		t.Errorf("the conversation connection was closed %d times, want 1", closer.closed.Load())
	}
	select {
	case <-theCall.done:
	default:
		t.Error("the call was not closed")
	}
}

// A native start after Close is refused and leaves the transport and the closer to the caller, who still owns them.
func TestANativeStartAfterCloseIsRefusedAndLeavesTheResourcesToTheCaller(t *testing.T) {
	g := gateway.New(gateway.Config{})
	g.Close()
	closer := &countingCloser{}
	theCall := &call{done: make(chan struct{})}
	_, err := g.StartNative(t.Context(), gateway.PreparedSession{Conversation: nopConversation{}, Closer: closer, Transport: theCall})
	if !errors.Is(err, gateway.ErrStopping) {
		t.Fatalf("StartNative: %v, want ErrStopping", err)
	}
	if g.Active() != 0 || closer.closed.Load() != 0 {
		t.Errorf("active %d, closer closed %d times", g.Active(), closer.closed.Load())
	}
	select {
	case <-theCall.done:
		t.Error("the gateway closed a transport it does not own")
	default:
	}
}
