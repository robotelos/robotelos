// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// slowConn is the server's end of a connection that can be made to stall: while slow is set,
// a send waits until it is released or the connection ends. It stands for a client that does not read.
type slowConn struct {
	transport.Conn
	slow    atomic.Bool
	release chan struct{}
}

func newSlowConn(c transport.Conn) *slowConn { return &slowConn{Conn: c, release: make(chan struct{})} }

func (c *slowConn) Send(ctx context.Context, msg []byte) error {
	if c.slow.Load() {
		select {
		case <-c.release:
		case <-ctx.Done():
			return fmt.Errorf("slow conn: %w", ctx.Err())
		}
	}
	return c.Conn.Send(ctx, msg)
}

// dialSlow connects a client whose server side is a slowConn.
func (r *feedRig) dialSlow(p Principal) (*client.Client, *slowConn) {
	r.t.Helper()
	a, b := transport.Pipe()
	sc := newSlowConn(b)
	go func() { _ = r.srv.Serve(context.Background(), sc, p) }()
	c := client.New(a)
	r.t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(context.Background(), protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		r.t.Fatal(err)
	}
	return c, sc
}

// liveSubscriptions is how many subscriptions of the conversation take their frames from the feed.
func (r *feedRig) liveSubscriptions(conv string) int { return liveSubscriptions(r.srv, conv) }

func liveSubscriptions(srv *Server, conv string) int {
	srv.feedMu.Lock()
	f := srv.feeds[conv]
	srv.feedMu.Unlock()
	if f == nil {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.live)
}

func counter(t *testing.T, reader *sdkmetric.ManualReader, name, reason string) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				if v, _ := dp.Attributes.Value("robotelos.reason"); reason == "" || v.AsString() == reason {
					total += dp.Value
				}
			}
		}
	}
	return total
}

// A subscriber that stops reading does not hold up the others and is not disconnected. Its queue
// overflows, it leaves the feed and reads the journal itself, and when it reads again it has every
// event, once, in order.
func TestSlowFollowerFallsBackToPullingAndLosesNothing(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	r := newFeedRig(t, func(c *Config) {
		c.FeedQueueBytes = 2000 // a handful of events
		c.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	})
	ctx := t.Context()
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	conv := r.conversation(alice)
	fastSub, err := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect}).Subscribe(ctx, conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	slowClient, gate := r.dialSlow(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	slowSub, err := slowClient.Subscribe(ctx, conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	fastFirst, slowFirst := fastSub.Checkpoint().Sequence+1, slowSub.Checkpoint().Sequence+1
	fast, slow := follow(ctx, fastSub), follow(ctx, slowSub)
	// A subscription joins the feed from its own goroutine after Subscribe returns. Stalling the
	// connection before it has joined would leave it pulling, where nothing overflows.
	waitFor(t, 10*time.Second, "both subscriptions to join the feed", func() bool { return r.liveSubscriptions(conv) >= 2 })

	gate.slow.Store(true) // from now on the slow connection stalls
	const events = 300
	r.say(alice, conv, events)
	waitFor(t, 10*time.Second, "the fast follower to get everything while the other stalls", func() bool { return fast.count() >= events })
	if err := contiguous(fast.got(), fastFirst, fastFirst+events-1); err != nil {
		t.Fatalf("fast follower: %v", err)
	}
	if got := counter(t, reader, "robotelos.feed.fallbacks", "overflow"); got < 1 {
		t.Fatalf("the stalled follower did not leave the feed on overflow: %d fallbacks", got)
	}

	close(gate.release) // the client reads again
	gate.slow.Store(false)
	waitFor(t, 10*time.Second, "the slow follower to catch up", func() bool { return slow.count() >= events })
	if err := contiguous(slow.got(), slowFirst, slowFirst+events-1); err != nil {
		t.Fatalf("slow follower after it caught up: %v", err)
	}
	if err := slow.stopped(); err != nil {
		t.Fatalf("the slow follower was ended: %v", err)
	}
	// and it is live again: a new event reaches it by the feed
	r.say(alice, conv, 1)
	waitFor(t, 5*time.Second, "the next event", func() bool { return slow.count() > events && fast.count() > events })
}

// A subscriber that resumes from an old cursor reads what it missed from the journal, in several
// batches, joins the feed, and goes on without a gap or a repeat.
func TestResumedFollowerCatchesUpAcrossBatchesAndJoinsTheFeed(t *testing.T) {
	r := newFeedRig(t, nil)
	ctx := t.Context()
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	conv := r.conversation(alice)
	early, err := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect}).Subscribe(ctx, conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.say(alice, conv, 10)
	for range 10 {
		if _, err := early.Next(ctx); err != nil {
			t.Fatal(err)
		}
	}
	prior := early.View() // the position of a client that went away here
	from := prior.Cursor.Sequence

	r.say(alice, conv, 250) // more than two batches of 100
	late, err := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect}).Subscribe(ctx, conv, &prior)
	if err != nil {
		t.Fatal(err)
	}
	f := follow(ctx, late)
	r.say(alice, conv, 10) // and a few more while it catches up and after it has
	last := from + 250 + 10
	waitFor(t, 10*time.Second, "the resumed follower to reach the last event", func() bool {
		s := f.got()
		return len(s) > 0 && s[len(s)-1] >= last
	})
	if err := contiguous(f.got(), from+1, last); err != nil {
		t.Fatal(err)
	}
	r.say(alice, conv, 5) // now it is live
	waitFor(t, 5*time.Second, "events after it joined", func() bool { return f.count() >= int(last-from)+5 })
	if err := contiguous(f.got(), from+1, last+5); err != nil {
		t.Fatal(err)
	}
}

