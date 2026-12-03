// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/protocol/transport/lane/lanetest"
)

// laneDialer returns a dialer whose every connection runs over a lane that misbehaves in the way
// given: the faults are set on the end that the server sends on, so it is the client that sees them.
func laneDialer(t *testing.T, srv *server.Server, fault func(serverEnd *lanetest.Lane)) func(*testing.T, server.Principal) *client.Client {
	t.Helper()
	return func(t *testing.T, p server.Principal) *client.Client {
		t.Helper()
		la, lb := lanetest.Pair(1200)
		fault(lb)
		// Keepalives on both ends, as the voice gateway runs a lane: a packet lost at the end of a burst shows no gap
		// until the next packet, and without one the follower waits for a frame that is never coming.
		opts := lane.Options{KeepAlive: 20 * time.Millisecond}
		go func() { _ = srv.Serve(context.Background(), lane.New(lb, opts), p) }()
		c := client.New(lane.New(la, opts))
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
}

func newMockServer(t *testing.T) *server.Server {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv
}

// Packets are lost on the lane, again and again. Each loss is a gap, a gap is a disconnect, and a
// client that follows the conversation resumes from its checkpoint: no frame is skipped or repeated
// and every reply arrives.
func TestFollowThroughAnUnreliableLaneSeesEveryFrameOnce(t *testing.T) {
	srv := newMockServer(t)
	writer := laneDialer(t, srv, func(*lanetest.Lane) {})(t, alice)
	start(t, writer)
	conv := newConversation(t, writer, "mock")

	var dials atomic.Int32
	lossy := laneDialer(t, srv, func(serverEnd *lanetest.Lane) { serverEnd.DropSent(25) }) // each connection loses its 26th packet
	dialFn := func(context.Context) (*client.Client, error) {
		c := lossy(t, alice)
		start(t, c)
		dials.Add(1)
		return c, nil
	}

	var wg sync.WaitGroup
	sendErr := make(chan error, 1)
	wg.Go(func() {
		for i := range 30 {
			if _, err := writer.SendText(context.Background(), conv, fmt.Sprintf("l-%d", i), fmt.Sprintf("m%d", i)); err != nil {
				sendErr <- err
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
	})

	done := errors.New("done")
	var last uint64
	replies := 0
	fctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	err := client.Follow(fctx, dialFn, conv, client.FollowOptions{Backoff: func(int) time.Duration { return 5 * time.Millisecond }},
		func(sub *client.Subscription, batch []protocol.Frame, _ bool) error {
			for _, f := range batch {
				if last != 0 && f.Cursor.Sequence != last+1 {
					t.Errorf("a gap or a repeat across reconnects: %d after %d", f.Cursor.Sequence, last)
				}
				last = f.Cursor.Sequence
			}
			if replies = countAgentMessages(sub.View()); replies == 30 {
				return done
			}
			return nil
		})
	wg.Wait()
	select {
	case e := <-sendErr:
		t.Fatalf("sender: %v", e)
	default:
	}
	if !errors.Is(err, done) {
		t.Fatalf("follow ended with %v after %d replies", err, replies)
	}
	if dials.Load() < 2 {
		t.Errorf("the lane lost packets but Follow dialed %d time(s)", dials.Load())
	}
}

// A duplicated packet is harmless: the connection ignores the copy and nothing is delivered twice.
func TestADuplicatedPacketDeliversNothingTwice(t *testing.T) {
	srv := newMockServer(t)
	c := laneDialer(t, srv, func(serverEnd *lanetest.Lane) {
		for i := 3; i < 40; i += 2 {
			serverEnd.DuplicateSent(i)
		}
	})(t, alice)
	start(t, c)
	conv := newConversation(t, c, "mock")
	sub, err := c.Subscribe(ctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		if _, err := c.SendText(ctx(t), conv, fmt.Sprintf("d-%d", i), fmt.Sprintf("m%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	var last uint64
	for countAgentMessages(sub.View()) < 5 {
		f, err := sub.Next(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		if last != 0 && f.Cursor.Sequence != last+1 {
			t.Fatalf("frame %d after %d", f.Cursor.Sequence, last)
		}
		last = f.Cursor.Sequence
	}
}

// A command whose only packet is lost shows no gap to the server: nothing follows it. With
// keepalives the next packet reveals the loss, the server closes, and the client learns within a
// moment that the connection is over, instead of waiting for an answer that cannot come. It then
// retries the same command id on a new connection, and the command is applied once.
func TestACommandThatLosesItsPacketIsNoticedByAKeepaliveAndRetriedOnce(t *testing.T) {
	srv := newMockServer(t)
	la, lb := lanetest.Pair(1200)
	la.DropSent(1) // the client's second packet: the first command after initialize
	opts := lane.Options{KeepAlive: 20 * time.Millisecond}
	go func() { _ = srv.Serve(context.Background(), lane.New(lb, opts), alice) }()
	c := client.New(lane.New(la, opts))
	t.Cleanup(func() { _ = c.Close() })
	start(t, c)
	cctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	started := time.Now()
	if _, err := c.CreateConversation(cctx, "lost-1", "mock", "t"); err == nil {
		t.Fatal("a command whose packet was lost was answered")
	}
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("the client found out after %v: the loss was not noticed by a keepalive", took)
	}
	c2 := laneDialer(t, srv, func(*lanetest.Lane) {})(t, alice)
	start(t, c2)
	r1, err := c2.CreateConversation(ctx(t), "lost-1", "mock", "t")
	if err != nil || r1.Disposition != protocol.Accepted {
		t.Fatalf("the retry: %+v, %v", r1, err)
	}
	r2, err := c2.CreateConversation(ctx(t), "lost-1", "mock", "t")
	if err != nil || r2.ConversationID != r1.ConversationID {
		t.Errorf("the same command id made another conversation: %+v, %v", r2, err)
	}
}
