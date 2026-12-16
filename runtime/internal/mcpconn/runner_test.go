// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

var key = Key{AccountID: "acc", AgentID: "agent", Environment: "prod", ReleaseDigest: "sha256:1", ServerID: "srv", EffectiveRevision: "sha256:rev"}

type world struct {
	connections Static
	count       func(tool string) int
	server      *httptest.Server
}

func newWorld(t *testing.T) world {
	t.Helper()
	handler, count := mcpmock.CountingHandler()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return world{
		connections: Static{key: {URL: server.URL + "/mcp", Transport: mcpclient.TransportStreamableHTTP}},
		count:       count,
		server:      server,
	}
}

func loopback(t *testing.T) mcpclient.Policy {
	t.Helper()
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func runner(connections Connections, policy mcpclient.Policy) *Runner {
	limits := mcpclient.Limits{Connect: 2 * time.Second, Operation: 5 * time.Second, Call: 5 * time.Second, MaxBytes: 1 << 20, MaxTools: 100}
	return NewRunner(connections, mcpclient.New(policy, limits))
}

func echo(ctx context.Context, r *Runner, k Key) (mcpclient.CallResult, error) {
	return r.CallTool(ctx, k, "echo", map[string]any{"message": "hello"}, "")
}

func TestTheIdempotencyKeyIsPassedToTheServer(t *testing.T) {
	var mu sync.Mutex
	var seen []map[string]any
	server := mcpmock.NewServer()
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
				mu.Lock()
				seen = append(seen, params.GetMeta())
				mu.Unlock()
			}
			return next(ctx, method, req)
		}
	})
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(ts.Close)
	r := runner(Static{key: {URL: ts.URL, Transport: mcpclient.TransportStreamableHTTP}}, loopback(t))
	for _, k := range []string{"wire-key-1", ""} {
		if _, err := r.CallTool(context.Background(), key, "echo", map[string]any{"message": "hi"}, k); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[0][mcpclient.IdempotencyKeyMeta] != "wire-key-1" || len(seen[1]) != 0 {
		t.Fatalf("_meta = %v, want the key on the first call and none on the second", seen)
	}
}

func TestRunnerCallsTheToolAndReturnsItsText(t *testing.T) {
	w := newWorld(t)
	got, err := echo(context.Background(), runner(w.connections, loopback(t)), key)
	if err != nil || got.IsError || got.Text != "hello" {
		t.Fatalf("echo = %+v, %v", got, err)
	}
	if n := w.count("echo"); n != 1 {
		t.Fatalf("echo was called %d times, want 1", n)
	}
}

func TestAKeyThatDiffersInOnePartIsNotFoundAndNothingIsSent(t *testing.T) {
	for name, change := range map[string]func(*Key){
		"account":     func(k *Key) { k.AccountID = "other" },
		"agent":       func(k *Key) { k.AgentID = "other" },
		"environment": func(k *Key) { k.Environment = "dev" },
		"release":     func(k *Key) { k.ReleaseDigest = "sha256:2" },
		"server":      func(k *Key) { k.ServerID = "unknown" },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			other := key
			change(&other)
			_, err := echo(context.Background(), runner(w.connections, loopback(t)), other)
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf("err = %v, want ErrNotFound", err)
			}
			if n := w.count("echo"); n != 0 {
				t.Fatalf("echo was called %d times, want 0", n)
			}
		})
	}
}

func TestAPolicyWithoutTheAddressBlocksTheCall(t *testing.T) {
	w := newWorld(t)
	_, err := echo(context.Background(), runner(w.connections, mcpclient.Policy{AllowHTTP: true}), key)
	if !errors.Is(err, mcpclient.ErrBlockedAddress) {
		t.Fatalf("err = %v, want ErrBlockedAddress", err)
	}
	if n := w.count("echo"); n != 0 {
		t.Fatalf("echo was called %d times, want 0", n)
	}
}

func TestACancelledContextSendsNothing(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := echo(ctx, runner(w.connections, loopback(t)), key)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if n := w.count("echo"); n != 0 {
		t.Fatalf("echo was called %d times, want 0", n)
	}
}

func TestATransportFailureIsReturned(t *testing.T) {
	w := newWorld(t)
	w.server.Close()
	_, err := echo(context.Background(), runner(w.connections, loopback(t)), key)
	if !errors.Is(err, mcpclient.ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
}

func TestAToolErrorIsAResult(t *testing.T) {
	w := newWorld(t)
	got, err := runner(w.connections, loopback(t)).CallTool(context.Background(), key, "fail", nil, "")
	if err != nil || !got.IsError || !strings.Contains(got.Text, "on purpose") {
		t.Fatalf("fail = %+v, %v", got, err)
	}
	if n := w.count("fail"); n != 1 {
		t.Fatalf("fail was called %d times, want 1", n)
	}
}