// A participant who is removed stops receiving and is told to start over; the others go on. The
// feed knows the membership from the events, so no read is made for it.
func TestRemovedParticipantIsEndedAndOthersContinue(t *testing.T) {
	r := newFeedRig(t, nil)
	ctx := t.Context()
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	bob := r.dial(Principal{ID: "par_b", Account: "acct", Via: ViaDirect})
	carol := r.dial(Principal{ID: "par_c", Account: "acct", Via: ViaDirect})
	rc, err := alice.CreateGroup(ctx, "g1", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conv := rc.ConversationID
	for i, who := range []struct {
		id string
		c  *client.Client
	}{{"par_b", bob}, {"par_c", carol}} {
		if _, err := alice.UpdateParticipant(ctx, conv, fmt.Sprintf("inv%d", i), who.id, protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
			t.Fatal(err)
		}
		if _, err := who.c.UpdateParticipant(ctx, conv, fmt.Sprintf("join%d", i), "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
			t.Fatal(err)
		}
	}
	bobSub, err := bob.Subscribe(ctx, conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	carolSub, err := carol.Subscribe(ctx, conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	bobF, carolF := follow(ctx, bobSub), follow(ctx, carolSub)
	r.say(alice, conv, 3)
	waitFor(t, 5*time.Second, "both to get the first messages", func() bool { return bobF.count() >= 3 && carolF.count() >= 3 })

	if _, err := alice.UpdateParticipant(ctx, conv, "rm", "par_b", protocol.UpdateParticipantContent{Membership: "leave"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "bob to be told to start over", func() bool { return errors.Is(bobF.stopped(), client.ErrResnapshot) })
	bobHad := bobF.count()

	base := r.cs.views.Load()
	r.say(alice, conv, 10)
	waitFor(t, 5*time.Second, "carol to get the rest", func() bool { return carolF.count() >= 3+1+10 })
	time.Sleep(50 * time.Millisecond)
	if bobF.count() != bobHad {
		t.Fatalf("a removed participant received %d more frames", bobF.count()-bobHad)
	}
	if reads := r.cs.views.Load() - base; reads > 25 {
		t.Fatalf("%d reads for 10 events with one follower left; the feed needs about one per batch", reads)
	}
}

// The life of a feed: shared by the followers of a conversation, kept for a moment after the last
// one leaves, gone after that, and nothing left running when the server closes.
func TestFeedIsSharedKeptForAMomentAndThenGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		ctx := context.Background()
		alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		conv := r.conversation(alice)
		c1, c2 := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect}), r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		if _, err := c1.Subscribe(ctx, conv, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		first := r.srv.feedOf(conv)
		if first == nil {
			t.Fatal("no feed after the first subscription")
		}
		if _, err := c2.Subscribe(ctx, conv, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if r.srv.feedOf(conv) != first || r.srv.feedRefs(conv) != 2 {
			t.Fatalf("the second follower did not share the feed: refs %d", r.srv.feedRefs(conv))
		}

		_ = c1.Unsubscribe(ctx, conv)
		_ = c2.Unsubscribe(ctx, conv)
		synctest.Wait()
		time.Sleep(500 * time.Millisecond) // within the linger of a second
		if r.srv.feedOf(conv) != first {
			t.Fatal("the feed was dropped before its linger was over")
		}
		if _, err := c1.Subscribe(ctx, conv, nil); err != nil { // a client that comes back
			t.Fatal(err)
		}
		synctest.Wait()
		if r.srv.feedOf(conv) != first {
			t.Fatal("a returning follower did not find its feed")
		}
		time.Sleep(900 * time.Millisecond) // the old timer fires now: it must see that it is stale
		synctest.Wait()
		if r.srv.feedOf(conv) != first {
			t.Fatal("a stale teardown timer dropped a feed that was in use again")
		}

		_ = c1.Unsubscribe(ctx, conv)
		synctest.Wait()
		time.Sleep(1100 * time.Millisecond)
		synctest.Wait()
		if r.srv.feedOf(conv) != nil {
			t.Fatal("the feed outlived its linger")
		}
		// and a new subscription makes a new one
		if _, err := c1.Subscribe(ctx, conv, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if r.srv.feedOf(conv) == nil || r.srv.feedOf(conv) == first {
			t.Fatal("no new feed was made after the old one went")
		}
	}) // synctest also checks that no goroutine is left when the server is closed
}

// Subscribing and leaving over and over leaves nothing behind.
func TestSubscribeAndLeaveChurnLeavesNoFeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		ctx := context.Background()
		alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		var convs []string
		for range 5 {
			convs = append(convs, r.conversation(alice))
		}
		c := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		for i := range 60 {
			conv := convs[i%len(convs)]
			if _, err := c.Subscribe(ctx, conv, nil); err != nil {
				t.Fatal(err)
			}
			if i%3 == 0 {
				_ = c.Unsubscribe(ctx, conv)
			}
		}
		for _, conv := range convs {
			_ = c.Unsubscribe(ctx, conv)
		}
		synctest.Wait()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		r.srv.feedMu.Lock()
		left := len(r.srv.feeds)
		r.srv.feedMu.Unlock()
		if left != 0 {
			t.Fatalf("%d feeds left after every subscription ended", left)
		}
	})
}

