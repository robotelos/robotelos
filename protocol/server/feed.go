// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// The feed is the one reader of a conversation in this process. Without it every subscription
// read the journal itself for every event, twice, so a committed event cost two reads per
// follower. Now a goroutine reads each batch of events once and hands it to every subscription
// that follows the conversation here; a subscription reads the journal itself only while it is
// behind. Design and the invariants that the code keeps: docs/architecture/realtime-delivery-design.md,
// section 10.

const (
	feedFetch           = 100  // events the feed, and a pulling subscription, read at a time
	feedMaxQueuedEvents = 4096 // events one subscription may have waiting, besides the byte bound
)

// feed reads one conversation for all its subscriptions in this process.
type feed struct {
	s      *Server
	convID string
	ctx    context.Context
	cancel context.CancelFunc

	ready chan struct{} // closed when the feed has read its starting position
	err   error         // why it could not start; valid after ready is closed

	mu      sync.Mutex
	pos     uint64                     // the sequence the feed has read and offered up to
	atHead  bool                       // the last batch reached the head of the journal
	members map[string]bool            // participant id to "has joined", as of pos
	live    map[*subscription]struct{} // subscriptions that take their frames from the feed
	subs    map[*subscription]struct{} // all subscriptions, including pull-mode catch-up

	// Kept by the server's registry, under Server.feedMu.
	refs int
	gen  int // changes whenever refs does, so that a late teardown timer can tell it is stale
}

// acquireFeed returns the feed of a conversation, creating it for the first subscription, and counts
// the caller as a user. Every acquire is paired with a releaseFeed.
func (s *Server) acquireFeed(ctx context.Context, convID string) (*feed, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.feedMu.Lock()
	if s.feedsClosed {
		s.feedMu.Unlock()
		return nil, context.Canceled
	}
	f := s.feeds[convID]
	if f == nil || f.isStopped() {
		f = &feed{s: s, convID: convID, ready: make(chan struct{}), live: map[*subscription]struct{}{}, subs: map[*subscription]struct{}{}}
		f.ctx, f.cancel = context.WithCancel(s.ctx)
		if s.feeds == nil {
			s.feeds = map[string]*feed{}
		}
		s.feeds[convID] = f
		s.wg.Add(1) // under feedMu, before Close can prevent new feeds
		go f.run()
	}
	f.refs++
	f.gen++
	s.feedMu.Unlock()

	select {
	case <-f.ready:
		if f.err == nil && ctx.Err() == nil {
			return f, nil
		}
		s.releaseFeed(f)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, f.err
	case <-ctx.Done():
		s.releaseFeed(f)
		return nil, ctx.Err()
	}
}

// releaseFeed gives back a reference. The last one starts the linger after which the feed is stopped.
func (s *Server) releaseFeed(f *feed) {
	s.feedMu.Lock()
	f.refs--
	f.gen++
	if f.refs > 0 || s.feeds[f.convID] != f {
		s.feedMu.Unlock()
		return
	}
	gen := f.gen
	s.feedMu.Unlock()
	time.AfterFunc(s.feedLinger, func() {
		s.feedMu.Lock()
		stale := f.refs > 0 || f.gen != gen
		if !stale && s.feeds[f.convID] == f {
			delete(s.feeds, f.convID)
		}
		s.feedMu.Unlock()
		if !stale {
			f.cancel()
		}
	})
}

func (f *feed) isStopped() bool {
	return f.ctx.Err() != nil
}

// register adds a subscription before it starts catching up. Pulling
// subscriptions must also see membership revocations so a leave committed
// after their membership snapshot can cancel the unsent batch.
func (f *feed) register(sub *subscription) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isStopped() {
		return false
	}
	// Do not gate registration on the feed's membership projection: it can be
	// behind a committed leave/rejoin. The pull path checks the journal before
	// sending; registering ensures a later feed-observed leave can fence it.
	sub.mu.Lock()
	removed := sub.removed
	sub.mu.Unlock()
	if removed {
		return false
	}
	if f.subs == nil {
		f.subs = make(map[*subscription]struct{})
	}
	f.subs[sub] = struct{}{}
	return true
}

// isMember reports the membership projection at the feed's current position.
func (f *feed) isMember(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.members[id]
}

