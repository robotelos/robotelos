// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// gatedViews counts the Views that reach the store, and while hold is set it returns each one only
// after gate is closed: the read is done, its answer is late.
type gatedViews struct {
	store.Store
	hold    atomic.Bool
	gate    chan struct{}
	entered atomic.Int64
	read    atomic.Int64 // Views whose read is done and whose answer is held
}

func (g *gatedViews) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	held := g.hold.Load()
	if held {
		g.entered.Add(1)
	}
	err := g.Store.View(ctx, id, fn)
	if held {
		g.read.Add(1)
		select {
		case <-g.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func gatedServer(t *testing.T) (*Server, *gatedViews) {
	t.Helper()
	g := &gatedViews{Store: memstore.New(), gate: make(chan struct{})}
	srv, err := New(limitCfg(func(c *Config) {
		c.Store = g
		c.MaxConnectionsPerPrincipal, c.MaxSubscriptionsPerConnection, c.CommandRate = -1, -1, -1
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv, g
}

func awaitWaiting(t *testing.T, srv *Server, conv string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for srv.snaps.waiting(conv) < n {
		if time.Now().After(deadline) {
			t.Fatalf("only %d subscribes joined the flight, want %d", srv.snaps.waiting(conv), n)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// When many connections of a conversation subscribe at the same moment, as after a restart, the store
// is read once and every subscription gets its snapshot from that read.
func TestConcurrentSubscribesShareOneRead(t *testing.T) {
	srv, g := gatedServer(t)
	ctx := t.Context()
	alice := Principal{ID: "par_a", Account: "acct"}
	owner, _ := dial(t, srv, alice)
	rc, err := owner.CreateConversation(ctx, "c", "mock", "t")
	if err != nil {
		t.Fatal(err)
	}
	conv := rc.ConversationID
	if _, err := owner.SendText(ctx, conv, "m1", "hello"); err != nil {
		t.Fatal(err)
	}

	const n = 20
	g.hold.Store(true)
	var wg sync.WaitGroup
	results := make(chan uint64, n)
	for range n {
		c, err := dial(t, srv, alice)
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			sub, err := c.Subscribe(ctx, conv, nil)
			if err != nil {
				t.Error(err)
				return
			}
			results <- sub.View().Cursor.Sequence
		})
	}
	awaitWaiting(t, srv, conv, n-1)
	if got := g.entered.Load(); got != 1 {
		t.Fatalf("%d of %d concurrent subscribes read the store; one read must serve them all", got, n)
	}
	close(g.gate)
	wg.Wait()
	close(results)
	var first uint64
	for seq := range results {
		if first == 0 {
			first = seq
		}
		if seq != first || seq < 3 {
			t.Fatalf("snapshots at %d and %d: they must be one and the same state", first, seq)
		}
	}
}

// A person who has just joined is not told "unknown conversation" by a read that began before they
// joined: a negative answer from a shared read is checked with a read of its own.
func TestANegativeAnswerFromASharedReadIsCheckedAgain(t *testing.T) {
	srv, g := gatedServer(t)
	ctx := t.Context()
	alice, bob := Principal{ID: "par_a", Account: "acct"}, Principal{ID: "par_b", Account: "acct"}
	owner, _ := dial(t, srv, alice)
	rc, err := owner.CreateGroup(ctx, "g1", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conv := rc.ConversationID
	if _, err := owner.UpdateParticipant(ctx, conv, "inv", "par_b", protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
		t.Fatal(err)
	}
	bobC, _ := dial(t, srv, bob)
	other, _ := dial(t, srv, alice)

	g.hold.Store(true)
	leader := make(chan error, 1)
	go func() { _, err := other.Subscribe(ctx, conv, nil); leader <- err }()
	for g.read.Load() < 1 {
		time.Sleep(2 * time.Millisecond) // the leader has read the conversation, before Bob joins
	}
	if _, err := bobC.UpdateParticipant(ctx, conv, "join", "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
		t.Fatal(err)
	}
	bobSub := make(chan error, 1)
	go func() { _, err := bobC.Subscribe(ctx, conv, nil); bobSub <- err }()
	awaitWaiting(t, srv, conv, 1)
	close(g.gate)
	if err := <-bobSub; err != nil {
		t.Fatalf("Bob joined before he subscribed and must get his snapshot: %v", err)
	}
	if err := <-leader; err != nil {
		t.Fatal(err)
	}
}
