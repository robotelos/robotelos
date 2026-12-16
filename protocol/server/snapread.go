// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"sync"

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

// snapKey names one shared read: a conversation as one account sees it. Subscribes of
// different accounts never share a read, so the result of one account's read is never
// handed to a caller of another.
type snapKey struct {
	account      string
	conversation string
}

// snapFlight groups subscribes that arrive during the same conversation read.
// The first caller uses its own snapshot. The waiting callers share a fresh read
// started after their cohort closes, so its membership view cannot predate any
// of their requests. A read that was already running may predate a revocation.
type snapFlight struct {
	mu     sync.Mutex
	calls  map[snapKey]*snapQueue
	closed bool
	wg     sync.WaitGroup
}

type snapQueue struct {
	pending *snapCall
}

type snapCall struct {
	done    chan struct{}
	waiters int // protected by snapFlight.mu
	res     *snapRead
	err     error
}

func (f *snapFlight) do(ctx context.Context, key snapKey, fn func() (*snapRead, error)) (*snapRead, error) {
	f.mu.Lock()
	if err := ctx.Err(); err != nil {
		f.mu.Unlock()
		return nil, err
	}
	if f.closed {
		f.mu.Unlock()
		return nil, context.Canceled
	}
	if f.calls == nil {
		f.calls = map[snapKey]*snapQueue{}
	}
	queue := f.calls[key]
	var call *snapCall
	if queue == nil {
		queue = &snapQueue{}
		call = &snapCall{done: make(chan struct{})}
		f.calls[key] = queue
		f.wg.Add(1)
		go f.run(key, queue, call, fn)
	} else {
		if queue.pending == nil {
			queue.pending = &snapCall{done: make(chan struct{})}
		}
		call = queue.pending
	}
	call.waiters++
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		call.waiters--
		f.mu.Unlock()
	}()
	select {
	case <-call.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return call.res, call.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// run seals each cohort before starting its read and keeps one worker registered
// for the conversation. Requests arriving during a read accumulate in the next cohort.
func (f *snapFlight) run(key snapKey, queue *snapQueue, call *snapCall, fn func() (*snapRead, error)) {
	defer f.wg.Done()
	for {
		call.res, call.err = fn()
		close(call.done)

		f.mu.Lock()
		call, queue.pending = queue.pending, nil
		if f.closed || call == nil || call.waiters == 0 {
			delete(f.calls, key)
			if f.closed && call != nil {
				call.err = context.Canceled
				close(call.done)
			}
			f.mu.Unlock()
			return
		}
		f.mu.Unlock()
	}
}

// close waits for workers after their server-owned read context is canceled.
func (f *snapFlight) close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	f.wg.Wait()
}

func (f *snapFlight) waiting(key snapKey) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if q := f.calls[key]; q != nil && q.pending != nil {
		return q.pending.waiters
	}
	return 0
}
