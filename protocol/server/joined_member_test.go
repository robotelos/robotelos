// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
	"testing/synctest"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// laggingStore lets a test decide how far the feed has read the journal: the feed, which reads as
// the system, sees no event beyond limit. Every other reader sees the journal as it is. It can also
// hold the first read of a subscription, between the snapshot of the subscribe and the pull.
type laggingStore struct {
	store.Store

	mu      sync.Mutex
	limit   uint64
	changed chan struct{} // closed and replaced when limit changes
	skip    int           // reads to let through before one is held; below 0: hold none
	release chan struct{} // closed to let the held read go on
}

type laggingReader struct {
	store.Reader
	limit uint64
}

func (r laggingReader) Range(after uint64, n int) []store.StoredEvent {
	all := r.Reader.Range(after, n)
	for i, st := range all {
		if st.Seq > r.limit {
			return all[:i]
		}
	}
	return all
}

// asFeed tells the feed, which reads as the system, from a subscription, which reads in an account.
func asFeed(ctx context.Context) bool { return store.AccountFrom(ctx) == "" }

func (l *laggingStore) allowed() (uint64, chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.limit, l.changed
}

// feedUpTo lets the feed read the events up to seq and waits until it has.
func (l *laggingStore) feedUpTo(seq uint64) {
	l.mu.Lock()
	l.limit = seq
	close(l.changed)
	l.changed = make(chan struct{})
	l.mu.Unlock()
	synctest.Wait()
}

// holdPull holds the first read of the next subscribe's subscription; the read of the subscribe
// itself passes. The returned function lets it go on.
func (l *laggingStore) holdPull() func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.skip, l.release = 1, make(chan struct{})
	release := l.release
	return func() { close(release) }
}

func (l *laggingStore) Wait(ctx context.Context, id string, after uint64) error {
	for asFeed(ctx) {
		limit, changed := l.allowed()
		if limit > after {
			break
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return fmt.Errorf("lagging wait: %w", ctx.Err())
		}
	}
	return l.Store.Wait(ctx, id, after)
}

func (l *laggingStore) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	if asFeed(ctx) {
		limit, _ := l.allowed()
		return l.Store.View(ctx, id, func(r store.Reader) error { return fn(laggingReader{Reader: r, limit: limit}) })
	}
	l.mu.Lock()
	held := l.skip == 0
	l.skip--
	release := l.release
	l.mu.Unlock()
	if held {
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	return l.Store.View(ctx, id, fn)
}

// lagRig is a group with Alice, who follows it and so keeps a feed, and Bob.
type lagRig struct {
	*feedRig
	store      *laggingStore
	metrics    *sdkmetric.ManualReader
	alice, bob *client.Client
	conv       string
	commands   int
}

