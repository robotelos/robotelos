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
//
// Exit status: 0 after a clean shutdown and for --help, 1 when the server cannot start or serve, 2 for wrong usage
// (a bad flag, a positional argument, a negative --delay, or no ROBOTELOS_MOCK_TOKEN).
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/protocol/answeringagent"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is main with its context, arguments and streams injected; it returns the exit status. Cancelling ctx shuts
// the server down.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return clikit.Run(ctx, newCommand(), args, stdout, stderr)
}

// newCommand builds the robotelos-mockserver command.
func newCommand() *cobra.Command {
	cmd := clikit.New("robotelos-mockserver [--listen ADDR] [--delay DURATION]", "Serve the echoing mock agent over WebSocket, in memory")
	cmd.Long = `Serve a Robotelos protocol server with the echoing mock agent, in memory, over WebSocket at /v1/ws.

It is a test double for local end to end runs: it keeps nothing, has one fixed principal and answers
"You said: ...". Every client presents the token held by the environment variable ROBOTELOS_MOCK_TOKEN.`
	cmd.Example = "  ROBOTELOS_MOCK_TOKEN=... robotelos-mockserver --listen 127.0.0.1:8788 --delay 2s"
	listen := cmd.Flags().String("listen", "127.0.0.1:8788", "address to listen on")
	delay := cmd.Flags().Duration("delay", 0, "how late every reply comes, for example 2s; not negative")
	cmd.Args = clikit.NoArgs
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		if *delay < 0 {
			return clikit.Usagef("--delay cannot be negative")
		}
		token := os.Getenv("ROBOTELOS_MOCK_TOKEN")
		if token == "" {
			return clikit.Usagef("the environment variable ROBOTELOS_MOCK_TOKEN holds no token")
		}
		return serve(c.Context(), *listen, *delay, token, c.OutOrStdout())
	}
	return cmd
}

// serve listens on listen and serves until ctx ends. It writes the "listening on" line to stdout once it listens.
func serve(ctx context.Context, listen string, delay time.Duration, token string, stdout io.Writer) error {
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: answeringagent.Agent{Agent: mockagent.Agent{Delay: delay}}}},
	})
	if err != nil {
		return fmt.Errorf("create the server: %w", err)
	}
	defer srv.Close()
	auth := func(r *http.Request) (server.Principal, bool) {
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != token {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E", Via: server.ViaDirect}, true
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/ws", websocket.Handler(srv, auth))
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	stopped := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
		case <-stopped:
		}
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdown)
	}()
	defer func() { close(stopped); <-shutdownDone }()
	_, _ = fmt.Fprintf(stdout, "robotelos-mockserver listening on %s\n", ln.Addr())
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