// When the store fails for a while, the feed waits and asks again, and what was committed in the
// meantime reaches the followers, in order, after it is back. A pulling subscription does the same.
func TestFollowersSurviveAnOutageOfTheStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &outageStore{Store: memstore.New()}
		cfg := limitCfg(func(c *Config) {
			c.Store = o
			c.MaxConnectionsPerPrincipal, c.MaxSubscriptionsPerConnection, c.CommandRate = -1, -1, -1
			c.Backoff = ExponentialBackoff(500*time.Millisecond, 30*time.Second, 0)
		})
		srv, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		ctx := context.Background()
		alice, err := dial(t, srv, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		if err != nil {
			t.Fatal(err)
		}
		rc, err := alice.CreateConversation(ctx, "c1", "mock", "t")
		if err != nil {
			t.Fatal(err)
		}
		conv := rc.ConversationID
		cl, err := dial(t, srv, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		if err != nil {
			t.Fatal(err)
		}
		sub, err := cl.Subscribe(ctx, conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		first := sub.Checkpoint().Sequence + 1
		f := follow(ctx, sub)
		for i := range 3 {
			if _, err := alice.SendText(ctx, conv, fmt.Sprintf("a%d", i), "before"); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait()
		if f.count() != 3 {
			t.Fatalf("before the outage %d frames, want 3", f.count())
		}

		o.viewDownUntil.Store(time.Now().Add(20 * time.Second).UnixNano())
		for i := range 4 {
			if _, err := alice.SendText(ctx, conv, fmt.Sprintf("b%d", i), "during"); err != nil {
				t.Fatalf("a command during the outage of reads: %v", err)
			}
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if f.count() != 3 {
			t.Fatalf("%d frames during the outage, want none beyond the 3", f.count())
		}
		time.Sleep(60 * time.Second) // the outage is over, and the feed's wait has passed
		synctest.Wait()
		if err := contiguous(f.got(), first, first+6); err != nil {
			t.Fatalf("after the outage: %v", err)
		}
		if f.stopped() != nil {
			t.Fatalf("the follower was ended: %v", f.stopped())
		}
	})
}

// Ephemeral frames go only to current members, using one shared journal view.
func TestEphemeralFramesFollowJournalMembership(t *testing.T) {
	r := newFeedRig(t, nil)
	ctx := t.Context()
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	bobConn := func() *client.Client {
		a, b := transport.Pipe()
		go func() {
			_ = r.srv.Serve(context.Background(), b, Principal{ID: "par_b", Account: "acct", Via: ViaDirect})
		}()
		c := client.New(a)
		t.Cleanup(func() { _ = c.Close() })
		if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}, Capabilities: protocol.EphemeralCapabilities()}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	bob := bobConn()
	rc, err := alice.CreateGroup(ctx, "g", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conv := rc.ConversationID
	if _, err := alice.UpdateParticipant(ctx, conv, "i", "par_b", protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.UpdateParticipant(ctx, conv, "j", "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
		t.Fatal(err)
	}
	sub, err := bob.Subscribe(ctx, conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	frame := func(key string) protocol.EphemeralFrame {
		return protocol.EphemeralFrame{ConversationID: conv, Kind: protocol.EphemeralProgress, Key: key, Data: json.RawMessage(`{"text":"thinking"}`)}
	}
	time.Sleep(50 * time.Millisecond)
	base := r.cs.views.Load()
	n, err := r.srv.PublishEphemeral(ctx, frame("k1"))
	if err != nil || n != 1 {
		t.Fatalf("a member did not get the frame: %d, %v", n, err)
	}
	select {
	case <-sub.Ephemeral():
	case <-time.After(5 * time.Second):
		t.Fatal("the frame did not arrive")
	}
	if reads := r.cs.views.Load() - base; reads != 1 {
		t.Fatalf("a frame cost %d reads, want one shared journal view", reads)
	}

	if _, err := alice.UpdateParticipant(ctx, conv, "rm", "par_b", protocol.UpdateParticipantContent{Membership: "leave"}); err != nil {
		t.Fatal(err)
	}

	if n, _ := r.srv.PublishEphemeral(ctx, frame("k2")); n != 0 {
		t.Fatalf("a removed participant got a frame: %d", n)
	}
}

// feedOf and feedRefs look into the registry of feeds, for tests.
func (s *Server) feedOf(convID string) *feed {
	s.feedMu.Lock()
	defer s.feedMu.Unlock()
	return s.feeds[convID]
}

func (s *Server) feedRefs(convID string) int {
	s.feedMu.Lock()
	defer s.feedMu.Unlock()
	if f := s.feeds[convID]; f != nil {
		return f.refs
	}
	return 0
}

// --- the parts of the feed, one at a time ---

// unitSub is a live subscription that holds everything up to qtail, on a server that is not used
// otherwise: enough to test offer by itself.
func unitSub(t *testing.T, qtail uint64, queueBytes int) *subscription {
	t.Helper()
	srv, err := New(limitCfg(func(c *Config) { c.FeedQueueBytes = queueBytes }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	se := &session{s: srv, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}}
	sub := newSubscription(se, "conv_x", qtail, true)
	sub.live, sub.qtail = true, qtail
	return sub
}

func events(from, to uint64) []store.StoredEvent {
	var out []store.StoredEvent
	for s := from; s <= to; s++ {
		out = append(out, store.StoredEvent{Seq: s, Event: protocol.Event{Type: protocol.TypeMessage, Content: json.RawMessage(`{}`)}})
	}
	return out
}

func queued(sub *subscription) (seqs []uint64) {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	for _, st := range sub.queue {
		seqs = append(seqs, st.Seq)
	}
	return seqs
}

// A subscription that read ahead of the feed holds some of what the feed offers: it takes only
// what follows, and stays live.
func TestOfferSkipsWhatTheSubscriptionHoldsAlready(t *testing.T) {
	sub := unitSub(t, 5, 1<<20)
	if !sub.offer(events(4, 8), true) {
		t.Fatal("an overlapping batch sent the subscription back to pulling")
	}
	if got := queued(sub); fmt.Sprint(got) != "[6 7 8]" {
		t.Fatalf("queued %v, want [6 7 8]", got)
	}
	if !sub.offer(events(9, 9), false) || fmt.Sprint(queued(sub)) != "[6 7 8 9]" {
		t.Fatalf("the next batch was not appended: %v", queued(sub))
	}
	if !sub.offer(events(1, 9), true) || fmt.Sprint(queued(sub)) != "[6 7 8 9]" {
		t.Fatalf("a batch of old events changed the queue: %v", queued(sub))
	}
}

// A missing event sends the subscription back to pulling: it must never skip one.
func TestOfferWithAGapSendsTheSubscriptionBackToPulling(t *testing.T) {
	sub := unitSub(t, 5, 1<<20)
	if sub.offer(events(8, 9), true) {
		t.Fatal("a batch that leaves a gap was taken")
	}
	if sub.isLive() || len(queued(sub)) != 0 {
		t.Fatalf("live=%v queue=%v: the subscription must be pulling with nothing queued", sub.isLive(), queued(sub))
	}
	if sub.offer(events(6, 7), true) {
		t.Fatal("a subscription that is not live took a batch")
	}
}

// The queue has a bound in bytes; one event is always accepted, so that a bound smaller than an
// event does not shut the subscription out of the feed for good.
func TestOfferBoundsTheQueueAndAlwaysTakesOneEvent(t *testing.T) {
	sub := unitSub(t, 0, 600) // an event counts 258 bytes: two fit, the third does not
	if sub.offer(events(1, 3), true) {
		t.Fatalf("a third event fitted into a queue of 600 bytes: %v", queued(sub))
	}
	if sub.isLive() {
		t.Fatal("an overflowing subscription stayed live")
	}
	tiny := unitSub(t, 0, 10)
	if !tiny.offer(events(1, 1), true) || len(queued(tiny)) != 1 {
		t.Fatal("a bound smaller than one event kept the subscription out of the feed")
	}
	if tiny.offer(events(2, 2), true) {
		t.Fatal("a second event was queued beyond the bound")
	}
}

// tryJoin takes a subscription only when it has caught up, is a member, and the feed is running.
func TestTryJoinConditions(t *testing.T) {
	r := newFeedRig(t, nil)
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	conv := r.conversation(alice)
	r.say(alice, conv, 3)
	f, err := r.srv.acquireFeed(t.Context(), conv)
	if err != nil {
		t.Fatal(err)
	}
	defer r.srv.releaseFeed(f)
	head := f.pos
	se := &session{s: r.srv, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}}

	behind := newSubscription(se, conv, head-1, true)
	if f.tryJoin(behind, head-1) {
		t.Fatal("a subscription behind the feed joined")
	}
	level := newSubscription(se, conv, head, true)
	if !f.tryJoin(level, head) || !level.isLive() {
		t.Fatal("a subscription level with the feed did not join")
	}
	ahead := newSubscription(se, conv, head+5, true)
	if !f.tryJoin(ahead, head+5) {
		t.Fatal("a subscription ahead of the feed did not join")
	}
	stranger := newSubscription(&session{s: r.srv, p: Principal{ID: "par_x", Account: "acct", Via: ViaDirect}}, conv, head, true)
	if f.tryJoin(stranger, head) {
		t.Fatal("a participant who is not a member joined")
	}
	f.leave(level)
	f.leave(ahead)
	f.finish()
	late := newSubscription(se, conv, head, true)
	if f.tryJoin(late, head) {
		t.Fatal("a subscription joined a stopped feed")
	}
}

// When a feed ends, the subscriptions that are live in it go back to pulling instead of waiting
// for events that will never be offered.
func TestStoppedFeedSendsItsSubscriptionsBackToPulling(t *testing.T) {
	r := newFeedRig(t, nil)
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	conv := r.conversation(alice)
	f, err := r.srv.acquireFeed(t.Context(), conv)
	if err != nil {
		t.Fatal(err)
	}
	defer r.srv.releaseFeed(f)
	se := &session{s: r.srv, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}}
	sub := newSubscription(se, conv, f.pos, true)
	if !f.tryJoin(sub, f.pos) {
		t.Fatal("did not join")
	}
	f.finish()
	if sub.isLive() {
		t.Fatal("a subscription stayed live in a feed that ended")
	}
	if !f.isStopped() {
		t.Fatal("the feed does not say it is stopped")
	}
}

// The linger counts from the last release. A timer of an earlier release must not cut a later
// linger short: the feed released at 0, taken again at 0.5 and released at 0.6 lives until 1.6.
func TestAnEarlierTeardownTimerDoesNotCutALaterLingerShort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		ctx := context.Background()
		alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		conv := r.conversation(alice)
		c := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		if _, err := c.Subscribe(ctx, conv, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()              // the subscription has taken the feed: ended before, it would never create one
		_ = c.Unsubscribe(ctx, conv) // the first release: its timer fires at 1.0
		synctest.Wait()
		first := r.srv.feedOf(conv)
		time.Sleep(500 * time.Millisecond)
		if _, err := c.Subscribe(ctx, conv, nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		_ = c.Unsubscribe(ctx, conv) // the second release, at 0.6: its timer fires at 1.6
		synctest.Wait()
		time.Sleep(500 * time.Millisecond) // 1.1: the first timer has fired
		synctest.Wait()
		if r.srv.feedOf(conv) != first || first == nil {
			t.Fatal("the timer of the first release dropped a feed that was released again later")
		}
		time.Sleep(600 * time.Millisecond) // 1.7: the second timer has fired
		synctest.Wait()
		if r.srv.feedOf(conv) != nil {
			t.Fatal("the feed outlived the linger of its last release")
		}
	})
}

// recConn is the server's end of a connection that remembers the frame pushes it sent.
type recConn struct {
	transport.Conn
	pushes chan protocol.FramesPush
}

func (c *recConn) Send(ctx context.Context, msg []byte) error {
	var p protocol.Push
	if json.Unmarshal(msg, &p) == nil && p.Push == protocol.PushFrames {
		var fp protocol.FramesPush
		if json.Unmarshal(p.Body, &fp) == nil {
			select {
			case c.pushes <- fp:
			default:
			}
		}
	}
	return c.Conn.Send(ctx, msg)
}

// holdWaitStore can hold the feed's wait, so that a burst of events is committed before it reads.
type holdWaitStore struct {
	store.Store
	hold atomic.Bool
	gate chan struct{}
}

func (h *holdWaitStore) Wait(ctx context.Context, id string, after uint64) error {
	if h.hold.Load() {
		select {
		case <-h.gate:
		case <-ctx.Done():
			return fmt.Errorf("held wait: %w", ctx.Err())
		}
	}
	return h.Store.Wait(ctx, id, after)
}

// up_to_date is said by the push that reaches the head of the journal and by no push before it:
// when 250 events are waiting, the feed reads them as 100, 100 and 50, and a follower is told
// it is up to date only with the end.
func TestUpToDateIsSaidOnlyAtTheHeadOfTheJournal(t *testing.T) {
	hs := &holdWaitStore{Store: memstore.New(), gate: make(chan struct{})}
	cfg := limitCfg(func(c *Config) {
		c.Store = hs
		c.MaxConnectionsPerPrincipal, c.MaxSubscriptionsPerConnection, c.CommandRate = -1, -1, -1
	})
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ctx := t.Context()
	alice, _ := dial(t, srv, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	rc, err := alice.CreateConversation(ctx, "c", "mock", "t")
	if err != nil {
		t.Fatal(err)
	}
	conv := rc.ConversationID

	a, b := transport.Pipe()
	rec := &recConn{Conn: b, pushes: make(chan protocol.FramesPush, 1024)}
	go func() {
		_ = srv.Serve(context.Background(), rec, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	}()
	cl := client.New(a)
	t.Cleanup(func() { _ = cl.Close() })
	if _, err := cl.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		t.Fatal(err)
	}
	sub, err := cl.Subscribe(ctx, conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := follow(ctx, sub)
	first := sub.Checkpoint().Sequence + 1
	// A subscription joins the feed from its own goroutine after Subscribe returns. Until it
	// has, it waits for news on the store itself, which the hold below would block.
	waitFor(t, 10*time.Second, "the subscription to join the feed", func() bool { return liveSubscriptions(srv, conv) >= 1 })

	// hold the feed in its wait, then commit a burst
	hs.hold.Store(true)
	if _, err := alice.SendText(ctx, conv, "wake", "x"); err != nil { // wakes the feed, which then waits at the gate
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "the first event", func() bool { return f.count() >= 1 })
	time.Sleep(20 * time.Millisecond)
	for i := range 250 {
		if _, err := alice.SendText(ctx, conv, fmt.Sprintf("b%d", i), "x"); err != nil {
			t.Fatal(err)
		}
	}
	for len(rec.pushes) > 0 { // forget what came before the burst
		<-rec.pushes
	}
	close(hs.gate)
	hs.hold.Store(false)
	last := first + 250 // the wake event and the burst
	waitFor(t, 10*time.Second, "the burst", func() bool { return f.count() > int(last-first) })

	var upToDateAt []uint64
	for len(rec.pushes) > 0 {
		fp := <-rec.pushes
		if fp.UpToDate && len(fp.Frames) > 0 {
			upToDateAt = append(upToDateAt, fp.Frames[len(fp.Frames)-1].Cursor.Sequence)
		}
	}
	for _, at := range upToDateAt {
		if at != last {
			t.Fatalf("a push ending at %d said up to date, but the journal ends at %d: %v", at, last, upToDateAt)
		}
	}
	if len(upToDateAt) == 0 {
		t.Fatal("no push said up to date after the burst")
	}
}

// --- the subscription on its own: pulling, as every subscription did before the feed ---

// noFeeds makes the server refuse to start feeds, so that every subscription only pulls.
func noFeeds(srv *Server) {
	srv.feedMu.Lock()
	srv.feedsClosed = true
	srv.feedMu.Unlock()
}

// A subscription that has no feed pulls from the journal and sends the up_to_date marker, and a
// failure of the store does not end it: it waits and asks again.
func TestPullingSubscriptionSurvivesAnOutageOfTheStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &outageStore{Store: memstore.New()}
		srv, err := New(limitCfg(func(c *Config) {
			c.Store = o
			c.MaxConnectionsPerPrincipal, c.MaxSubscriptionsPerConnection, c.CommandRate = -1, -1, -1
			c.Backoff = ExponentialBackoff(500*time.Millisecond, 30*time.Second, 0)
		}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		noFeeds(srv)
		ctx := context.Background()
		alice, _ := dial(t, srv, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		rc, err := alice.CreateConversation(ctx, "c", "mock", "t")
		if err != nil {
			t.Fatal(err)
		}
		conv := rc.ConversationID
		cl, _ := dial(t, srv, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		sub, err := cl.Subscribe(ctx, conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		first := sub.Checkpoint().Sequence + 1
		f := follow(ctx, sub)
		if _, err := alice.SendText(ctx, conv, "m0", "x"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if f.count() != 1 {
			t.Fatalf("before the outage %d frames, want 1", f.count())
		}
		o.viewDownUntil.Store(time.Now().Add(15 * time.Second).UnixNano())
		for i := range 3 {
			if _, err := alice.SendText(ctx, conv, fmt.Sprintf("m%d", i+1), "x"); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(8 * time.Second)
		synctest.Wait()
		if f.count() != 1 {
			t.Fatalf("%d frames during the outage", f.count())
		}
		time.Sleep(60 * time.Second)
		synctest.Wait()
		if err := contiguous(f.got(), first, first+3); err != nil {
			t.Fatal(err)
		}
	})
}

// A pulling subscription whose participant is removed is told to start over, as one in the feed is.
func TestPullingSubscriptionOfARemovedParticipantIsEnded(t *testing.T) {
	r := newFeedRig(t, nil)
	noFeeds(r.srv)
	ctx := t.Context()
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	bob := r.dial(Principal{ID: "par_b", Account: "acct", Via: ViaDirect})
	rc, err := alice.CreateGroup(ctx, "g", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conv := rc.ConversationID
	if _, err := alice.UpdateParticipant(ctx, conv, "i", "par_b", protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.UpdateParticipant(ctx, conv, "j", "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
		t.Fatal(err)
	}
	sub, err := bob.Subscribe(ctx, conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := follow(ctx, sub)
	r.say(alice, conv, 2)
	waitFor(t, 5*time.Second, "the first messages", func() bool { return f.count() >= 2 })
	if _, err := alice.UpdateParticipant(ctx, conv, "rm", "par_b", protocol.UpdateParticipantContent{Membership: "leave"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "the removed participant to be told", func() bool { return errors.Is(f.stopped(), client.ErrResnapshot) })
}

// A conversation that is not there has no feed and no subscription that lives on: the failure is
// the store's ErrNotFound, and nothing stays in the registry.
func TestUnknownConversationLeavesNothingBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		if f, err := r.srv.acquireFeed(t.Context(), "conv_nope"); err == nil || !errors.Is(err, store.ErrNotFound) || f != nil {
			t.Fatalf("acquireFeed for a conversation that is not there: %v, %v", f, err)
		}
		synctest.Wait()
		if r.srv.feedOf("conv_nope") != nil {
			t.Fatal("a failed feed stayed in the registry")
		}
		se := &session{s: r.srv, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}, ctx: store.WithAccount(context.Background(), "acct")}
		done := make(chan struct{})
		go func() { newSubscription(se, "conv_nope", 0, true).run(se.ctx); close(done) }()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("a subscription to a conversation that is not there did not end")
		}
		noFeeds(r.srv)
		if f, err := r.srv.acquireFeed(t.Context(), "conv_x"); err == nil || f != nil {
			t.Fatalf("a server that is closing took a feed: %v, %v", f, err)
		}
	})
}

// When the connection goes, the subscriptions go with it and release the feed: nothing is left
// running (synctest fails the test if a goroutine is), and the feed is gone after its linger.
func TestSubscriptionsEndWithTheirConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		ctx := context.Background()
		alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		conv := r.conversation(alice)
		cl := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		sub, err := cl.Subscribe(ctx, conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		f := follow(ctx, sub)
		r.say(alice, conv, 5)
		synctest.Wait()
		if f.count() != 5 {
			t.Fatalf("%d frames, want 5", f.count())
		}
		_ = cl.Close() // the connection goes while events keep coming
		r.say(alice, conv, 5)
		synctest.Wait()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if r.srv.feedOf(conv) != nil {
			t.Fatal("the feed outlived the only connection that followed it")
		}
	})
}

type gatedFrameSender struct {
	transport.Conn
	pushes chan string
	gate   chan struct{}
}

func (c *gatedFrameSender) Send(ctx context.Context, data []byte) error {
	var push protocol.Push
	if err := json.Unmarshal(data, &push); err != nil {
		return fmt.Errorf("decode test push: %w", err)
	}
	c.pushes <- push.Push
	select {
	case <-c.gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestRemovalFencesRemainingChunksOfDequeuedBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		// Force one stored event per transport push.
		r.srv.limits.MaxMessageBytes = 1
		conn := &gatedFrameSender{pushes: make(chan string, 3), gate: make(chan struct{})}
		se := &session{s: r.srv, ctx: t.Context(), conn: conn}
		sub := newSubscription(se, "conversation", 0, true)
		batch := events(1, 2)
		sent := make(chan bool, 1)
		go func() { sent <- sub.sendBatch(t.Context(), batch, true) }()
		if got := <-conn.pushes; got != protocol.PushFrames {
			t.Fatalf("first push = %q", got)
		}
		sub.remove()
		close(conn.gate)
		if got := <-conn.pushes; got != protocol.PushResnapshot {
			t.Fatalf("first push after revocation = %q, want resnapshot", got)
		}
		if <-sent {
			t.Fatal("sendBatch reported the revoked batch as fully delivered")
		}
		// The removal cancels the write that is blocked on the first chunk, so the position stays at or
		// before it. What must never happen is that the second chunk is sent after the removal.
		if sub.sent > 1 {
			t.Fatalf("sent position = %d, want at most the first chunk", sub.sent)
		}
	})
}

type membershipQueryCounter struct {
	store.Store
	bulk   int
	single int
}

func (s *membershipQueryCounter) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	return s.Store.View(ctx, id, func(r store.Reader) error {
		return fn(countedMembershipReader{Reader: r, counts: s})
	})
}

type countedMembershipReader struct {
	store.Reader
	counts *membershipQueryCounter
}

func (r countedMembershipReader) Members() map[string]store.Member {
	r.counts.bulk++
	return r.Reader.Members()
}

func (r countedMembershipReader) Member(id string) (store.Member, bool) {
	r.counts.single++
	return r.Reader.Member(id)
}

type unavailableMembershipView struct{ store.Store }

func (unavailableMembershipView) View(context.Context, string, func(store.Reader) error) error {
	return errors.New("journal unavailable")
}

func TestEphemeralAdmissionIgnoresStaleFeedMembershipAcrossServers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		peer, err := New(limitCfg(func(c *Config) { c.Store = r.cs.Store }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(peer.Close)
		ctx := t.Context()
		alice := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
		bob := Principal{ID: "par_b", Account: "acct", Via: ViaDirect}
		owner, err := dial(t, peer, alice)
		if err != nil {
			t.Fatal(err)
		}
		member, err := dial(t, peer, bob)
		if err != nil {
			t.Fatal(err)
		}
		rc, err := owner.CreateGroup(ctx, "g", "group", "mock")
		if err != nil {
			t.Fatal(err)
		}
		conv := rc.ConversationID
		if _, err := owner.UpdateParticipant(ctx, conv, "i", bob.ID, protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
			t.Fatal(err)
		}
		if _, err := member.UpdateParticipant(ctx, conv, "j", "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
			t.Fatal(err)
		}
		// Freeze the receiving server's feed at the previous membership view.
		ready := make(chan struct{})
		close(ready)
		r.srv.feeds = map[string]*feed{conv: {ready: ready, members: map[string]bool{alice.ID: true, bob.ID: true}}}
		follow := func(p Principal) transport.Conn {
			recv, send := transport.Pipe()
			t.Cleanup(func() { _ = recv.Close(); _ = send.Close() })
			se := &session{ctx: ctx, s: r.srv, p: p, conn: send}
			se.ephemeral.Store(true)
			r.srv.listeners.add(conv, &listener{se: se, ctx: ctx})
			return recv
		}
		aliceConn := follow(alice)
		follow(bob)

		if _, err := owner.UpdateParticipant(ctx, conv, "rm", bob.ID, protocol.UpdateParticipantContent{Membership: "leave"}); err != nil {
			t.Fatal(err)
		}
		queries := &membershipQueryCounter{Store: r.cs.Store}
		r.cs.Store = queries
		base := r.cs.views.Load()
		n, err := r.srv.PublishEphemeral(ctx, protocol.EphemeralFrame{
			ConversationID: conv, Kind: protocol.EphemeralProgress, Key: "k",
			Data: json.RawMessage(`{"text":"thinking"}`),
		})
		if err != nil || n != 1 {
			t.Fatalf("delivery count = %d, error = %v, want only the remaining member", n, err)
		}
		if got := r.cs.views.Load() - base; got != 1 {
			t.Fatalf("authorization used %d journal reads, want one shared read", got)
		}
		if queries.bulk != 1 || queries.single != 0 {
			t.Fatalf("membership queries = %d bulk and %d individual, want 1 bulk", queries.bulk, queries.single)
		}
		raw, err := aliceConn.Recv(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var push protocol.Push
		if err := json.Unmarshal(raw, &push); err != nil || push.Push != protocol.PushEphemeral {
			t.Fatalf("remaining member received %s, error = %v", raw, err)
		}

		r.cs.Store = unavailableMembershipView{Store: r.cs.Store}
		if n, err := r.srv.PublishEphemeral(ctx, protocol.EphemeralFrame{
			ConversationID: conv, Kind: protocol.EphemeralProgress, Key: "outage",
			Data: json.RawMessage(`{"text":"thinking"}`),
		}); err != nil || n != 0 {
			t.Fatalf("delivery during journal outage = %d, error = %v, want a best-effort drop", n, err)
		}
	})
}

type callbackEphemeralBus struct {
	store.EphemeralBus
	callback chan func(string, protocol.EphemeralFrame)
}

func (b callbackEphemeralBus) Subscribe(ctx context.Context, fn func(string, protocol.EphemeralFrame)) error {
	b.callback <- fn
	<-ctx.Done()
	return nil
}

type blockedEphemeralMembershipStore struct {
	store.Store
	reads atomic.Int64
}

func (s *blockedEphemeralMembershipStore) View(ctx context.Context, _ string, _ func(store.Reader) error) error {
	s.reads.Add(1)
	<-ctx.Done()
	return ctx.Err()
}

func TestRemoteEphemeralCallbackDoesNotWaitForJournal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bus := callbackEphemeralBus{callback: make(chan func(string, protocol.EphemeralFrame), 1)}
		journal := &blockedEphemeralMembershipStore{Store: memstore.New()}
		metrics := sdkmetric.NewManualReader()
		r := newFeedRig(t, func(cfg *Config) {
			cfg.Bus, cfg.Store = bus, journal
			cfg.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics))
		})
		se := &session{ctx: t.Context(), s: r.srv}
		se.ephemeral.Store(true)
		conv := "conversation"
		r.srv.listeners.add(conv, &listener{se: se, ctx: t.Context()})
		deliver := <-bus.callback

		frame := protocol.EphemeralFrame{
			ConversationID: conv, Kind: protocol.EphemeralProgress, Key: "k",
			Data: json.RawMessage(`{"text":"thinking"}`),
		}
		returned := make(chan struct{})
		go func() {
			deliver("remote", frame)
			close(returned)
		}()
		synctest.Wait()
		if got := journal.reads.Load(); got != 1 {
			t.Fatalf("journal reads = %d, want one blocked read", got)
		}
		select {
		case <-returned:
		default:
			t.Fatal("notification callback is blocked by the journal read")
		}
		for range remoteEphemeralQueue + 3 {
			deliver("remote", frame)
		}
		if got := counter(t, metrics, "robotelos.ephemeral.drops", "remote_queue_full"); got != 3 {
			t.Fatalf("overflow drops = %d, want 3", got)
		}
		time.Sleep(ephemeralAuthorizationTimeout)
		synctest.Wait()
		if got := journal.reads.Load(); got != 2 {
			t.Fatalf("journal reads after the deadline = %d, want the next queued read to start", got)
		}
		r.srv.Close()
	})
}

