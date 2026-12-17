// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// callAnswer is what the fake server does with a tools/call: write a status and a body, or cut the connection.
type callAnswer struct {
	status int    // HTTP status of the answer; 0 cuts the connection after the request was read
	body   string // the JSON-RPC body, with %s for the id of the request; empty writes no body
	// getStatus is the status of the standalone GET; 0 answers 405 as a server without a stream does.
	getStatus int
}

// answering is a server that connects normally and answers every tools/call as the case says. It writes the
// messages itself, so it can send answers a server written with the SDK would not.
func answering(t *testing.T, a callAnswer) Target {
	t.Helper()
	gets := make(chan struct{}, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			select {
			case gets <- struct{}{}:
			default:
			}
			if a.getStatus != 0 {
				w.WriteHeader(a.getStatus)
				return
			}
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if msg.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		switch msg.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%q,"capabilities":{"tools":{}},"serverInfo":{"name":"fake","version":"1"}}}`,
				msg.ID, msg.Params.ProtocolVersion)
			return
		case "tools/call":
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"method not found"}}`, msg.ID)
			return
		}
		if a.getStatus != 0 {
			// The standalone GET is answered before the call fails, so a status kept from it would be at hand.
			select {
			case <-gets:
			case <-time.After(2 * time.Second):
				t.Error("the client sent no standalone GET before the call")
			}
		}
		if a.status == 0 {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
			return
		}
		if a.body != "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(a.status)
		if a.body != "" {
			_, _ = fmt.Fprintf(w, a.body, msg.ID)
		}
	}))
	t.Cleanup(server.Close)
	return Target{URL: server.URL, Transport: TransportStreamableHTTP}
}

func rpcError(code int) string {
	return `{"jsonrpc":"2.0","id":%s,"error":{"code":` + strconv.Itoa(code) + `,"message":"no"}}`
}

func TestTheErrorOfACallSaysWhetherTheServerAnsweredThatTheToolDidNotRun(t *testing.T) {
	cases := []struct {
		name   string
		answer callAnswer
		want   error
	}{
		{"401 on the call", callAnswer{status: http.StatusUnauthorized}, ErrUnauthorized},
		{"403 on the call", callAnswer{status: http.StatusForbidden}, ErrUnauthorized},
		{"parse error", callAnswer{status: http.StatusOK, body: rpcError(-32700)}, ErrRefused},
		{"invalid request", callAnswer{status: http.StatusOK, body: rpcError(-32600)}, ErrRefused},
		{"method not found", callAnswer{status: http.StatusOK, body: rpcError(-32601)}, ErrRefused},
		{"invalid params", callAnswer{status: http.StatusOK, body: rpcError(-32602)}, ErrRefused},
		{"unknown tool as a JSON-RPC answer", callAnswer{status: http.StatusOK, body: rpcError(-32602)}, ErrRefused},
		{"unknown tool as HTTP 400", callAnswer{status: http.StatusBadRequest, body: rpcError(-32602)}, ErrRefused},
		{"method not found as HTTP 404", callAnswer{status: http.StatusNotFound, body: rpcError(-32601)}, ErrRefused},
		{"internal error", callAnswer{status: http.StatusOK, body: rpcError(-32603)}, ErrOutcomeUnknown},
		{"a code of the server", callAnswer{status: http.StatusOK, body: rpcError(-32001)}, ErrOutcomeUnknown},
		{"internal error as HTTP 500", callAnswer{status: http.StatusInternalServerError, body: rpcError(-32603)}, ErrOutcomeUnknown},
		{"HTTP 500 without a body", callAnswer{status: http.StatusInternalServerError}, ErrOutcomeUnknown},
		{"HTTP 400 without a body", callAnswer{status: http.StatusBadRequest}, ErrOutcomeUnknown},
		{"connection cut after the request", callAnswer{}, ErrOutcomeUnknown},
		{"a 4xx on the GET, then a cut call", callAnswer{getStatus: http.StatusForbidden}, ErrOutcomeUnknown},
		{"a 401 on the GET, then a cut call", callAnswer{getStatus: http.StatusUnauthorized}, ErrOutcomeUnknown},
	}
	all := []error{ErrUnauthorized, ErrRefused, ErrOutcomeUnknown, ErrUnreachable, ErrTimeout, ErrResponseTooLarge}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := answering(t, tc.answer)
			target.Headers = map[string]string{"Authorization": "Bearer s3cret-token"}
			_, err := New(local(t), fast()).CallToolKeyed(context.Background(), target, "book", map[string]any{"party": 2}, "key-4711")
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			for _, other := range all {
				if !errors.Is(other, tc.want) && errors.Is(err, other) {
					t.Errorf("err = %v is also %v", err, other)
				}
			}
			if strings.Contains(err.Error(), "s3cret-token") || strings.Contains(err.Error(), "key-4711") {
				t.Errorf("err = %v shows the token or the idempotency key", err)
			}
		})
	}
}

// Listing the tools and the health check keep their classification: a failure after the connect is a refusal.
func TestDiscoveryKeepsCallingAFailureAfterTheConnectARefusal(t *testing.T) {
	target := rawResult(t, `{}`)
	_, err := New(local(t), fast()).CheckHealth(context.Background(), target)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("a ping the server does not know = %v, want ErrRefused", err)
	}
}
