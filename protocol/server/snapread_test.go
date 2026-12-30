// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
	for srv.snaps.waiting(snapKey{account: "acct", conversation: conv}) < n {
		if time.Now().After(deadline) {
			t.Fatalf("only %d subscribes joined the flight, want %d", srv.snaps.waiting(snapKey{account: "acct", conversation: conv}), n)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// Subscribes arriving during the same read wait as a cohort.
func TestConcurrentSubscribesWaitForOneSnapshotFlight(t *testing.T) {
	srv, g := gatedServer(t)
	ctx := t.Context()
	alice := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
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

// A caller that has just joined gets a snapshot authorized after its request arrived.
func TestSubscribeAfterJoinGetsAFreshSnapshot(t *testing.T) {
	srv, g := gatedServer(t)
	ctx := t.Context()
	alice, bob := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}, Principal{ID: "par_b", Account: "acct", Via: ViaDirect}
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

func TestSubscribeAfterRemovalCannotUseAnEarlierSharedSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, g := gatedServer(t)
		ctx := t.Context()
		peer, err := New(limitCfg(func(c *Config) { c.Store = g.Store }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(peer.Close)
		alice, _ := dial(t, peer, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		bob, _ := dial(t, srv, Principal{ID: "par_b", Account: "acct", Via: ViaDirect})
		rc, err := alice.CreateGroup(ctx, "g1", "group", "mock")
		if err != nil {
			t.Fatal(err)
		}
		conv := rc.ConversationID
		if _, err := alice.UpdateParticipant(ctx, conv, "inv", "par_b", protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
			t.Fatal(err)
		}
		if _, err := bob.UpdateParticipant(ctx, conv, "join", "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
			t.Fatal(err)
		}

		leaderClient, _ := dial(t, srv, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		g.hold.Store(true)
		leader := make(chan error, 1)
		go func() { _, err := leaderClient.Subscribe(ctx, conv, nil); leader <- err }()
		synctest.Wait()
		if got := g.read.Load(); got != 1 {
			t.Fatalf("completed reads held at the gate = %d, want 1", got)
		}
		if _, err := alice.UpdateParticipant(ctx, conv, "rm", "par_b", protocol.UpdateParticipantContent{Membership: "leave"}); err != nil {
			t.Fatal(err)
		}
		follower := make(chan error, 1)
		go func() { _, err := bob.Subscribe(ctx, conv, nil); follower <- err }()
		synctest.Wait()
		if got := srv.snaps.waiting(snapKey{account: "acct", conversation: conv}); got != 1 {
			t.Fatalf("snapshot waiters = %d, want 1", got)
		}
		close(g.gate)

		var pe *protocol.Error
		if err := <-follower; !errors.As(err, &pe) || pe.Code != protocol.CodeUnknownConversation {
			t.Fatalf("subscribe after removal = %v, want unknown conversation", err)
		}
		if err := <-leader; err != nil {
			t.Fatalf("owner subscribe: %v", err)
		}
	})
}

func TestSnapshotCohortSharesOneFreshRead(t *testing.T) {
	unavailable := errors.New("journal unavailable")
	for _, readErr := range []error{nil, unavailable} {
		synctest.Test(t, func(t *testing.T) {
			var flight snapFlight
			gate := make(chan struct{})
			var reads atomic.Int64
			ctx := t.Context()
			read := func() (*snapRead, error) {
				n := reads.Add(1)
				if n == 1 {
					<-gate
				} else if readErr != nil {
					return nil, readErr
				}
				return &snapRead{head: uint64(n)}, nil
			}
			type result struct {
				snap *snapRead
				err  error
			}
			run := func(results chan<- result) {
				snap, err := flight.do(ctx, snapKey{account: "acct", conversation: "conversation"}, read)
				results <- result{snap, err}
			}
			leader := make(chan result, 1)
			go run(leader)
			synctest.Wait()

			const followers = 20
			results := make(chan result, followers)
			for range followers {
				go run(results)
			}
			synctest.Wait()
			close(gate)
			if got := <-leader; got.err != nil || got.snap.head != 1 {
				t.Fatalf("leader result = %+v, want the initial read", got)
			}
			for range followers {
				got := <-results
				if readErr != nil {
					if !errors.Is(got.err, readErr) || got.snap != nil {
						t.Fatalf("read failure returned %+v, want the error and no snapshot", got)
					}
				} else if got.err != nil || got.snap.head != 2 {
					t.Fatalf("follower result = %+v, want the shared fresh read", got)
				}
			}
			if got := reads.Load(); got != 2 {
				t.Fatalf("snapshot reads = %d, want 2", got)
			}
		})
	}
}

func TestSnapshotCohortsSerializeReadsAndAllowCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var flight snapFlight
		gates := [3]chan struct{}{make(chan struct{}), make(chan struct{}), make(chan struct{})}
		var reads atomic.Int64
		failed := errors.New("later read failed")
		read := func() (*snapRead, error) {
			n := reads.Add(1)
			<-gates[n-1]
			if n == 3 {
				return nil, failed
			}
			return &snapRead{head: uint64(n)}, nil
		}
		run := func(ctx context.Context) <-chan error {
			result := make(chan error, 1)
			go func() {
				_, err := flight.do(ctx, snapKey{account: "acct", conversation: "conversation"}, read)
				result <- err
			}()
			return result
		}
		first := run(t.Context())
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		second := run(ctx)
		synctest.Wait()
		close(gates[0])
		synctest.Wait()

		third := run(t.Context())
		synctest.Wait()
		if got := reads.Load(); got != 2 {
			t.Errorf("started %d reads while the second was held, want 2", got)
		}
		cancel()
		synctest.Wait()
		select {
		case err := <-second:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("canceled request = %v", err)
			}
		default:
			t.Error("canceled request still blocked on the store")
		}

		close(gates[1])
		close(gates[2])
		if err := <-first; err != nil {
			t.Error(err)
		}
		if err := <-third; !errors.Is(err, failed) {
			t.Errorf("third request = %v, want its fresh read error", err)
		}
	})
}

func TestSnapshotFlightCloseDrainsActiveAndPendingRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var flight snapFlight
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var reads atomic.Int64
		readGate := make(chan struct{})
		read := func() (*snapRead, error) {
			reads.Add(1)
			select {
			case <-readGate:
				return &snapRead{}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		results := make(chan error, 2)
		subscribe := func() {
			_, err := flight.do(t.Context(), snapKey{account: "acct", conversation: "conversation"}, read)
			results <- err
		}
		go subscribe()
		synctest.Wait()
		go subscribe()
		synctest.Wait()

		closed := make(chan struct{})
		go func() { flight.close(); close(closed) }()
		synctest.Wait()
		cancel()
		<-closed
		for range 2 {
			if err := <-results; !errors.Is(err, context.Canceled) {
				t.Errorf("shutdown result = %v, want context cancellation", err)
			}
		}
		if got := reads.Load(); got != 1 {
			t.Errorf("shutdown ran %d reads, want only the initial read", got)
		}
	})
}
