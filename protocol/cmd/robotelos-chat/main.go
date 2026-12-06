// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-chat is a minimal terminal client for the RoboCoP server: it
// opens a direct conversation with the mock agent and prints what happens.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	transportName := flag.String("transport", "sse", "sse, ws or grpc")
	url := flag.String("url", "", "RoboCoP server address; default http://127.0.0.1:8787 (sse), ws://127.0.0.1:8787/v1/ws (ws), 127.0.0.1:8788 (grpc)")
	token := flag.String("token", "", "bearer token; default ROBOTELOS_TOKEN, then the token of robotelos dev up")
	agent := flag.String("agent", "mock", "agent id")
	flag.Parse()
	home, _ := os.UserHomeDir()
	tok, err := resolveToken(*token, os.Getenv, home)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	defaults := map[string]string{dial.SSE: "http://127.0.0.1:8787", dial.WebSocket: "ws://127.0.0.1:8787/v1/ws", dial.GRPC: "127.0.0.1:8788"}
	target := orDefault(*url, defaults[*transportName])
	c, err := dial.Client(ctx, dial.Options{Transport: *transportName, URL: target, Token: tok})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "robotelos-chat", Kind: "adapter"}}); err != nil {
		return err
	}
	rcp, err := c.CreateConversation(ctx, protocol.NewID("cmd"), *agent, "terminal chat")
	if err != nil {
		return err
	}
	if rcp.Disposition != protocol.Accepted {
		return fmt.Errorf("create conversation: %s %w", rcp.Disposition, rcp.Error)
	}
	sub, err := c.Subscribe(ctx, rcp.ConversationID, nil)
	if err != nil {
		return err
	}
	go func() {
		for {
			f, err := sub.Next(ctx)
			if err != nil {
				return
			}
			if line, ok := renderEvent(f.Event); ok {
				fmt.Println(line)
			}
		}
	}()
	fmt.Println("conversation", rcp.ConversationID, "- type a message, Ctrl-D to quit")
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		if in.Text() == "" {
			continue
		}
		if _, err := c.SendText(ctx, rcp.ConversationID, protocol.NewID("cmd"), in.Text()); err != nil {
			return err
		}
	}
	return in.Err()
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}