func TestRemovalAndRejoinInOneBatchEndsOnlyTheOldSubscription(t *testing.T) {
	old := unitSub(t, 10, 64*1024)
	old.queue = events(10, 10)
	old.queueBytes = eventSize(old.queue[0])
	renewed := unitSub(t, 14, 64*1024)
	other := unitSub(t, 10, 64*1024)
	other.participant = "par_b"
	feed := &feed{
		pos: 10, members: map[string]bool{"par_a": true, "par_b": true},
		live: map[*subscription]struct{}{old: {}, renewed: {}, other: {}},
	}
	batch := events(11, 14)
	batch[0].Event = protocol.Event{
		Type: protocol.TypeParticipant, StateKey: new("par_a"),
		Content: json.RawMessage(`{"membership":"leave"}`),
	}
	batch[2].Event = protocol.Event{
		Type: protocol.TypeParticipant, StateKey: new("par_a"),
		Content: json.RawMessage(`{"membership":"invite"}`),
	}
	batch[3].Event = protocol.Event{
		Type: protocol.TypeParticipant, StateKey: new("par_a"),
		Content: json.RawMessage(`{"membership":"join"}`),
	}
	feed.distribute(batch, true)
	if !old.removed || old.isLive() || len(queued(old)) != 0 {
		t.Fatal("removal in the batch must end the old subscription and clear its queue")
	}
	if !renewed.isLive() || renewed.removed {
		t.Fatal("subscription authorized after the rejoin was removed")
	}
	if got := queued(other); len(got) != 4 || got[0] != 11 || got[1] != 12 || got[2] != 13 || got[3] != 14 {
		t.Fatalf("unaffected subscription got %v, want [11 12 13 14]", got)
	}
}

