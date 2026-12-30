// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package protocoltest is the Test SDK: it gives a test a running in-memory
// server and connected clients in one call, so you can test an app, a bot or an
// agent against the real protocol without a database or a network.
//
//	func TestMyBot(t *testing.T) {
//		env := protocoltest.Start(t, protocoltest.WithAgent("bot", myAgent))
//		user := env.Connect(protocoltest.NewPrincipal("user-1", "acct-1"))
//		conv, _ := user.Start(env.Context(), "bot", "test")
//		reply, _ := conv.Ask(env.Context(), "hello")
//		...
//	}
//
// Everything is closed when the test ends. The default agent "mock" echoes and
// asks for approval on "run <command>"; see mockagent.
package protocoltest

import (
	"context"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/faulttest"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
)

// Env is a running server for one test.
type Env struct {
	t      testing.TB
	srv    *server.Server
	ctx    context.Context
	faults *faulttest.Store
}

// Option configures Start.
type Option func(*server.Config)

// WithAgent registers an agent under an id (in addition to "mock").
func WithAgent(id string, a server.Agent) Option {
	return func(c *server.Config) {
		c.Agents = append(c.Agents, server.AgentSpec{ID: id, Version: "1", Display: id, Agent: a})
	}
}

// WithFaults wraps the store so the test can break it: Env.Faults returns the
// handle (faulttest.Store). Use it to check that an application behaves when a
// commit is applied but not acknowledged, or the store refuses a command:
//
//	env := protocoltest.Start(t, protocoltest.WithFaults())
//	env.Faults().Arm(faulttest.Fault{Op: "update", Mode: faulttest.After})
//
// The friendly client retries with the same command id, so the application sees
// one message, not two.
func WithFaults() Option {
	return func(c *server.Config) {
		inner := c.Store
		if inner == nil {
			inner = memstore.New()
		}
		c.Store = faulttest.New(inner)
	}
}

// WithConfig changes the server configuration directly, for limits, a store,
// a clock or timeouts.
func WithConfig(f func(*server.Config)) Option { return f }

// Start runs a server with the "mock" agent and any options.
func Start(tb testing.TB, opts ...Option) *Env {
	tb.Helper()
	cfg := server.Config{Agents: []server.AgentSpec{
		{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}},
	}}
	for _, o := range opts {
		o(&cfg)
	}
	srv, err := server.New(cfg)
	if err != nil {
		tb.Fatalf("protocoltest: %v", err)
	}
	tb.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	tb.Cleanup(cancel)
	env := &Env{t: tb, srv: srv, ctx: ctx}
	env.faults, _ = cfg.Store.(*faulttest.Store)
	return env
}

// Faults is the handle for breaking the store, or nil unless Start was given
// WithFaults.
func (e *Env) Faults() *faulttest.Store { return e.faults }

// Context is a context that ends 30 seconds after Start, or when the test ends.
func (e *Env) Context() context.Context { return e.ctx }

// Server is the running server, for tests that need a custom transport.
func (e *Env) Server() *server.Server { return e.srv }

// Connect connects a new client as the given principal. Principals with the
// same Account share an account; different accounts are isolated from each other.
func (e *Env) Connect(p server.Principal) *robotelos.Client {
	e.t.Helper()
	a, b := transport.Pipe()
	go func() { _ = e.srv.Serve(context.Background(), b, p) }()
	c, err := robotelos.FromConn(e.ctx, a, "protocoltest")
	if err != nil {
		e.t.Fatalf("protocoltest: connect %s: %v", p.ID, err)
	}
	e.t.Cleanup(func() { _ = c.Close() })
	return c
}

// NewPrincipal makes a principal. id is the participant id (it becomes the
// sender of its events), account the tenant it belongs to. It signed in directly.
func NewPrincipal(id, account string) server.Principal {
	return server.Principal{ID: id, Account: account, Display: id, Via: server.ViaDirect}
}

// Reply is an agent that answers each message with the next of the given
// texts (the last one repeats), for tests that need known answers.
func Reply(texts ...string) server.Agent {
	if len(texts) == 0 {
		texts = []string{""}
	}
	i := 0
	return server.TextAgent(func(context.Context, string) (string, error) {
		t := texts[min(i, len(texts)-1)]
		i++
		return t, nil
	})
}