// run reads the starting position, then follows the journal until it is stopped.
func (f *feed) run() {
	s := f.s
	defer s.wg.Done()
	defer f.finish()
	var pos uint64
	for attempt := 1; ; attempt++ {
		var members map[string]bool
		err := s.store.View(store.AsSystem(f.ctx), f.convID, func(r store.Reader) error {
			pos = r.Head()
			members = make(map[string]bool)
			for id, m := range r.Members() {
				members[id] = m.Membership == "join"
			}
			return nil
		})
		if err == nil {
			f.mu.Lock()
			f.pos, f.atHead, f.members = pos, true, members
			f.mu.Unlock()
			break
		}
		if errors.Is(err, store.ErrNotFound) || !sleepCtx(f.ctx, s.backoff(attempt)) {
			f.err = err
			close(f.ready)
			return
		}
	}
	s.metrics.Gauge(f.ctx, s.metrics.FeedsActive, 1)
	defer s.metrics.Gauge(context.Background(), s.metrics.FeedsActive, -1)
	close(f.ready)

	// A store that wakes by notification is told which conversation this process waits for, for as long
	// as the feed lives, so the listening does not change between two waits.
	if in, ok := s.store.(store.Interest); ok {
		if release, err := in.Watch(f.ctx, f.convID); err == nil {
			defer release()
		}
	}

	failures := 0
	for f.ctx.Err() == nil {
		var batch []store.StoredEvent
		err := s.store.Wait(store.AsSystem(f.ctx), f.convID, pos)
		if err == nil {
			err = s.store.View(store.AsSystem(f.ctx), f.convID, func(r store.Reader) error {
				batch = r.Range(pos, feedFetch)
				return nil
			})
		}
		if err != nil {
			if f.ctx.Err() != nil || errors.Is(err, store.ErrNotFound) {
				return
			}
			// The store failed for a moment: wait as the workers do, then ask again. The subscriptions
			// keep what they have and receive the rest when the store is back.
			failures++
			s.log.Warn("feed: store failure; retrying", "conversation", f.convID, "failures", failures, "error", err)
			if !sleepCtx(f.ctx, s.backoff(failures)) {
				return
			}
			continue
		}
		failures = 0
		if len(batch) == 0 {
			continue
		}
		f.distribute(batch, len(batch) < feedFetch)
		pos = batch[len(batch)-1].Seq
	}
}

// finish ends the feed: its subscriptions go back to reading the journal themselves, and it leaves
// the registry if it is still there.
func (f *feed) finish() {
	f.cancel()
	f.mu.Lock()
	subs := f.subs
	if subs == nil {
		subs = make(map[*subscription]struct{}, len(f.live))
	}
	for sub := range f.live {
		subs[sub] = struct{}{}
	}
	f.subs = map[*subscription]struct{}{}
	f.live = map[*subscription]struct{}{}
	f.mu.Unlock()
	for sub := range subs {
		sub.leaveLive("stopped")
	}
	f.s.feedMu.Lock()
	if f.s.feeds[f.convID] == f {
		delete(f.s.feeds, f.convID)
	}
	f.s.feedMu.Unlock()
}

// distribute applies a batch and offers it to live subscriptions. A removal ends the subscription,
// live or catching up, even if the participant rejoins in the same batch: it gets no further unsent
// frames, including the unsent portion of a batch it read while catching up. A frame already handed
// to a non-cancellable transport operation may still complete.
//
// Only a removal beyond the position at which the participant was last read as a member counts. The
// feed can be behind the journal, so that its projection does not know a member who has joined since:
// that the projection says "not a member" is no evidence of a removal.
func (f *feed) distribute(batch []store.StoredEvent, reachedHead bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var removals map[string]uint64
	for _, st := range batch {
		if st.Event.Type != protocol.TypeParticipant || st.Event.StateKey == nil {
			continue
		}
		var pc protocol.ParticipantContent
		if json.Unmarshal(st.Event.Content, &pc) == nil { // the store's projection ignores the same
			id := *st.Event.StateKey
			f.members[id] = pc.Membership == "join"
			if !f.members[id] { // whatever is not "join" takes the membership away
				if removals == nil {
					removals = make(map[string]uint64)
				}
				removals[id] = st.Seq
			}
		}
	}
	f.pos, f.atHead = batch[len(batch)-1].Seq, reachedHead
	for sub := range f.subs {
		if removedAt := removals[sub.participant]; removedAt != 0 && sub.hasUnseenRemoval(removedAt) {
			delete(f.subs, sub)
			delete(f.live, sub)
			sub.remove()
		}
	}
	for sub := range f.live {
		if removedAt := removals[sub.participant]; removedAt != 0 && sub.hasUnseenRemoval(removedAt) {
			delete(f.live, sub)
			delete(f.subs, sub)
			sub.remove()
			continue
		}
		if !sub.offer(batch, reachedHead) {
			delete(f.live, sub)
		}
	}
}

// tryJoin makes sub a live subscription if it has caught up with the feed: it holds nothing queued
// and has sent everything up to sent, which is at or beyond the feed's position. Under the lock that
// distribute also takes, so an event is either in what the subscription has read or in a batch that
// is offered to it afterwards.
func (f *feed) tryJoin(sub *subscription, sent uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isStopped() || sent < f.pos || !f.members[sub.participant] {
		return false
	}
	sub.mu.Lock()
	if sub.removed {
		sub.mu.Unlock()
		return false
	}
	sub.live, sub.qtail, sub.queue, sub.queueBytes, sub.atHead = true, sent, nil, 0, f.atHead
	sub.mu.Unlock()
	f.live[sub] = struct{}{}
	return true
}

// leave takes sub out of the feed's catch-up and live sets.
func (f *feed) leave(sub *subscription) {
	f.mu.Lock()
	delete(f.live, sub)
	delete(f.subs, sub)
	f.mu.Unlock()
}

// sleepCtx waits for d or until ctx ends, and reports whether ctx is still alive.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
