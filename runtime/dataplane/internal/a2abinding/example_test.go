// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
)

type oneAgent struct{}

func (oneAgent) PublicAgent(_ context.Context, account, name string) (a2abinding.Agent, error) {
	if account != "acct-a" || name != "summarizer" {
		return a2abinding.Agent{}, a2abinding.ErrAgentNotFound
	}
	return a2abinding.Agent{Name: name, Version: "1", Description: "Summarizes text."}, nil
}

// The gateway mounts the binding in front of its other routes, the way it mounts the inspection
// route: one Middleware in serve.Config.Middleware, nothing else changes.
func ExampleBinding_Middleware() {
	authn := auth.Static(map[string]server.Principal{"tok": {ID: "alice", Account: "acct-a"}})
	b, err := a2abinding.New(a2abinding.Config{
		Directory:    oneAgent{},
		Authenticate: auth.HTTP(authn),
		PublicURL:    "https://gw.example.test",
	})
	if err != nil {
		panic(err)
	}
	h := b.Middleware()(http.NotFoundHandler()) // Middleware has the type of serve.Config.Middleware

	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/a2a/v1/agents/summarizer/.well-known/agent-card.json", http.NoBody)
	r.Header.Set("Authorization", "Bearer tok")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	fmt.Println(w.Code, w.Header().Get("Content-Type"))
	// Output: 200 application/json
}
