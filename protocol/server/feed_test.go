// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// feedRig is a server on the memstore with a read counter and no limits per principal, so that
// many connections of a few principals can be used.
type feedRig struct {
	t   *testing.T
	srv *Server
	cs  *countingStore
}

func newFeedRig(t *testing.T, mod func(*Config)) *feedRig {
	t.Helper()
	cs := &countingStore{Store: memstore.New()}
	cfg := limitCfg(func(c *Config) {
		c.Store = cs
		c.MaxConnectionsPerPrincipal, c.MaxSubscriptionsPerConnection, c.CommandRate = -1, -1, -1
		if mod != nil {
			mod(c)
		}
	})
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return &feedRig{t: t, srv: srv, cs: cs}
}

func (r *feedRig) dial(p Principal) *client.Client {
	r.t.Helper()
	c, err := dial(r.t, r.srv, p)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *feedRig) conversation(c *client.Client) string {
	r.t.Helper()
	rc, err := c.CreateConversation(context.Background(), protocol.NewID("cmd"), "mock", "feed")
	if err != nil || rc.ConversationID == "" {
		r.t.Fatalf("create conversation: %+v %v", rc, err)
	}
	return rc.ConversationID
}

func (r *feedRig) say(c *client.Client, conv string, n int) {
	r.t.Helper()
	for range n {
		if _, err := c.SendText(context.Background(), conv, protocol.NewID("cmd"), "hello"); err != nil {
			r.t.Fatal(err)
		}
	}
}

// follower reads a subscription in the background and records the sequence numbers it is given.
type follower struct {
	mu   sync.Mutex
	seqs []uint64
	err  error
	done chan struct{}
}

func follow(ctx context.Context, sub *client.Subscription) *follower {
	f := &follower{done: make(chan struct{})}
	go func() {
		defer close(f.done)
		for {
			fr, err := sub.Next(ctx)
			f.mu.Lock()
			if err != nil {
				f.err = err
				f.mu.Unlock()
				return
			}
			f.seqs = append(f.seqs, fr.Cursor.Sequence)
			f.mu.Unlock()
		}
	}()
	return f
}

func (f *follower) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.seqs)
}

func (f *follower) got() []uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uint64(nil), f.seqs...)
}

func (f *follower) stopped() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

// waitFor polls until cond holds or the time is up.
func waitFor(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// contiguous checks that seqs is first, first+1, ... up to last, each once.
func contiguous(seqs []uint64, first, last uint64) error {
	if uint64(len(seqs)) != last-first+1 {
		return fmt.Errorf("%d frames, want %d (%d..%d): %v", len(seqs), last-first+1, first, last, seqs)
	}
	for i, s := range seqs {
		if s != first+uint64(i) {
			return fmt.Errorf("frame %d has sequence %d, want %d", i, s, first+uint64(i))
		}
	}
	return nil
}

// The cost the feed exists to remove. One conversation, forty followers, twenty events: the
// store is read once per event for all of them, not twice per event for each. Before the feed
// this was about 1600 reads.
func TestOneEventCostsOneReadForAllFollowers(t *testing.T) {
	const followers, events = 40, 20
	r := newFeedRig(t, nil)
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	conv := r.conversation(alice)
	ctx := t.Context()
	var fs []*follower
	var firsts []uint64
	for range followers {
		sub, err := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect}).Subscribe(ctx, conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		fs = append(fs, follow(ctx, sub))
		firsts = append(firsts, sub.Checkpoint().Sequence+1)
	}
	time.Sleep(50 * time.Millisecond) // every subscription is waiting for the first event
	base := r.cs.views.Load()
	r.say(alice, conv, events)
	for i, f := range fs {
		waitFor(t, 10*time.Second, fmt.Sprintf("follower %d to get %d events", i, events), func() bool { return f.count() >= events })
	}
	reads := r.cs.views.Load() - base
	t.Logf("%d store reads for %d events and %d followers: %.1f per event", reads, events, followers, float64(reads)/events)
	if per := float64(reads) / events; per > 6 {
		t.Fatalf("%.1f store reads per event for %d followers; the feed reads about once per event, plain pumps %d", per, followers, 2*followers)
	}
	for i, f := range fs {
		if err := contiguous(f.got(), firsts[i], firsts[i]+events-1); err != nil {
			t.Fatalf("follower %d: %v", i, err)
		}
	}
}

// Followers that join while writers are busy get every event once and in order, from where
// their snapshot ends to the last event: nothing lost in the moment of joining, nothing twice.
func TestFollowersJoiningUnderLoadGetEveryEventOnceInOrder(t *testing.T) {
	const writers, each, followers = 4, 60, 12
	r := newFeedRig(t, nil)
	owner := r.dial(Principal{ID: "par_o", Account: "acct", Via: ViaDirect})
	conv := r.conversation(owner)
	ctx := t.Context()

	var wg sync.WaitGroup
	for w := range writers {
		wc := r.dial(Principal{ID: "par_o", Account: "acct", Via: ViaDirect})
		wg.Go(func() {
			for range each {
				if _, err := wc.SendText(ctx, conv, protocol.NewID("cmd"), fmt.Sprintf("w%d", w)); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	type joined struct {
		f     *follower
		first uint64 // the sequence after the snapshot
	}
	var js []joined
	for i := range followers {
		time.Sleep(time.Duration(i%4) * time.Millisecond)
		sub, err := r.dial(Principal{ID: "par_o", Account: "acct", Via: ViaDirect}).Subscribe(ctx, conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		first := sub.Checkpoint().Sequence + 1 // before the reader starts to apply frames
		js = append(js, joined{f: follow(ctx, sub), first: first})
	}
	wg.Wait()
	// the conversation has the create events, then the writers' messages
	var head uint64
	if err := r.cs.View(store.AsSystem(ctx), conv, func(rd store.Reader) error { head = rd.Head(); return nil }); err != nil {
		t.Fatal(err)
	}
	for i, j := range js {
		if j.first > head {
			continue // joined after the last event: nothing to receive
		}
		waitFor(t, 10*time.Second, fmt.Sprintf("follower %d to reach %d", i, head), func() bool {
			s := j.f.got()
			return len(s) > 0 && s[len(s)-1] >= head
		})
		if err := contiguous(j.f.got(), j.first, head); err != nil {
			t.Fatalf("follower %d (joined at %d): %v", i, j.first, err)
		}
	}
}