func TestRemovedSubscriptionCannotJoinAgainBeforeDraining(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sub := unitSub(t, 13, 64*1024)
		clientConn, serverConn := transport.Pipe()
		t.Cleanup(func() { _ = clientConn.Close(); _ = serverConn.Close() })
		sub.se.conn = serverConn
		sub.se.ctx = t.Context()
		sub.f = &feed{
			ctx: t.Context(),
			pos: 13, members: map[string]bool{"par_a": true},
			live: map[*subscription]struct{}{},
		}
		sub.remove()
		if sub.pull(t.Context()) {
			t.Fatal("removed subscription rejoined the feed")
		}
		raw, err := clientConn.Recv(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var push protocol.Push
		if err := json.Unmarshal(raw, &push); err != nil || push.Push != protocol.PushResnapshot {
			t.Fatalf("got %s, want resnapshot: %v", raw, err)
		}
		if sub.isLive() {
			t.Fatal("removed subscription rejoined the feed")
		}
	})
}

type generationSlowConn struct{ *slowConn }

func (c generationSlowConn) SendGeneration(ctx context.Context, msg []byte, _ bool) error {
	return c.Send(ctx, msg)
}

func TestCanceledSubscriptionDoesNotSendRemainingChunks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sub := unitSub(t, 0, 64*1024)
		sub.se.ctx = t.Context()
		sub.se.s.limits.MaxMessageBytes = 1
		recv, send := transport.Pipe()
		t.Cleanup(func() { _ = recv.Close(); _ = send.Close() })
		conn := newSlowConn(send)
		conn.slow.Store(true)
		sub.se.conn = generationSlowConn{conn}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		complete := make(chan bool, 1)
		go func() { complete <- sub.sendBatch(ctx, events(1, 2), true) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case sent := <-complete:
			if sent || sub.sent != 0 {
				t.Fatalf("canceled batch result = %t at position %d", sent, sub.sent)
			}
		default:
			close(conn.release)
			t.Fatal("canceled subscription did not leave its blocked send")
		}
	})
}

