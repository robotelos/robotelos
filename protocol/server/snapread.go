// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/robotelos/robotelos/protocol/server/store"
)

// snapRead is what a subscribe needs to know about a conversation: its head, its members, its state
// and the tail of its timeline, all as of one read.
type snapRead struct {
	head        uint64
	members     map[string]store.Member
	state       []store.StoredEvent
	tail        []store.StoredEvent
	olderBefore uint64
}

func (d *snapRead) isMember(id string) bool {
	m, ok := d.members[id]
	return ok && m.Membership == "join"
}

// readSnap reads the conversation once, as of now.
func (s *Server) readSnap(ctx context.Context, convID string) (*snapRead, error) {
	var d *snapRead
	err := s.store.View(ctx, convID, func(r store.Reader) error {
		d = snapReadOf(r, s.limits.PageSize)
		return nil
	})
	return d, err
}

func snapReadOf(r store.Reader, pageSize int) *snapRead {
	d := &snapRead{head: r.Head(), members: r.Members(), state: r.State()}
	d.tail, d.olderBefore = r.TimelineTail(pageSize)
	return d
}

// snapFlight lets the subscribes that arrive while a read of a conversation is under way use its
// result instead of reading the conversation again. After a restart every client resubscribes at
// once, and a conversation with many followers is read once for all of them, not once for each.
//
// A result is only as new as the start of the read it came from. A subscribe that arrives later can
// use it to be given a snapshot, which is true as of its cursor and followed by the frames after it.
// What it cannot use is a refusal: a person who joined after the read began would be told that they
// are not a member. The caller therefore reads again when a shared result says no.
type snapFlight struct {
	mu    sync.Mutex
	calls map[string]*snapCall
}

type snapCall struct {
	done    chan struct{}
	res     *snapRead
	err     error
	waiters atomic.Int64
}

// do returns the result of a read of the conversation. The first caller runs fn; callers that arrive
// before it ends wait for its result, and shared is true for them.
func (f *snapFlight) do(ctx context.Context, convID string, fn func() (*snapRead, error)) (res *snapRead, shared bool, err error) {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]*snapCall{}
	}
	if c, ok := f.calls[convID]; ok {
		c.waiters.Add(1)
		f.mu.Unlock()
		defer c.waiters.Add(-1)
		select {
		case <-c.done:
			return c.res, true, c.err
		case <-ctx.Done():
			return nil, true, ctx.Err()
		}
	}
	c := &snapCall{done: make(chan struct{})}
	f.calls[convID] = c
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		delete(f.calls, convID)
		f.mu.Unlock()
		close(c.done)
	}()
	c.res, c.err = fn()
	return c.res, false, c.err
}

// waiting is how many callers wait for the read of the conversation that is under way.
func (f *snapFlight) waiting(convID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.calls[convID]; ok {
		return int(c.waiters.Load())
	}
	return 0
}
