// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// A call that fails before its tools/call was sent says ErrNotSent: an incomplete key, no connection, a
// connection that the policy refuses, or a server that cannot be reached.
func TestACallThatFailsBeforeItsToolsCallIsNotSent(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	incomplete := key
	incomplete.AgentID = ""
	other := key
	other.ServerID = "other"
	closed := httptest.NewServer(mcpmock.Handler())
	closedURL := closed.URL
	closed.Close()
	unreachable := Static{key: {URL: closedURL + "/mcp", Transport: mcpclient.TransportStreamableHTTP}}
	badTransport := Static{key: {URL: w.server.URL + "/mcp", Transport: "carrier-pigeon"}}
	for name, c := range map[string]struct {
		connections Connections
		key         Key
	}{
		"incomplete key": {w.connections, incomplete},
		"no connection":  {w.connections, other},
		"unreachable":    {unreachable, key},
		"bad transport":  {badTransport, key},
	} {
		if _, err := echo(ctx, runner(c.connections, loopback(t)), c.key); !errors.Is(err, ErrNotSent) {
			t.Errorf("%s: error %v, want ErrNotSent", name, err)
		}
	}
	if n := w.count("echo"); n != 0 {
		t.Fatalf("echo was called %d times, want 0", n)
	}
}

// A call whose tools/call was sent is never ErrNotSent and never sent again by the runner, also when its answer
// is lost: the server receives exactly one tools/call.
func TestToolsCallIsSentAtMostOnce(t *testing.T) {
	var calls atomic.Int64
	server := mcpmock.NewServer()
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/call" {
				calls.Add(1)
				return nil, errors.New("the answer is lost")
			}
			return next(ctx, method, req)
		}
	})
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(ts.Close)
	r := runner(Static{key: {URL: ts.URL, Transport: mcpclient.TransportStreamableHTTP}}, loopback(t))
	_, err := echo(context.Background(), r, key)
	if err == nil || errors.Is(err, ErrNotSent) {
		t.Fatalf("error %v, want a failed call that is not ErrNotSent", err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("tools/call reached the server %d times, want 1", n)
	}
}
