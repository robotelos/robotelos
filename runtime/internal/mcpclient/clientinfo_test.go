// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// clientInfoServer is the MCP mock that also records the clientInfo name of every initialize.
func clientInfoServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var names []string
	inner := mcpmock.Handler()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		var msg struct {
			Method string `json:"method"`
			Params struct {
				ClientInfo struct {
					Name string `json:"name"`
				} `json:"clientInfo"`
			} `json:"params"`
		}
		if json.Unmarshal(body, &msg) == nil && msg.Method == "initialize" {
			mu.Lock()
			names = append(names, msg.Params.ClientInfo.Name)
			mu.Unlock()
		}
		inner.ServeHTTP(rw, req)
	}))
	t.Cleanup(server.Close)
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), names...)
	}
}

// A client built by New names itself the control plane; WithName gives another caller its own name, and an empty
// name keeps the one it had. The copy does not change the client it came from.
func TestTheClientInfoNameIsTheControlPlaneUnlessTheCallerNamesItself(t *testing.T) {
	server, names := clientInfoServer(t)
	target := Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}
	base := New(local(t), fast())
	for _, c := range []*Client{base, base.WithName("robotelos-engine"), base.WithName("")} {
		if _, err := c.CallTool(context.Background(), target, "echo", map[string]any{"message": "hi"}); err != nil {
			t.Fatal(err)
		}
	}
	got := names()
	want := []string{"robotelos-control-plane", "robotelos-engine", "robotelos-control-plane"}
	if len(got) != len(want) {
		t.Fatalf("initialize names = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("initialize %d named the client %q, want %q", i, got[i], want[i])
		}
	}
}
