// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// metaRecorder serves the mock with a middleware that records the _meta of every tools/call it receives.
func metaRecorder(t *testing.T) (Target, func() []map[string]any) {
	t.Helper()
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
	return Target{URL: ts.URL, Transport: TransportStreamableHTTP}, func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), seen...)
	}
}

func TestCallToolKeyedCarriesTheKeyInMeta(t *testing.T) {
	target, seen := metaRecorder(t)
	got, err := New(local(t), fast()).CallToolKeyed(context.Background(), target, "echo", map[string]any{"message": "hello"}, "k-123")
	if err != nil || got.IsError || got.Text != "hello" {
		t.Fatalf("echo = %+v, %v", got, err)
	}
	metas := seen()
	if len(metas) != 1 || metas[0][IdempotencyKeyMeta] != "k-123" || len(metas[0]) != 1 {
		t.Fatalf("_meta = %v, want only %s = k-123", metas, IdempotencyKeyMeta)
	}
}

func TestCallToolWithoutAKeySendsNoMeta(t *testing.T) {
	target, seen := metaRecorder(t)
	client := New(local(t), fast())
	if _, err := client.CallTool(context.Background(), target, "echo", map[string]any{"message": "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CallToolKeyed(context.Background(), target, "echo", map[string]any{"message": "b"}, ""); err != nil {
		t.Fatal(err)
	}
	for _, meta := range seen() {
		if len(meta) != 0 {
			t.Fatalf("_meta = %v, want none", meta)
		}
	}
	if n := len(seen()); n != 2 {
		t.Fatalf("%d calls reached the server, want 2", n)
	}
}

func TestTheKeyIsNotInTheErrorOfAFailingCall(t *testing.T) {
	const secret = "k-secret-777"
	server := serve(t)
	server.Close()
	_, err := New(local(t), fast()).CallToolKeyed(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}, "echo", nil, secret)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("err = %v", err)
	}
}
