// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"time"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

// ServerInfo tells the UI where the embedded server listens and which demo
// users exist.
type ServerInfo struct {
	Mode         string     `json:"mode"` // "live" (the local stack of robotelos dev up) or "embedded"
	Error        string     `json:"error"`
	WebSocketURL string     `json:"webSocketUrl"`
	GRPCAddr     string     `json:"grpcAddr"`
	SSEURL       string     `json:"sseUrl"`
	Users        []DemoUser `json:"users"`
}

// DemoUser is a static demo identity of the embedded server.
type DemoUser struct {
	Name  string `json:"name"`
	Token string `json:"token"`
}

type embeddedServer struct {
	srv *server.Server
	l   *serve.Listener
	// info is what the UI needs to connect.
	info ServerInfo
}

// startEmbedded runs a Robotelos protocol server with a mock agent on free local
// ports, using the server SDK. The demo tokens are public in the source and
// only for development.
func startEmbedded(delay time.Duration) (*embeddedServer, error) {
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{
		{ID: "mock", Version: "1", Display: "Mock agent", Agent: mockagent.Agent{Delay: delay}},
		{ID: "flaky", Version: "1", Display: "Flaky agent", Agent: mockagent.Agent{Delay: delay, FailOn: "boom"}},
	}})
	if err != nil {
		return nil, err
	}
	l, err := serve.Start(srv, serve.Config{
		HTTPAddr: bind() + ":0", GRPCAddr: bind() + ":0",
		Tokens: map[string]server.Principal{
			"demo-alice": {ID: "par_alice", Account: "acct_alice", Display: "Alice"},
			"demo-bob":   {ID: "par_bob", Account: "acct_bob", Display: "Bob"},
		},
	})
	if err != nil {
		srv.Close()
		return nil, err
	}
	return &embeddedServer{srv: srv, l: l, info: ServerInfo{
		Mode: "embedded", WebSocketURL: l.WebSocketURL, SSEURL: l.SSEURL, GRPCAddr: l.GRPCAddr,
		Users: []DemoUser{{"Alice", "demo-alice"}, {"Bob", "demo-bob"}},
	}}, nil
}

func (e *embeddedServer) close() {
	_ = e.l.Close()
	e.srv.Close()
}

// bind is the address the embedded server listens on: loopback unless CONSOLE_BIND says
// otherwise. A voice gateway in a container cannot reach loopback of the host.
func bind() string {
	if v := os.Getenv("CONSOLE_BIND"); v != "" {
		return v
	}
	return "127.0.0.1"
}
