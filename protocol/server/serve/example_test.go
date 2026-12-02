// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve_test

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

// A complete server in a few lines: one agent written as a function, listening
// on HTTP (SSE and WebSocket) and gRPC, with one bearer token. A client needs
// only the base URL and the token.
func Example() {
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{
		ID: "shout", Version: "1", Display: "Shouter",
		Agent: server.TextAgent(func(_ context.Context, text string) (string, error) {
			return strings.ToUpper(text), nil
		}),
	}}})
	if err != nil {
		panic(err)
	}
	defer srv.Close()

	l, err := serve.Start(srv, serve.Config{
		HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0", // ":0" picks a free port
		Tokens: map[string]server.Principal{
			"demo-token": {ID: "par_alice", Account: "acct_alice", Display: "Alice"},
		},
	})
	if err != nil {
		panic(err)
	}
	defer func() { _ = l.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := robotelos.Connect(ctx, robotelos.Options{URL: l.SSEURL, Token: "demo-token"})
	if err != nil {
		panic(err)
	}
	defer func() { _ = c.Close() }()
	conv, _ := c.Start(ctx, "shout", "demo")
	reply, _ := conv.Ask(ctx, "hello")
	fmt.Println(reply.Text)
	// Output: HELLO
}
