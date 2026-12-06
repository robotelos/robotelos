// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// listener is one live subscription of one session to one conversation. It exists while
// the subscription's pump runs, so it is exactly "someone is listening here".
type listener struct {
	se  *session
	ctx context.Context
	// out holds frames for the client. A client that reads slowly loses frames here; it
	// never holds up delivery to the others. A single writer sends them.
	out  chan []byte
	once sync.Once
}

// ephemeralQueue is how many frames wait for one client.
const ephemeralQueue = 32

// enqueue hands a frame to the client's writer without blocking; it reports false when
// the queue is full and the frame was dropped.
func (li *listener) enqueue(body []byte) bool {
	li.once.Do(func() {
		li.out = make(chan []byte, ephemeralQueue)
		go func() {
			for {
				select {
				case b := <-li.out:
					_ = li.se.sendContext(li.ctx, protocol.Push{Push: protocol.PushEphemeral, Body: b}, false)
				case <-li.ctx.Done():
					return
				}
			}
		}()
	})
	select {
	case li.out <- body:
		return true
	default:
		return false
	}
}

// listeners are the live subscriptions of this process, by conversation.
type listeners struct {
	mu   sync.Mutex
	byID map[string]map[*listener]struct{}
}

func (l *listeners) add(convID string, li *listener) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byID == nil {
		l.byID = map[string]map[*listener]struct{}{}
	}
	if l.byID[convID] == nil {
		l.byID[convID] = map[*listener]struct{}{}
	}
	l.byID[convID][li] = struct{}{}
}

func (l *listeners) remove(convID string, li *listener) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.byID[convID], li)
	if len(l.byID[convID]) == 0 {
		delete(l.byID, convID)
	}
}

func (l *listeners) snapshot(convID string) []*listener {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]*listener, 0, len(l.byID[convID]))
	for li := range l.byID[convID] {
		out = append(out, li)
	}
	return out
}

// HasListeners reports whether a client of this process is subscribed to the conversation
// and asked for ephemeral frames. It says nothing about other server processes.
func (s *Server) HasListeners(convID string) bool {
	return s.ListenerCount(convID) > 0
}

// ListenerCount is how many clients of this process are subscribed to the conversation and
// asked for ephemeral frames. Like HasListeners, it says nothing about other processes.
func (s *Server) ListenerCount(convID string) int {
	n := 0
	for _, li := range s.listeners.snapshot(convID) {
		if li.se.ephemeral.Load() && li.ctx.Err() == nil {
			n++
		}
	}
	return n
}

// PublishEphemeral delivers a live frame to the clients subscribed to the conversation
// that asked for ephemeral frames and are still members of it, and publishes it on the
// bus so that the other server processes deliver it to theirs. It returns how many
// clients of this process received it. The frame is never stored: a client that connects
// later does not see it.
//
// The producer writes the text once; every client gets the same frame, in whichever
// process it is connected. Delivery is best effort and at most once.
func (s *Server) PublishEphemeral(ctx context.Context, f protocol.EphemeralFrame) (int, error) {
	if err := f.Validate(); err != nil {
		return 0, err
	}
	delivered := s.deliverLocal(ctx, f)
	if s.bus != nil {
		if err := s.bus.Publish(ctx, s.workerID, f); err != nil {
			return delivered, fmt.Errorf("server: publish ephemeral frame: %w", err)
		}
	}
	return delivered, nil
}

// deliverLocal sends the frame to the matching clients of this process.
func (s *Server) deliverLocal(ctx context.Context, f protocol.EphemeralFrame) int {
	body, err := json.Marshal(f)
	if err != nil {
		return 0
	}
	var cands []*listener
	for _, li := range s.listeners.snapshot(f.ConversationID) {
		if li.se.ephemeral.Load() && li.ctx.Err() == nil {
			cands = append(cands, li)
		}
	}
	if len(cands) == 0 {
		return 0
	}
	// Membership comes from the conversation's feed, which follows the participant events: no read
	// at all per frame. It is as of the feed's position, a read of one batch behind the head. Without
	// a feed (a subscription that has not got one yet) one read per frame, not one per client.
	member := make([]bool, len(cands))
	if isMember, ok := s.liveMembership(f.ConversationID); ok {
		for i, li := range cands {
			member[i] = isMember(li.se.p.ID)
		}
	} else if err := s.store.View(ctx, f.ConversationID, func(r store.Reader) error {
		for i, li := range cands {
			member[i] = li.se.requireMember(r) == nil
		}
		return nil
	}); err != nil {
		return 0
	}
	delivered := 0
	for i, li := range cands {
		if member[i] && li.enqueue(body) {
			delivered++
		}
	}
	return delivered
}

// runBus delivers the frames other processes publish to the clients of this one. It
// ignores the frames this process published itself: they were delivered directly.
func (s *Server) runBus() {
	defer s.wg.Done()
	_ = s.bus.Subscribe(s.ctx, func(origin string, f protocol.EphemeralFrame) {
		if origin == s.workerID || f.Validate() != nil {
			return
		}
		s.deliverLocal(s.ctx, f)
	})
}

