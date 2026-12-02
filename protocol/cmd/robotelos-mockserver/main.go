// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-mockserver is a Robotelos protocol server with the echoing mock agent, in memory,
// over WebSocket at /v1/ws. It is a test double: the target of the first local end to end runs
// (docs/architecture/voice-livekit-integration.md), where nothing but the channel is under test.
// It is not the product's server: it keeps nothing, has one fixed principal and answers
// "You said: ...".
//
//	robotelos-mockserver --listen 127.0.0.1:8788 [--delay 2s]
//
// With --delay every reply comes that much late.
//
// The token every client presents is read from ROBOTELOS_MOCK_TOKEN and is never an argument.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("robotelos-mockserver", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "127.0.0.1:8788", "address to listen on")
	delay := fs.Duration("delay", 0, "how late every reply comes, for example 2s; not negative")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *delay < 0 {
		_, _ = fmt.Fprintln(stderr, "robotelos-mockserver: --delay cannot be negative")
		return 2
	}
	token := os.Getenv("ROBOTELOS_MOCK_TOKEN")
	if token == "" {
		_, _ = fmt.Fprintln(stderr, "robotelos-mockserver: the environment variable ROBOTELOS_MOCK_TOKEN holds no token")
		return 2
	}
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{Delay: *delay}}},
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "robotelos-mockserver: %v\n", err)
		return 1
	}
	defer srv.Close()
	auth := func(r *http.Request) (server.Principal, bool) {
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != token {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/ws", websocket.Handler(srv, auth))
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", *listen)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "robotelos-mockserver: %v\n", err)
		return 1
	}
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdown)
	}()
	_, _ = fmt.Fprintf(stdout, "robotelos-mockserver listening on %s\n", ln.Addr())
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		_, _ = fmt.Fprintf(stderr, "robotelos-mockserver: %v\n", err)
		return 1
	}
	return 0
}
