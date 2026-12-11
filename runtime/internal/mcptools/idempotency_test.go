// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcptools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
	"github.com/robotelos/robotelos/runtime/internal/obs/obstest"
)

// The wire value must stay the same across deploys: a server that stores it recognises a call again only if
// the platform derives the same value. This vector was computed outside Go (printf | sha256sum) from the
// framing documented at wireKey.
func TestTheWireKeyMatchesAFixedVector(t *testing.T) {
	const want = "809c9c6a153a765e2e8ba7e11a02a55c64e82281784d76c2e9ea8d5449ff032e"
	if got := wireKey("acc", "run-1/m1/t0"); got != want {
		t.Fatalf("wireKey = %s, want %s", got, want)
	}
}

func TestTheWireKeyFramingIsUnambiguous(t *testing.T) {
	if wireKey("a", "bc") == wireKey("ab", "c") {
		t.Fatal("('a','bc') and ('ab','c') have the same wire key")
	}
	if wireKey("acc", "k") == wireKey("other", "k") {
		t.Fatal("two accounts have the same wire key")
	}
	if wireKey("acc", "") != "" {
		t.Fatal("an empty engine key has a wire key")
	}
}

// metaProvider is a provider whose server records the _meta of every tools/call it receives.
func metaProvider(t *testing.T) (*Provider, *obstest.Observer, func() []map[string]any) {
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
	o := obstest.New(t)
	p, err := NewProvider(newRunner(t, ts.URL), environment, o.Providers)
	if err != nil {
		t.Fatal(err)
	}
	return p, o, func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), seen...)
	}
}

func TestEveryAttemptOfACallCarriesTheSameWireKey(t *testing.T) {
	const engineKey = "run-1/m1/t0"
	p, o, seen := metaProvider(t)
	c := call(input(t, "echo", `{"message":"hi"}`))
	c.IdempotencyKey = engineKey
	for _, attempt := range []int{1, 2} {
		c.Attempt = attempt
		if _, err := p.Invoke(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	want := wireKey(key.AccountID, engineKey)
	metas := seen()
	if len(metas) != 2 || metas[0][mcpclient.IdempotencyKeyMeta] != want || metas[1][mcpclient.IdempotencyKeyMeta] != want {
		t.Fatalf("_meta = %v, want %s on both attempts", metas, want)
	}
	if leaks := o.Leaks(engineKey, want); len(leaks) != 0 {
		t.Fatalf("the key leaked into telemetry: %v", leaks)
	}
}

func TestACallWithoutAnEngineKeySendsNoMeta(t *testing.T) {
	p, _, seen := metaProvider(t)
	if _, err := p.Invoke(context.Background(), call(input(t, "echo", `{"message":"hi"}`))); err != nil {
		t.Fatal(err)
	}
	if metas := seen(); len(metas) != 1 || len(metas[0]) != 0 {
		t.Fatalf("_meta = %v, want none", metas)
	}
}

func TestTheKeyIsNotInTheErrorOrTheSpanOfAFailingCall(t *testing.T) {
	const engineKey = "run-secret/m1/t0"
	ts := httptest.NewServer(http.NotFoundHandler())
	ts.Close()
	o := obstest.New(t)
	p, err := NewProvider(newRunner(t, ts.URL), environment, o.Providers)
	if err != nil {
		t.Fatal(err)
	}
	c := call(input(t, "echo", `{"message":"hi"}`))
	c.IdempotencyKey = engineKey
	_, err = p.Invoke(context.Background(), c)
	if err == nil {
		t.Fatal("a call to a closed server succeeded")
	}
	wire := wireKey(key.AccountID, engineKey)
	if strings.Contains(err.Error(), engineKey) || strings.Contains(err.Error(), wire) {
		t.Fatalf("the error carries the key: %v", err)
	}
	if len(o.SpansNamed("execute_tool")) != 1 {
		t.Fatal("the failing call left no span")
	}
	if leaks := o.Leaks(engineKey, wire); len(leaks) != 0 {
		t.Fatalf("the key leaked into telemetry: %v", leaks)
	}
}