func newLagRig(t *testing.T) *lagRig {
	t.Helper()
	ls := &laggingStore{Store: memstore.New(), limit: math.MaxUint64, changed: make(chan struct{}), skip: -1}
	reader := sdkmetric.NewManualReader()
	r := &lagRig{store: ls, metrics: reader, feedRig: newFeedRig(t, func(c *Config) {
		c.Store = ls
		c.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	})}
	r.alice = r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	r.bob = r.dial(Principal{ID: "par_b", Account: "acct", Via: ViaDirect})
	rc, err := r.alice.CreateGroup(t.Context(), "g", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	r.conv = rc.ConversationID
	if _, err := r.alice.Subscribe(t.Context(), r.conv, nil); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	return r
}

func (r *lagRig) member(c *client.Client, target, membership string) {
	r.t.Helper()
	r.commands++
	rc, err := c.UpdateParticipant(r.t.Context(), r.conv, fmt.Sprintf("u%d", r.commands), target, protocol.UpdateParticipantContent{Membership: membership})
	if err != nil || rc.Disposition != protocol.Accepted {
		r.t.Fatalf("%s %s: %+v %v", membership, target, rc, err)
	}
}

func (r *lagRig) joinBob() {
	r.t.Helper()
	r.member(r.alice, "par_b", "invite")
	r.member(r.bob, "", "join")
}

func (r *lagRig) head() uint64 {
	r.t.Helper()
	var head uint64
	if err := r.store.Store.View(store.AsSystem(r.t.Context()), r.conv, func(rd store.Reader) error { head = rd.Head(); return nil }); err != nil {
		r.t.Fatal(err)
	}
	return head
}

func (r *lagRig) subscribeBob(prior *protocol.View) *client.Subscription {
	r.t.Helper()
	sub, err := r.bob.Subscribe(r.t.Context(), r.conv, prior)
	if err != nil {
		r.t.Fatal(err)
	}
	return sub
}

// membershipAt is the sequence of Bob's last event with this membership.
func (r *lagRig) membershipAt(membership string) uint64 {
	r.t.Helper()
	var at uint64
	if err := r.store.Store.View(store.AsSystem(r.t.Context()), r.conv, func(rd store.Reader) error {
		for _, st := range rd.Range(0, 1000) {
			var pc protocol.ParticipantContent
			if st.Event.Type == protocol.TypeParticipant && *st.Event.StateKey == "par_b" && json.Unmarshal(st.Event.Content, &pc) == nil && pc.Membership == membership {
				at = st.Seq
			}
		}
		return nil
	}); err != nil || at == 0 {
		r.t.Fatalf("no %s of bob in the journal: %v", membership, err)
	}
	return at
}

// keepsStream checks that Bob was not told to start over, and that he gets every event from first
// on once and in order, now and after he has joined the feed.
func (r *lagRig) keepsStream(f *follower, first uint64) {
	r.t.Helper()
	r.store.feedUpTo(math.MaxUint64)
	r.say(r.alice, r.conv, 3)
	synctest.Wait()
	if err := f.stopped(); err != nil {
		r.t.Fatalf("the stream of a member ended: %v", err)
	}
	if err := contiguous(f.got(), first, r.head()); err != nil {
		r.t.Fatal(err)
	}
	if n := counter(r.t, r.metrics, "robotelos.stream.resnapshots", "removed"); n != 0 {
		r.t.Fatalf("%d resnapshots for a member who was not removed", n)
	}
	if n := r.liveSubscriptions(r.conv); n != 2 {
		r.t.Fatalf("%d subscriptions take their frames from the feed, want those of Alice and Bob", n)
	}
}

// Bob joins and subscribes while the feed is still before his invite. The invite, and then the
// join, that the feed reads late say nothing new about him: he keeps his stream.
func TestAMemberWhoJoinedAheadOfTheFeedKeepsTheStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLagRig(t)
		r.store.feedUpTo(r.head())
		r.joinBob()
		sub := r.subscribeBob(nil)
		first := sub.Checkpoint().Sequence + 1
		f := follow(t.Context(), sub)
		synctest.Wait()
		r.store.feedUpTo(r.membershipAt("invite"))
		if err := f.stopped(); err != nil {
			t.Fatalf("the late invite ended the stream of a member: %v", err)
		}
		r.store.feedUpTo(r.membershipAt("join"))
		r.keepsStream(f, first)
	})
}

// Bob left and came back while he was away, and resumes from before both. What makes him a member
// is the read of the subscribe, not the cursor he resumes from.
func TestAResumeBehindAnOldLeaveKeepsTheStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLagRig(t)
		r.joinBob()
		prior := r.subscribeBob(nil).View()
		if err := r.bob.Unsubscribe(t.Context(), r.conv); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		r.store.feedUpTo(r.head())
		r.say(r.alice, r.conv, 2)
		r.member(r.alice, "par_b", "leave")
		r.joinBob()

		release := r.store.holdPull()
		f := follow(t.Context(), r.subscribeBob(&prior))
		synctest.Wait()
		r.store.feedUpTo(r.membershipAt("leave"))
		release()
		synctest.Wait()
		if err := f.stopped(); err != nil {
			t.Fatalf("a leave from before the subscribe ended the stream: %v", err)
		}
		r.store.feedUpTo(r.membershipAt("join"))
		r.keepsStream(f, prior.Cursor.Sequence+1)
	})
}

