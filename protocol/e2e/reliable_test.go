// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// lossyConn forwards the first command it sees to the server, then drops the
// response and kills the connection: the server committed, the client never
// finds out. This is the case retries must get right.
type lossyConn struct {
	transport.Conn
	mu       sync.Mutex
	armed    bool
	loseNext bool
}

func (l *lossyConn) Send(ctx context.Context, msg []byte) error {
	var env protocol.Envelope
	if json.Unmarshal(msg, &env) == nil && env.Op == protocol.OpCommand {
		l.mu.Lock()
		if l.armed {
			l.armed, l.loseNext = false, true
		}
		l.mu.Unlock()
	}
	return l.Conn.Send(ctx, msg)
}

func (l *lossyConn) Recv(ctx context.Context) ([]byte, error) {
	m, err := l.Conn.Recv(ctx)
	if err != nil {
		return nil, err
	}
	var env protocol.Envelope
	if json.Unmarshal(m, &env) == nil && env.Kind() == "response" {
		l.mu.Lock()
		lose := l.loseNext
		l.loseNext = false
		l.mu.Unlock()
		if lose {
			_ = l.Close()
			return nil, transport.ErrClosed
		}
	}
	return m, nil
}

func newTestServer(tb testing.TB) *server.Server {
	tb.Helper()
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{Delay: time.Hour}}}})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(srv.Close)
	return srv
}

func pipeClient(tb testing.TB, srv *server.Server, wrap func(transport.Conn) transport.Conn) *client.Client {
	tb.Helper()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	c := client.New(wrap(a))
	tb.Cleanup(func() { _ = c.Close() }) // ends the connection, so the server's Serve goroutine returns
	if _, err := c.Initialize(ctx(tb), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "e2e"}}); err != nil {
		tb.Fatal(err)
	}
	return c
}

func fastPolicy() client.RetryPolicy {
	return client.RetryPolicy{MaxAttempts: 4, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond, AttemptTimeout: 2 * time.Second}
}

func TestRetryAfterLostResponseCommitsExactlyOnce(t *testing.T) {
	srv := newTestServer(t)
	var dials atomic.Int32
	dialFn := func(context.Context) (*client.Client, error) {
		first := dials.Add(1) == 1
		return pipeClient(t, srv, func(c transport.Conn) transport.Conn { return &lossyConn{Conn: c, armed: first} }), nil
	}
	r := client.NewReliable(dialFn, fastPolicy())
	t.Cleanup(func() { _ = r.Close() })

	setup := pipeClient(t, srv, func(c transport.Conn) transport.Conn { return c })
	t.Cleanup(func() { _ = setup.Close() })
	conv := newConversation(t, setup, "mock")

	rcp, err := r.SendText(ctx(t), conv, "lost-response", "hello once")
	if err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("retried send: %+v, %v", rcp, err)
	}
	if dials.Load() != 2 {
		t.Fatalf("expected one reconnect (2 dials), got %d", dials.Load())
	}

	// The journal has the message exactly once, and the receipt is the original one.
	sub, err := setup.Subscribe(ctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := countOwnMessages(sub.View()); got != 1 {
		t.Fatalf("the message was committed %d times, want 1", got)
	}
	again, err := setup.SendText(ctx(t), conv, "lost-response", "hello once")
	if err != nil || again.ReceiptID != rcp.ReceiptID {
		t.Fatalf("the receipt of the retry must be the original: %+v vs %+v, %v", again, rcp, err)
	}
}

func TestAnswersAreNotRetried(t *testing.T) {
	srv := newTestServer(t)
	var dials atomic.Int32
	r := client.NewReliable(func(context.Context) (*client.Client, error) {
		dials.Add(1)
		return pipeClient(t, srv, func(c transport.Conn) transport.Conn { return c }), nil
	}, fastPolicy())
	t.Cleanup(func() { _ = r.Close() })

	// REJECTED is an answer, not a failure.
	rcp, err := r.SendText(ctx(t), "conv_does_not_exist", "no-retry", "hi")
	if err != nil || rcp.Disposition != protocol.Rejected {
		t.Fatalf("want REJECTED, got %+v, %v", rcp, err)
	}
	if dials.Load() != 1 {
		t.Fatalf("a rejected command was retried: %d dials", dials.Load())
	}
	// A command without an id cannot be retried safely and is refused up front.
	if _, err := r.Command(ctx(t), protocol.Command{Type: protocol.CmdSubmitMessage}); err == nil {
		t.Fatal("a command without command_id must be refused")
	}
}

func TestRetryGivesUpAfterMaxAttempts(t *testing.T) {
	var dials atomic.Int32
	boom := errors.New("network down")
	r := client.NewReliable(func(context.Context) (*client.Client, error) {
		dials.Add(1)
		return nil, boom
	}, fastPolicy())
	_, err := r.SendText(ctx(t), "conv_x", "give-up", "hi")
	if !errors.Is(err, boom) {
		t.Fatalf("want the dial error wrapped, got %v", err)
	}
	if dials.Load() != 4 {
		t.Fatalf("want 4 attempts, got %d", dials.Load())
	}
}
