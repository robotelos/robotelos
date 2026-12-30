// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/evalkit/e2e"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

// Work belongs to the person who asked for it, in all of their conversations: each run speaks as another person of People, so that
// no run sees what another one left open.
func TestEveryRunSpeaksAsAnotherPersonOfThePeople(t *testing.T) {
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	var mu sync.Mutex
	var seen []string
	auth := func(r *http.Request) (server.Principal, bool) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		seen = append(seen, tok)
		mu.Unlock()
		return server.Principal{ID: "par_" + tok, Account: "acct_e2e", Display: tok, Via: server.ViaDirect}, true
	}
	ts := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(ts.Close)
	tg := e2e.Target{
		Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: "tok", Agent: "mock",
		People: []string{"p1", "p2", "p3", "p4"},
	}
	o := fast
	o.K = 2
	ok := evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}
	r := e2e.Run(t.Context(), tg, []evals.Spec{spec("a", "hello", ok), spec("b", "hi", ok)}, o)
	if r.Metrics.Runs != 4 || r.Metrics.Passed != 4 {
		t.Fatalf("%+v", r.Metrics)
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(seen)
	if got := slices.Compact(slices.Clone(seen)); !slices.Equal(got, []string{"p1", "p2", "p3", "p4"}) {
		t.Fatalf("the runs spoke as %v, want each of the four people and never the token", got)
	}
}
