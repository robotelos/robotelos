// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// olderServer hides the feature heard_spoke_before_end in the initialize answer, as a server before it would,
// and keeps the mark_heard commands the client sends.
type olderServer struct {
	transport.Conn
	hide bool
	mu   sync.Mutex
	sent [][]byte
}

func (c *olderServer) Recv(ctx context.Context) ([]byte, error) {
	b, err := c.Conn.Recv(ctx)
	if c.hide {
		b = bytes.ReplaceAll(b, []byte(`,"`+protocol.FeatureHeardSpokeBeforeEnd+`"`), nil)
		b = bytes.ReplaceAll(b, []byte(`"`+protocol.FeatureHeardSpokeBeforeEnd+`"`), nil)
	}
	return b, err
}

func (c *olderServer) Send(ctx context.Context, msg []byte) error {
	if bytes.Contains(msg, []byte(protocol.CmdMarkHeard)) {
		c.mu.Lock()
		c.sent = append(c.sent, bytes.Clone(msg))
		c.mu.Unlock()
	}
	return c.Conn.Send(ctx, msg)
}

func markOnce(t *testing.T, hide bool) (*robotelos.Client, []byte) {
	t.Helper()
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	conn := &olderServer{Conn: a, hide: hide}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := robotelos.FromConn(ctx, conn, "spoke")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx, "mock", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := conv.Ask(ctx, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if conv.HasServerFeature(protocol.FeatureHeardSpokeBeforeEnd) != c.HasServerFeature(protocol.FeatureHeardSpokeBeforeEnd) {
		t.Error("the conversation and its client disagree on the server's features")
	}
	h := protocol.HeardContent{PlayedMs: 5, TotalMs: 10, SpokeBeforeEnd: protocol.SpokeNo}
	if err := conv.MarkHeard(ctx, reply.EventID, h); err != nil {
		t.Fatalf("MarkHeard: %v", err)
	}
	conn.mu.Lock()
	defer conn.mu.Unlock()
	if len(conn.sent) != 1 {
		t.Fatalf("sent %d mark_heard commands, want 1", len(conn.sent))
	}
	return c, conn.sent[0]
}

func sentSpoke(t *testing.T, msg []byte) (string, bool) {
	t.Helper()
	for _, v := range []string{protocol.SpokeYes, protocol.SpokeNo, protocol.SpokeUnknown} {
		if bytes.Contains(msg, []byte(`"spoke_before_end":"`+v+`"`)) {
			return v, true
		}
	}
	return "", bytes.Contains(msg, []byte("spoke_before_end"))
}

// A server that advertised the feature gets spoke_before_end; the client reports the feature of its connection.
func TestMarkHeardSendsSpokeBeforeEndToAServerThatTakesIt(t *testing.T) {
	c, msg := markOnce(t, false)
	if !c.HasServerFeature(protocol.FeatureHeardSpokeBeforeEnd) {
		t.Error("the client does not report the server's feature")
	}
	if v, ok := sentSpoke(t, msg); !ok || v != protocol.SpokeNo {
		t.Fatalf("sent %s, want spoke_before_end no", msg)
	}
}

// A server that did not advertise it gets the old shape, which it accepts.
func TestMarkHeardSendsTheOldShapeToAServerWithoutTheFeature(t *testing.T) {
	c, msg := markOnce(t, true)
	if c.HasServerFeature(protocol.FeatureHeardSpokeBeforeEnd) {
		t.Error("the client reports a feature the server did not advertise")
	}
	if _, ok := sentSpoke(t, msg); ok {
		t.Fatalf("sent %s, want no spoke_before_end", msg)
	}
}
