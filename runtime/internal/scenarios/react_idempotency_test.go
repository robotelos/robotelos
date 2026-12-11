//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// A tool call carries the idempotency key of its ledger row to the MCP server, in _meta, as the hash of the
// account and the row's key. No server honours it yet; this pins only that it arrives and what it is.
func TestAToolCallCarriesTheHashOfItsLedgerKeyInMeta(t *testing.T) {
	w := newWorld(t)
	server := mcpmock.NewServer()
	var mu sync.Mutex
	var metas []map[string]any
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && params.Name == "echo" {
				mu.Lock()
				metas = append(metas, params.GetMeta())
				mu.Unlock()
			}
			return next(ctx, method, req)
		}
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	calls := func(tool string) int {
		if tool != "echo" {
			return 0
		}
		mu.Lock()
		defer mu.Unlock()
		return len(metas)
	}
	mock := w.mcpMockServing(mux, calls)
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	const answer = "The tool said: pong-42."
	w.start(w.reactEngine("engine-1", engine.Hooks{}, echoThenAnswer(answer), mock.withTools))

	runID, _ := w.submitReact("Echo pong-42.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := mock.calls("echo"); n != 1 {
		t.Fatalf("echo was called %d times, want once", n)
	}
	ledgerKey := w.str(`SELECT idempotency_key FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey)
	if ledgerKey == "" {
		t.Fatal("the tool call has no idempotency key in the ledger")
	}
	want := rederivedWireKey(alice.Account, ledgerKey)
	mu.Lock()
	defer mu.Unlock()
	if got := metas[0][mcpclient.IdempotencyKeyMeta]; got != want {
		t.Fatalf("_meta key = %v, want %s, the hash of the ledger key %q", got, want, ledgerKey)
	}
	checkEngine(t, w.admin)
}

// rederivedWireKey re-derives the wire key from its documented framing (package mcptools, wireKey) without
// importing it: SHA-256 over "v1", the account and the ledger key, each with an 8-byte big-endian length prefix.
func rederivedWireKey(account, ledgerKey string) string {
	h := sha256.New()
	for _, part := range []string{"v1", account, ledgerKey} {
		h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(part))))
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}