// Bob left and came back while his subscription was catching up, and it has read past both before
// the feed, which does not know him as a member yet, gets to the leave.
func TestACatchingUpSubscriptionPastALeaveKeepsTheStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLagRig(t)
		r.store.feedUpTo(r.head())
		r.joinBob()
		release := r.store.holdPull()
		sub := r.subscribeBob(nil)
		first := sub.Checkpoint().Sequence + 1
		f := follow(t.Context(), sub)
		synctest.Wait()
		r.member(r.alice, "par_b", "leave")
		r.joinBob()
		release()
		synctest.Wait()
		r.store.feedUpTo(r.membershipAt("leave"))
		if err := f.stopped(); err != nil {
			t.Fatalf("a leave that the subscription has read past ended the stream: %v", err)
		}
		r.store.feedUpTo(r.membershipAt("join"))
		r.keepsStream(f, first)
	})
}

// Bob takes his frames from the feed but is ahead of it, as the feed still knows him from before
// he left and came back. When it gets to the old leave, he stays.
func TestALiveSubscriptionAheadOfAnOldLeaveKeepsTheStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLagRig(t)
		r.joinBob()
		r.store.feedUpTo(r.head())
		r.member(r.alice, "par_b", "leave")
		r.joinBob()
		sub := r.subscribeBob(nil)
		first := sub.Checkpoint().Sequence + 1
		f := follow(t.Context(), sub)
		synctest.Wait()
		if n := r.liveSubscriptions(r.conv); n != 2 {
			t.Fatalf("setup: %d live subscriptions, want 2", n)
		}
		r.store.feedUpTo(r.membershipAt("leave"))
		if err := f.stopped(); err != nil {
			t.Fatalf("a leave from before the subscribe ended the stream: %v", err)
		}
		r.store.feedUpTo(r.membershipAt("join"))
		r.keepsStream(f, first)
	})
}

// Bob is removed and comes back while his subscription is still catching up, and the feed reads
// both in one batch. The old subscription ends all the same, before it sends a frame.
func TestALeaveAndRejoinInOneBatchEndsACatchingUpSubscription(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLagRig(t)
		r.joinBob()
		prior := r.subscribeBob(nil).View()
		if err := r.bob.Unsubscribe(t.Context(), r.conv); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		r.say(r.alice, r.conv, 2)
		synctest.Wait()
		r.store.feedUpTo(r.head())

		release := r.store.holdPull()
		f := follow(t.Context(), r.subscribeBob(&prior))
		synctest.Wait()
		r.member(r.alice, "par_b", "leave")
		r.joinBob()
		r.store.feedUpTo(math.MaxUint64)
		release()
		synctest.Wait()
		if err := f.stopped(); !errors.Is(err, client.ErrResnapshot) || f.count() != 0 {
			t.Fatalf("the subscription from before the removal got %d frames and ended with %v, want none and a resnapshot", f.count(), err)
		}
		r.say(r.alice, r.conv, 2)
		synctest.Wait()
		if n := counter(t, r.metrics, "robotelos.stream.resnapshots", "removed"); n != 1 {
			t.Fatalf("%d resnapshots, want exactly one", n)
		}
	})
}

// Bob is removed by the event right after what his pull has read, while the first of two frames is
// being sent. The second is not sent.
func TestALeaveRightAfterTheReadOfAPullStopsItsUnsentFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLagRig(t)
		r.joinBob()
		prior := r.subscribeBob(nil).View()
		if err := r.bob.Unsubscribe(t.Context(), r.conv); err != nil {
			t.Fatal(err)
		}
		r.say(r.alice, r.conv, 2)
		synctest.Wait()
		r.srv.limits.MaxMessageBytes = 1024 // a push for every frame
		var conn *slowConn
		r.bob, conn = r.dialSlow(Principal{ID: "par_b", Account: "acct", Via: ViaDirect})
		release := r.store.holdPull()
		f := follow(t.Context(), r.subscribeBob(&prior))
		synctest.Wait()
		conn.slow.Store(true)
		read := r.head()
		release()
		synctest.Wait() // the pull has read up to the head and its first send is blocked
		r.member(r.alice, "par_b", "leave")
		if at := r.membershipAt("leave"); at != read+1 {
			t.Fatalf("setup: the leave is at %d, want %d", at, read+1)
		}
		synctest.Wait()
		close(conn.release)
		synctest.Wait()
		if err := f.stopped(); !errors.Is(err, client.ErrResnapshot) || f.count() != 1 {
			t.Fatalf("%d frames and then %v, want the one that was being sent and a resnapshot", f.count(), err)
		}
	})
}