func TestEndedSubscriptionReleasesItsRegistrySlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		se := &session{s: r.srv, ctx: store.WithAccount(t.Context(), "acct"), subs: map[string]*subscriptionGeneration{}}
		se.startSub("missing", 0, 0, false)
		synctest.Wait()
		se.mu.Lock()
		n := len(se.subs)
		se.mu.Unlock()
		if n != 0 {
			t.Fatalf("ended subscription still holds %d registry slots", n)
		}
	})
}

func TestBindingWithoutGenerationSupportKeepsAdmittedWriteAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sub := unitSub(t, 0, 64*1024)
		sub.se.ctx = t.Context()
		sub.se.s.limits.MaxMessageBytes = 1
		recv, send := transport.Pipe()
		t.Cleanup(func() { _ = recv.Close(); _ = send.Close() })
		conn := newSlowConn(send)
		conn.slow.Store(true)
		sub.se.conn = conn

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		complete := make(chan bool, 1)
		go func() { complete <- sub.sendBatch(ctx, events(1, 2), true) }()
		synctest.Wait()
		cancel()
		close(conn.release)
		if sent := <-complete; sent || sub.sent != 1 {
			t.Fatalf("batch result = %t at position %d, want the admitted chunk only", sent, sub.sent)
		}
		if err := sub.se.send(protocol.Push{Push: protocol.PushResnapshot}); err != nil {
			t.Fatalf("another session write failed: %v", err)
		}
	})
}

