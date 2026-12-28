//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func connectAs(t *testing.T, g *Gateway, token string) (*client.Client, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	conn, err := websocket.Dial(ctx, g.WebSocketURL, token)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	c := client.New(conn)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		return nil, fmt.Errorf("initialize: %w", err)
	}
	return c, nil
}

func codeOf(err error) string {
	var pe *protocol.Error
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// The limits configured for the gateway reach the server: over a real WebSocket on PostgreSQL the
// connection over the limit is answered with limit_exceeded, a flood of commands with rate_limited
// and the wait, and another principal is not touched by either.
func TestGatewayEnforcesTheLimitsPerPrincipal(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.MaxConnectionsPerPrincipal = 2
	cfg.CommandRate, cfg.CommandBurst = 5, 3
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })

	alice, err := connectAs(t, g, "alice-secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connectAs(t, g, "alice-secret-token"); err != nil {
		t.Fatal(err)
	}
	_, err = connectAs(t, g, "alice-secret-token")
	var refused *protocol.Error
	if !errors.As(err, &refused) || refused.Code != protocol.CodeLimitExceeded || refused.Message == "" {
		t.Fatalf("the third connection of one principal: %v, want limit_exceeded with a message", err)
	}
	bob, err := connectAs(t, g, "bob-secret-token")
	if err != nil {
		t.Fatalf("another principal must not be affected: %v", err)
	}

	c := context.Background()
	accepted, limited := 0, 0
	for i := range 20 { // a burst of 3 and 5 per second: a quick flood is mostly refused
		_, err := alice.CreateConversation(c, fmt.Sprintf("f%d", i), "mock", "flood")
		switch codeOf(err) {
		case "":
			if err != nil {
				t.Fatal(err)
			}
			accepted++
		case protocol.CodeRateLimited:
			limited++
		default:
			t.Fatalf("flood %d: %v", i, err)
		}
	}
	if limited == 0 || accepted < 3 || accepted > 8 {
		t.Fatalf("the flood: %d accepted, %d refused; want the burst of 3 plus what 5 per second allows, and the rest refused", accepted, limited)
	}
	if _, err := bob.CreateConversation(c, "b1", "mock", "calm"); err != nil {
		t.Fatalf("the other principal was refused during the flood: %v", err)
	}
}