// Listening reports whether anybody listens to the conversation, in any process when a
// Presence is configured, and only in this process otherwise. A producer asks before it
// spends a model call on text nobody would read.
func (s *Server) Listening(ctx context.Context, convID string) (bool, error) {
	if s.presence == nil {
		return s.HasListeners(convID), nil
	}
	account, err := s.homeAccount(ctx, convID)
	if err != nil {
		return false, err
	}
	return anyEphemeral(ctx, s.presence, account, convID)
}

func anyEphemeral(ctx context.Context, p store.Presence, account, convID string) (bool, error) {
	ls, err := p.Listeners(ctx, account, convID)
	if err != nil {
		return false, fmt.Errorf("server: read presence: %w", err)
	}
	for _, l := range ls {
		if l.Ephemeral {
			return true, nil
		}
	}
	return false, nil
}

// homeAccount reads the conversation's home account.
func (s *Server) homeAccount(ctx context.Context, convID string) (string, error) {
	var account string
	err := s.store.View(ctx, convID, func(r store.Reader) error {
		ev, ok := r.Latest(protocol.TypeConversation, "")
		if !ok {
			return errors.New("the conversation has no conversation event")
		}
		var c protocol.ConversationContent
		if err := json.Unmarshal(ev.Event.Content, &c); err != nil {
			return fmt.Errorf("read the conversation event: %w", err)
		}
		account = c.HomeAccount
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("server: home account of %s: %w", convID, err)
	}
	if account == "" {
		return "", fmt.Errorf("server: %s has no home account", convID)
	}
	return account, nil
}

// holdListener makes this connection a listener of the conversation for as long as ctx
// lives. In this order: it tells an interest bus it wants the conversation's frames, then
// records the listener in the shared presence, and when the subscription ends it removes
// the record and the interest. Interest comes first, so that a producer that sees the
// listener in the presence cannot publish before the process is ready to receive.
func (s *Server) holdListener(ctx context.Context, se *session, convID string) {
	if ib, ok := s.bus.(store.InterestBus); ok {
		release, err := ib.Watch(ctx, convID)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("ephemeral bus: interest not registered", "conversation", convID, "error", err)
			}
			return
		}
		defer release()
	}
	if s.presence == nil {
		<-ctx.Done()
		return
	}
	account, err := s.homeAccount(ctx, convID)
	if err != nil {
		s.log.Warn("presence: not recorded", "conversation", convID, "error", err)
		<-ctx.Done()
		return
	}
	l := store.Listener{AccountID: account, ConversationID: convID, ConnectionID: se.connID, ClientKind: se.clientKind, Ephemeral: true}
	if err := s.presence.Touch(ctx, l, s.presenceLease); err != nil && ctx.Err() == nil {
		s.log.Warn("presence: record failed", "conversation", convID, "error", err)
	}
	key := presenceKey{convID, se.connID}
	s.live.mu.Lock()
	if s.live.rows == nil {
		s.live.rows = map[presenceKey]store.Listener{}
	}
	s.live.rows[key] = l
	s.live.mu.Unlock()

	<-ctx.Done()

	s.live.mu.Lock()
	delete(s.live.rows, key)
	s.live.mu.Unlock()
	_ = s.presence.Leave(context.WithoutCancel(ctx), account, convID, se.connID)
}

type presenceKey struct{ conversation, connection string }

// liveListeners are the listeners this process keeps in the shared presence.
type liveListeners struct {
	mu   sync.Mutex
	rows map[presenceKey]store.Listener
}

// keepPresence renews every live listener with one call per interval, instead of one call
// per subscription. The interval is two fifths of the lease, so a renewal can fail once and
// the next one still arrives in time.
func (s *Server) keepPresence() {
	defer s.wg.Done()
	t := time.NewTicker(s.presenceLease * 2 / 5)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		s.live.mu.Lock()
		ls := make([]store.Listener, 0, len(s.live.rows))
		for _, l := range s.live.rows {
			ls = append(ls, l)
		}
		s.live.mu.Unlock()
		if len(ls) == 0 {
			continue
		}
		if err := s.presence.TouchBatch(s.ctx, ls, s.presenceLease); err != nil && s.ctx.Err() == nil {
			s.log.Warn("presence: renewal failed", "listeners", len(ls), "error", err)
		}
	}
}

// EphemeralPublisher is what a process without a protocol server uses to produce
// ephemeral frames: the engine. It asks the shared presence whether anybody listens and
// publishes on the shared bus; the servers deliver.
type EphemeralPublisher struct {
	Presence store.Presence
	Bus      store.EphemeralBus
	// Origin names the producer on the bus. No server delivers frames of its own origin
	// twice, so a producer that is not a server leaves it empty or names itself.
	Origin string
}

// Listening reports whether any client listens to the conversation of the account.
func (p EphemeralPublisher) Listening(ctx context.Context, accountID, convID string) (bool, error) {
	return anyEphemeral(ctx, p.Presence, accountID, convID)
}

// Publish validates the frame and puts it on the bus.
func (p EphemeralPublisher) Publish(ctx context.Context, f protocol.EphemeralFrame) error {
	if err := f.Validate(); err != nil {
		return err
	}
	if err := p.Bus.Publish(ctx, p.Origin, f); err != nil {
		return fmt.Errorf("server: publish ephemeral frame: %w", err)
	}
	return nil
}
