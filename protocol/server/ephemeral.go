// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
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
	// The journal view is the admission point for this frame. A live feed
	// can trail a committed membership change, even if it was at head.
	// Share the fresh view across all local recipients.
	readCtx, cancel := context.WithTimeout(ctx, ephemeralAuthorizationTimeout)
	defer cancel()
	var members map[string]store.Member
	if err := s.store.View(store.AsSystem(readCtx), f.ConversationID, func(r store.Reader) error {
		members = r.Members()
		return nil
	}); err != nil || readCtx.Err() != nil {
		s.metrics.Count(ctx, s.metrics.EphemeralDrops, 1, attr(telemetry.KeyReason, "membership_unavailable"))
		return 0
	}
	delivered := 0
	for _, li := range cands {
		if members[li.se.p.ID].Membership == "join" && li.ctx.Err() == nil && li.enqueue(body) {
			delivered++
		}
	}
	return delivered
}

const (
	remoteEphemeralQueue          = 32
	remoteEphemeralFrameBytes     = 8 * 1024
	ephemeralAuthorizationTimeout = time.Second
)

// runBus hands remote frames to one bounded worker. The bus callback may run on
// the PostgreSQL listener that also wakes durable journal readers.
func (s *Server) runBus() {
	defer s.wg.Done()
	ctx, cancel := context.WithCancel(s.ctx)
	queue := make(chan protocol.EphemeralFrame, remoteEphemeralQueue)
	// Some buses keep the callback registered on a shared listener after
	// Subscribe returns. Give it a detachable reference to the queue.
	var handoffMu sync.Mutex
	handoff := queue
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case frame := <-queue:
				if frame.Validate() == nil {
					s.deliverLocal(ctx, frame)
				}
			}
		}
	}()
	defer func() {
		cancel()
		handoffMu.Lock()
		handoff = nil
		handoffMu.Unlock()
		<-done
	}()
	workerID, metrics := s.workerID, s.metrics
	_ = s.bus.Subscribe(ctx, func(origin string, f protocol.EphemeralFrame) {
		if origin == workerID || ctx.Err() != nil {
			return
		}
		if len(f.ConversationID)+len(f.Kind)+len(f.Key)+len(f.Data) > remoteEphemeralFrameBytes {
			metrics.Count(ctx, metrics.EphemeralDrops, 1, attr(telemetry.KeyReason, "remote_frame_size"))
			return
		}
		f.Data = bytes.Clone(f.Data)
		handoffMu.Lock()
		if handoff == nil {
			handoffMu.Unlock()
			return
		}
		dropped := false
		select {
		case handoff <- f:
		default:
			dropped = true
		}
		handoffMu.Unlock()
		if dropped {
			metrics.Count(ctx, metrics.EphemeralDrops, 1, attr(telemetry.KeyReason, "remote_queue_full"))
		}
	})
}

// Listening reports whether anybody listens to the conversation, in any process when a
// Presence is configured, and only in this process otherwise. A producer asks before it
// spends a model call on text nobody would read.
func (s *Server) Listening(ctx context.Context, convID string) (bool, error) {
	if s.presence == nil {
		return s.HasListeners(convID), nil
	}
	account, err := s.homeAccount(store.AsSystem(ctx), convID)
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
	// The subscribe that started this listener reached the conversation in the principal's
	// account, so that account is the conversation's home account.
	l := store.Listener{AccountID: se.p.Account, ConversationID: convID, ConnectionID: se.connID, ClientKind: se.clientKind, Ephemeral: true}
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
	_ = s.presence.Leave(context.WithoutCancel(ctx), l.AccountID, convID, se.connID)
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