type replacementReplyConn struct {
	transport.Conn
	old     context.Context
	retired chan bool
}

func (c replacementReplyConn) Send(ctx context.Context, msg []byte) error {
	var env protocol.Envelope
	if json.Unmarshal(msg, &env) == nil && env.ID == "replace" {
		c.retired <- c.old.Err() != nil
	}
	return c.Conn.Send(ctx, msg)
}

func TestReplacementRetiresOldGenerationBeforeReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		owner := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
		conv := r.conversation(r.dial(owner))
		recv, send := transport.Pipe()
		t.Cleanup(func() { _ = recv.Close(); _ = send.Close() })
		oldCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		old := &subscriptionGeneration{cancel: cancel}
		retired := make(chan bool, 1)
		se := &session{
			s: r.srv, ctx: t.Context(), p: owner,
			conn: replacementReplyConn{Conn: send, old: oldCtx, retired: retired},
			subs: map[string]*subscriptionGeneration{conv: old},
		}
		body, err := json.Marshal(protocol.SubscribeRequest{ConversationID: conv})
		if err != nil {
			t.Fatal(err)
		}
		if err := se.subscribe(protocol.Envelope{ID: "replace", Body: body}); err != nil {
			t.Fatal(err)
		}
		if !<-retired {
			t.Fatal("replacement reply was admitted before retiring the old generation")
		}

		// Model cleanup of the old pump after the replacement is registered.
		se.stopSub(conv, old)
		synctest.Wait()
		li := r.srv.listeners.snapshot(conv)
		if len(li) != 1 {
			t.Fatalf("replacement listeners = %d, want one", len(li))
		}
		if err := se.unsubscribe(protocol.Envelope{ID: "unsubscribe", Body: body}); err != nil {
			t.Fatal(err)
		}
		if li[0].ctx.Err() == nil {
			t.Fatal("unsubscribe did not cancel the replacement")
		}
		synctest.Wait()
		if got := len(r.srv.listeners.snapshot(conv)); got != 0 {
			t.Fatalf("listeners after unsubscribe = %d", got)
		}
	})
}

