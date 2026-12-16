// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-chat is a minimal terminal client for the RoboCoP server: it
// opens a direct conversation with the mock agent and prints what happens.
//
//	robotelos-chat [--transport sse|ws|grpc] [--url ADDR] [--agent ID]
//
// The bearer token comes from ROBOTELOS_TOKEN, then from ~/.robotelos/dev/token, which robotelos dev up writes.
// It is never an argument: a token on the command line shows up in the process list.
// It is never sent in the clear off loopback: grpc only to a loopback host, sse over http and ws over ws only to a
// loopback host, https and wss anywhere (see checkTarget).
//
// Exit status: 0 when standard input ends and for --help, 1 when the conversation fails, 2 for wrong usage (a bad
// flag, a positional argument, an unknown transport, an address the token may not go to, or no token).
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/dial"
)

// defaultURLs is the server address of each transport when --url is not given.
var defaultURLs = map[string]string{
	dial.SSE:       "http://127.0.0.1:8787",
	dial.WebSocket: "ws://127.0.0.1:8787/v1/ws",
	dial.GRPC:      "127.0.0.1:8788",
}

// dialFunc opens a started client; dial.Client is the real one.
type dialFunc func(context.Context, dial.Options) (*client.Client, error)

// env is what the command takes from its process: standard input and output, the environment, the home directory
// and the dialer (nil means dial.Client; tests replace it to prove that a refused target is never dialed).
type env struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	getenv         func(string) string
	home           string
	dial           dialFunc
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	home, _ := os.UserHomeDir()
	code := run(ctx, os.Args[1:], env{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, getenv: os.Getenv, home: home})
	stop()
	os.Exit(code)
}

// run is main with its context, arguments and process injected; it returns the exit status.
func run(ctx context.Context, args []string, e env) int {
	return clikit.Run(ctx, newCommand(e), args, e.stdout, e.stderr)
}

// newCommand builds the robotelos-chat command.
func newCommand(e env) *cobra.Command {
	cmd := clikit.New("robotelos-chat [--transport sse|ws|grpc] [--url ADDR] [--agent ID]", "Chat with an agent of a RoboCoP server from the terminal")
	cmd.Long = `Open a direct conversation with an agent of a RoboCoP server, send every line of standard input as a
message and print the agent's messages and approval requests. Ctrl-D ends the chat.

The bearer token comes from the environment variable ROBOTELOS_TOKEN, then from ~/.robotelos/dev/token, which
robotelos dev up writes for the local stack. It is never an argument: a token on the command line shows up in the
process list.

The token never travels in the clear to another machine. gRPC has no TLS here, so --transport grpc works only with
a loopback host. sse needs an https URL and ws a wss URL unless the host is loopback. Loopback means an IP address
in 127.0.0.0/8 or ::1 or the name localhost; no other name is resolved to decide. Any other address is refused
before the token is read or a connection is opened, and so is a URL with user information.`
	cmd.Example = "  export ROBOTELOS_TOKEN=...\n  robotelos-chat --transport ws --url ws://127.0.0.1:8787/v1/ws"
	clikit.SetVersion(cmd, version.Get().String("robotelos-chat"))
	transportName := cmd.Flags().String("transport", dial.SSE, "sse, ws or grpc")
	url := cmd.Flags().String("url", "", "server address; default http://127.0.0.1:8787 (sse), ws://127.0.0.1:8787/v1/ws (ws), 127.0.0.1:8788 (grpc)")
	agent := cmd.Flags().String("agent", "mock", "agent id")
	cmd.Args = clikit.NoArgs
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		target, ok := targetURL(*transportName, *url)
		if !ok {
			return clikit.Usagef("unknown transport %q: use sse, ws or grpc", *transportName)
		}
		if err := checkTarget(*transportName, target); err != nil {
			return clikit.Usage(err)
		}
		tok, err := resolveToken(e.getenv, e.home)
		if err != nil {
			return clikit.Usage(err)
		}
		dialer := e.dial
		if dialer == nil {
			dialer = dial.Client
		}
		return chat(c.Context(), dialer, dial.Options{Transport: *transportName, URL: target, Token: tok}, *agent, e.stdin, c.OutOrStdout())
	}
	return cmd
}

// targetURL returns url, or the default address of the transport when url is empty. It returns false for an
// unknown transport.
func targetURL(transportName, url string) (string, bool) {
	d, ok := defaultURLs[transportName]
	if !ok {
		return "", false
	}
	if url == "" {
		return d, true
	}
	return url, true
}

// chat opens the conversation, prints its events to stdout and sends every non-empty line of stdin until stdin ends.
func chat(ctx context.Context, dialer dialFunc, o dial.Options, agent string, stdin io.Reader, stdout io.Writer) error {
	out := &lockedWriter{w: stdout}
	c, err := dialer(ctx, o)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "robotelos-chat", Kind: "adapter"}}); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	rcp, err := c.CreateConversation(ctx, protocol.NewID("cmd"), agent, "terminal chat")
	if err != nil {
		return fmt.Errorf("create conversation: %w", err)
	}
	if rcp.Disposition != protocol.Accepted {
		return fmt.Errorf("create conversation: %s %w", rcp.Disposition, rcp.Error)
	}
	sub, err := c.Subscribe(ctx, rcp.ConversationID, nil)
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	printCtx, stopPrinting := context.WithCancel(ctx)
	printed := make(chan struct{})
	go func() {
		defer close(printed)
		for {
			f, err := sub.Next(printCtx)
			if err != nil {
				return
			}
			if line, ok := renderEvent(f.Event); ok {
				_, _ = fmt.Fprintln(out, line)
			}
		}
	}()
	defer func() { stopPrinting(); <-printed }()
	_, _ = fmt.Fprintln(out, "conversation", rcp.ConversationID, "- type a message, Ctrl-D to quit")
	in := bufio.NewScanner(stdin)
	for in.Scan() {
		if in.Text() == "" {
			continue
		}
		if _, err := c.SendText(ctx, rcp.ConversationID, protocol.NewID("cmd"), in.Text()); err != nil {
			return fmt.Errorf("send: %w", err)
		}
	}
	if err := in.Err(); err != nil {
		return fmt.Errorf("read standard input: %w", err)
	}
	return nil
}

// lockedWriter serializes the writes of the event printer and the input loop.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