// The feed read the removal before the subscription was there to be told: the read of the pull
// finds it, and no frame is sent.
func TestARemovalTheFeedReadBeforeTheSubscriptionIsFoundByThePull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLagRig(t)
		r.joinBob()
		at := r.head() // where the subscribe read him as a member
		r.say(r.alice, r.conv, 2)
		r.member(r.alice, "par_b", "leave")
		synctest.Wait()
		peer, conn := transport.Pipe()
		se := &session{s: r.srv, p: Principal{ID: "par_b", Account: "acct", Via: ViaDirect}, ctx: store.WithAccount(t.Context(), "acct"), conn: conn, transport: "test"}
		sub := newSubscription(se, r.conv, at, true)
		sub.memberAt = at
		go sub.run(se.ctx)
		msg, err := peer.Recv(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var got protocol.Push
		if err := json.Unmarshal(msg, &got); err != nil {
			t.Fatal(err)
		}
		if got.Push != protocol.PushResnapshot {
			t.Fatalf("the first push to a removed participant was %q, want only %q", got.Push, protocol.PushResnapshot)
		}
		synctest.Wait()
		if n := r.liveSubscriptions(r.conv); n != 1 {
			t.Fatalf("%d live subscriptions, want only Alice's", n)
		}
		_ = peer.Close()
	})
}

// Which events end a subscription: those that take the membership away beyond the position at
// which the participant is known to be a member, and no others.
func TestARemovalCountsOnlyBeyondWhereTheMemberWasSeen(t *testing.T) {
	batch := func(from uint64, memberships ...string) (out []store.StoredEvent) {
		id := "par_a"
		for i, m := range memberships {
			out = append(out, store.StoredEvent{Seq: from + uint64(i), Event: protocol.Event{
				Type: protocol.TypeParticipant, StateKey: &id, Content: json.RawMessage(`{"membership":"` + m + `"}`),
			}})
		}
		return out
	}
	for _, tc := range []struct {
		name     string
		memberAt uint64
		live     bool
		qtail    uint64
		batch    []store.StoredEvent
		removed  bool
	}{
		{"a leave after it, pulling", 10, false, 0, batch(11, "leave"), true},
		{"a leave after it, live", 10, true, 10, batch(11, "leave"), true},
		{"a leave and a rejoin after it, pulling", 10, false, 0, batch(11, "leave", "join"), true},
		{"a leave and a rejoin after it, live", 10, true, 10, batch(11, "leave", "join"), true},
		{"a rejoin after a leave it has seen, then another leave", 10, false, 0, batch(9, "leave", "join", "leave"), true},
		{"another membership than join, pulling", 10, false, 0, batch(11, "ban"), true},
		{"another membership than join, live", 10, true, 10, batch(11, "invite"), true},
		{"another membership and a rejoin, live", 10, true, 10, batch(11, "ban", "join"), true},
		{"a position that is not known", 0, false, 0, batch(1, "leave"), true},
		{"a tail that is left over from before", 10, false, 20, batch(11, "leave", "join"), true},
		{"a leave before it, pulling", 12, false, 0, batch(11, "leave"), false},
		{"a leave at it, pulling", 11, false, 0, batch(11, "leave"), false},
		{"an invite before it, pulling", 12, false, 0, batch(11, "invite"), false},
		{"a leave before it, live", 12, true, 12, batch(11, "leave"), false},
		{"a leave before what the live queue holds", 10, true, 12, batch(11, "leave"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sub := unitSub(t, 0, 1<<20)
			sub.live, sub.qtail, sub.memberAt = tc.live, tc.qtail, tc.memberAt
			f := &feed{ctx: t.Context(), members: map[string]bool{"par_a": true}, live: map[*subscription]struct{}{}, subs: map[*subscription]struct{}{}}
			if !f.register(sub) {
				t.Fatal("not registered")
			}
			if tc.live {
				f.live[sub] = struct{}{}
			}
			f.distribute(tc.batch, true)
			_, registered := f.subs[sub]
			_, live := f.live[sub]
			if sub.isRemoved() != tc.removed || registered == tc.removed || live != (tc.live && !tc.removed) {
				t.Fatalf("removed=%v registered=%v live=%v, want removed=%v", sub.isRemoved(), registered, live, tc.removed)
			}
		})
	}
}