type terminalRecordingConn struct {
	transport.Conn
	terminal bool
}

func (c *terminalRecordingConn) SendGeneration(_ context.Context, _ []byte, terminal bool) error {
	c.terminal = terminal
	return nil
}

func TestResnapshotUsesTerminalWrite(t *testing.T) {
	sub := unitSub(t, 0, 64*1024)
	sub.se.ctx = t.Context()
	conn := &terminalRecordingConn{}
	sub.se.conn = conn
	sub.resnapshot(t.Context())
	if !conn.terminal {
		t.Fatal("resnapshot did not request a terminal write")
	}
}

func TestLiveSubscriptionsReacquireOneFeedAfterItStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		ctx := t.Context()
		p := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
		owner := r.dial(p)
		conv := r.conversation(owner)
		var following []*follower
		for range 2 {
			sub, err := r.dial(p).Subscribe(ctx, conv, nil)
			if err != nil {
				t.Fatal(err)
			}
			following = append(following, follow(ctx, sub))
		}
		synctest.Wait()
		first := r.srv.feedOf(conv)
		if first == nil || r.liveSubscriptions(conv) != 2 {
			t.Fatal("both subscriptions must be sharing the original feed")
		}

		first.cancel()
		synctest.Wait()
		second := r.srv.feedOf(conv)
		if second == nil || second == first || r.liveSubscriptions(conv) != 2 {
			t.Fatal("both subscriptions must rejoin a single fresh feed")
		}
		if _, err := owner.SendText(ctx, conv, "after-feed-stop", "hello"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		for _, reader := range following {
			if got := reader.count(); got != 1 {
				t.Fatalf("got %d frames after recovery, want one", got)
			}
		}
	})
}

type feedStartupFault struct {
	store.Store
	armed atomic.Bool
	views atomic.Int64
	err   error
}

func (s *feedStartupFault) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	if s.armed.Load() && s.views.Add(1) == 2 {
		if s.err != nil {
			return s.err
		}
		<-ctx.Done()
		return ctx.Err()
	}
	return s.Store.View(ctx, id, fn)
}

func TestUnsubscribeReleasesFeedReferenceDuringStartup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		startup := &feedStartupFault{Store: memstore.New()}
		r := newFeedRig(t, func(c *Config) { c.Store = startup })
		ctx := t.Context()
		p := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
		conv := r.conversation(r.dial(p))
		c := r.dial(p)
		startup.armed.Store(true)
		if _, err := c.Subscribe(ctx, conv, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := r.srv.feedRefs(conv); got != 1 {
			t.Fatalf("starting feed references = %d, want one", got)
		}
		if err := c.Unsubscribe(ctx, conv); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := r.srv.feedRefs(conv); got != 0 {
			t.Fatalf("canceled subscription kept %d starting feed references", got)
		}
	})
}

type blockedFeedMembers struct {
	store.Store
	id   string
	gate <-chan struct{}
}

func (s *blockedFeedMembers) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	return s.Store.View(ctx, id, func(r store.Reader) error {
		if id == s.id {
			r = gatedMemberReader{Reader: r, gate: s.gate}
		}
		return fn(r)
	})
}

type gatedMemberReader struct {
	store.Reader
	gate <-chan struct{}
}

func (r gatedMemberReader) Members() map[string]store.Member {
	<-r.gate
	return r.Reader.Members()
}

func TestFeedMemberReadDoesNotBlockOtherAcquisitions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		st := &blockedFeedMembers{Store: memstore.New(), gate: gate}
		r := newFeedRig(t, func(c *Config) { c.Store = st })
		defer close(gate)
		owner := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		blocked, other := r.conversation(owner), r.conversation(owner)
		st.id = blocked

		acquire := func(ctx context.Context, id string) <-chan error {
			result := make(chan error, 1)
			go func() {
				f, err := r.srv.acquireFeed(ctx, id)
				if f != nil {
					r.srv.releaseFeed(f)
				}
				result <- err
			}()
			return result
		}

		_ = acquire(t.Context(), blocked)
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		canceled := acquire(ctx, blocked)
		synctest.Wait()
		cancel()
		active := acquire(t.Context(), other)
		synctest.Wait()
		select {
		case err := <-canceled:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled acquire: %v", err)
			}
		default:
			t.Error("canceled acquire is stuck behind the member read")
		}
		select {
		case err := <-active:
			if err != nil {
				t.Fatalf("unrelated acquire: %v", err)
			}
		default:
			t.Error("unrelated acquire is stuck behind the member read")
		}
	})
}

func TestPullingSubscriptionReacquiresStoppedFeedWithoutCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newFeedRig(t, nil)
		ctx := t.Context()
		p := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
		conv := r.conversation(r.dial(p))
		first, err := r.srv.acquireFeed(ctx, conv)
		if err != nil {
			t.Fatal(err)
		}
		defer r.srv.releaseFeed(first)
		first.mu.Lock()
		first.pos++ // model a feed ahead of this subscription to keep it in pull
		first.mu.Unlock()

		if _, err := r.dial(p).Subscribe(ctx, conv, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if r.srv.feedRefs(conv) != 2 || r.liveSubscriptions(conv) != 0 {
			t.Fatal("subscription must be pulling with a reference to the original feed")
		}

		first.cancel()
		synctest.Wait()
		if next := r.srv.feedOf(conv); next == nil || next == first || r.liveSubscriptions(conv) != 1 {
			t.Fatal("pulling subscription did not wake and join a replacement feed")
		}
	})
}

func TestFeedRetriesTransientStartupError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &feedStartupFault{Store: memstore.New(), err: errors.New("temporary view failure")}
		r := newFeedRig(t, func(c *Config) { c.Store = st })
		p := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
		conv := r.conversation(r.dial(p))
		c := r.dial(p)
		st.armed.Store(true)
		if _, err := c.Subscribe(t.Context(), conv, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		first := r.srv.feedOf(conv)
		if first == nil || r.srv.feedRefs(conv) != 1 {
			t.Fatal("startup failure discarded the shared feed")
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if r.srv.feedOf(conv) != first || r.liveSubscriptions(conv) != 1 {
			t.Fatal("subscription did not join the original feed after startup recovered")
		}
	})
}
