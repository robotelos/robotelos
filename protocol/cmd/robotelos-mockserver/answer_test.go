// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
)

// The mock server serves the answering agent: a typed option of a long choice is acknowledged over WebSocket.
func TestTheMockServerServesTheAnsweringAgent(t *testing.T) {
	addr, stop := start(t, map[string]string{"ROBOTELOS_MOCK_TOKEN": "mock-token"}, "--listen", "127.0.0.1:0")
	defer stop()
	ctx := t.Context()
	c, err := robotelos.Connect(ctx, robotelos.Options{Transport: dial.WebSocket, URL: "ws://" + addr + "/v1/ws", Token: "mock-token", ClientName: "t"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	conv, err := c.Start(ctx, "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	if reply, err := conv.Ask(ctx, "longpick tea,coffee"); err != nil || reply.Text != mockagent.LongQuestion {
		t.Fatalf("longpick: %q %v", reply.Text, err)
	}
	if reply, err := conv.Ask(ctx, "tea"); err != nil || !strings.Contains(reply.Text, "You chose: tea") {
		t.Fatalf("tea: %q %v", reply.Text, err)
	}
}
