// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

func connectWith(t *testing.T, opts ...robotelos.ConnOption) *robotelos.Client {
	t.Helper()
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	c, err := robotelos.FromConn(t.Context(), a, "caps", opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func widgetOf(t *testing.T, c *robotelos.Client) (messages int, fallback string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conv, err := c.Start(ctx, "mock", "Widget")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(ctx, "pick tea,coffee"); err != nil {
		t.Fatal(err)
	}
	for len(conv.Projection().Surfaces) == 0 {
		if _, err := conv.Subscription().Next(ctx); err != nil {
			t.Fatalf("waiting for the surface: %v", err)
		}
	}
	s := conv.Projection().Surfaces[0]
	return len(s.Messages), s.Fallback
}

func TestAClientReportsWhetherItCanRenderWidgetsAndIsSentAccordingly(t *testing.T) {
	canNot := connectWith(t, robotelos.WithCapabilities(protocol.ClientCapabilities{UI: &protocol.UICapabilities{}}))
	if n, fb := widgetOf(t, canNot); n != 0 || !strings.Contains(fb, "tea") {
		t.Errorf("a client that cannot render: %d messages, fallback %q", n, fb)
	}
	can := connectWith(t, robotelos.WithCapabilities(protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{protocol.A2UI10}}}))
	if n, _ := widgetOf(t, can); n == 0 {
		t.Error("a client that can render was sent no widget")
	}
	silent := connectWith(t)
	if n, _ := widgetOf(t, silent); n == 0 {
		t.Error("a client that reported nothing was sent no widget")
	}
}

// What a client reported holds after the connection was lost and made again: a client on a flaky
// network must not start to receive widgets it cannot show.
func TestTheCapabilitiesAreReportedAgainAfterAReconnect(t *testing.T) {
	l := listenTwo(t)
	cut := newCutter(t, strings.TrimPrefix(strings.Split(l.WebSocketURL, "/v1")[0], "ws://"))
	o := wsOptions(cut)
	o.Capabilities = &protocol.ClientCapabilities{UI: &protocol.UICapabilities{}}
	c, err := robotelos.Connect(ctx(t), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	cut.cut() // the first connection is lost; the next call connects again
	conv, err := c.Start(ctx(t), "mock", "After the cut")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(ctx(t), "pick tea,coffee"); err != nil {
		t.Fatal(err)
	}
	for len(conv.Projection().Surfaces) == 0 {
		if _, err := conv.Subscription().Next(ctx(t)); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(conv.Projection().Surfaces[0].Messages); n != 0 {
		t.Errorf("after the reconnect the client was sent a widget (%d messages) although it reported that it cannot render", n)
	}
	_ = dial.WebSocket
}
