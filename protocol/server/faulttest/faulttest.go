// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package faulttest checks that a store survives the failures a durable
// service meets. It is the fault-injection companion of storetest: call Run with
// a factory for your store and it runs a real server on that store, breaks the
// store at chosen moments, and checks what a client can see.
//
//	func TestFaults(t *testing.T) {
//		faulttest.Run(t, func() store.Store { return mystore.New() })
//	}
//
// The breaking is done by Store, a decorator that wraps any store.Store; it lives
// in this package, not in the server, so production code carries no fault code
// (docs/architecture/fault-injection-strategy.md, Tier 0). A scenario that only
// passes on the in-memory store proves little: run it on the store you ship.
package faulttest

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol/server/store"
)

// Mode says what happens to the call that a Fault hits.
type Mode int

const (
	// Before does not run the call and returns the error: a crash or a refusal
	// before the transaction began.
	Before Mode = iota
	// After runs the call and, if it succeeded, returns the error instead: the
	// transaction is durable but the caller is told it failed, as when the
	// connection is lost during COMMIT.
	After
	// Stall blocks the call until its context ends (or Release is called), then
	// returns the context's error: a hung dependency.
	Stall
)

// ErrInjected is the error a Fault returns unless it names another.
var ErrInjected = errors.New("faulttest: injected failure")

// Fault describes one injected failure.
type Fault struct {
	Op    string // "update", "create", "claim", "extend", "release"
	Mode  Mode
	Err   error // returned for Before and After; ErrInjected if nil
	Times int   // how many calls it hits; 0 means 1
	Skip  int   // how many matching calls to let through first
}

// Store wraps a store.Store and injects the armed faults.
type Store struct {
	store.Store

	mu      sync.Mutex
	faults  []*armed
	release chan struct{}
	fired   int
}

type armed struct {
	Fault
	skipped, hit int
}

// New wraps inner.
func New(inner store.Store) *Store {
	return &Store{Store: inner, release: make(chan struct{})}
}

// Arm adds a fault.
func (s *Store) Arm(f Fault) {
	if f.Times <= 0 {
		f.Times = 1
	}
	s.mu.Lock()
	s.faults = append(s.faults, &armed{Fault: f})
	s.mu.Unlock()
}

// LoseNextCommitAck arms an After fault on the next update: the commit is applied
// and the caller is told it failed. It makes a Store a conformance.Faults.
func (s *Store) LoseNextCommitAck() { s.Arm(Fault{Op: "update", Mode: After}) }

// RefuseNextCommands arms a Before fault on the next n updates.
func (s *Store) RefuseNextCommands(n int) { s.Arm(Fault{Op: "update", Mode: Before, Times: n}) }

// Fired is how many calls a fault has hit so far.
func (s *Store) Fired() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fired
}

// Armed reports whether any fault has hits left. A test checks it is false before
// it asserts invariants: a fault that never fired tested nothing.
func (s *Store) Armed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.faults {
		if f.hit < f.Times {
			return true
		}
	}
	return false
}

// Release ends every stalled call.
func (s *Store) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.release:
	default:
		close(s.release)
	}
}

// take returns the fault that hits this call, if any.
func (s *Store) take(op string) *Fault {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.faults {
		if f.Op != op || f.hit >= f.Times {
			continue
		}
		if f.skipped < f.Skip {
			f.skipped++
			return nil
		}
		f.hit++
		s.fired++
		c := f.Fault
		return &c
	}
	return nil
}

func (f *Fault) err() error {
	if f.Err != nil {
		return f.Err
	}
	return ErrInjected
}

// run applies a fault around call. call is the real operation.
func (s *Store) run(ctx context.Context, op string, call func() error) error {
	f := s.take(op)
	if f == nil {
		return call()
	}
	switch f.Mode {
	case Before:
		return f.err()
	case After:
		if err := call(); err != nil {
			return err
		}
		return f.err()
	default: // Stall
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.release:
			return call()
		}
	}
}

// Update implements store.Store.
func (s *Store) Update(ctx context.Context, id string, fn func(store.Tx) error) error {
	return s.run(ctx, "update", func() error { return s.Store.Update(ctx, id, fn) })
}

// Create implements store.Store.
func (s *Store) Create(ctx context.Context, key store.ReceiptKey, id string, fn func(store.Tx) error) (*store.ReceiptRecord, error) {
	var rec *store.ReceiptRecord
	err := s.run(ctx, "create", func() error {
		var err error
		rec, err = s.Store.Create(ctx, key, id, fn)
		return err
	})
	return rec, err
}

// CreatePrimary implements store.Primaries with the faults of "create". It returns store.ErrNoPrimaries when the wrapped store keeps
// no primary conversations.
func (s *Store) CreatePrimary(ctx context.Context, inst store.Instance, id string, fn func(store.Tx) error) (string, bool, error) {
	return s.primary(ctx, func(p store.Primaries) (string, bool, error) { return p.CreatePrimary(ctx, inst, id, fn) })
}

// ReplacePrimary implements store.Primaries as CreatePrimary does.
func (s *Store) ReplacePrimary(ctx context.Context, inst store.Instance, stale, id string, fn func(store.Tx) error) (string, bool, error) {
	return s.primary(ctx, func(p store.Primaries) (string, bool, error) { return p.ReplacePrimary(ctx, inst, stale, id, fn) })
}

func (s *Store) primary(ctx context.Context, call func(store.Primaries) (string, bool, error)) (string, bool, error) {
	inner, ok := s.Store.(store.Primaries)
	if !ok {
		return "", false, store.ErrNoPrimaries
	}
	var primary string
	var created bool
	err := s.run(ctx, "create", func() error {
		var err error
		primary, created, err = call(inner)
		return err
	})
	return primary, created, err
}

// ClaimTurn implements store.Store.
func (s *Store) ClaimTurn(ctx context.Context, owner string, lease time.Duration) (*store.Turn, error) {
	var t *store.Turn
	err := s.run(ctx, "claim", func() error {
		var err error
		t, err = s.Store.ClaimTurn(ctx, owner, lease)
		return err
	})
	return t, err
}

// ExtendLease implements store.Store.
func (s *Store) ExtendLease(ctx context.Context, conv, turn, owner string, lease time.Duration) error {
	return s.run(ctx, "extend", func() error { return s.Store.ExtendLease(ctx, conv, turn, owner, lease) })
}

// ReleaseTurn implements store.Store.
func (s *Store) ReleaseTurn(ctx context.Context, conv, turn, owner string, maxReleases int) error {
	return s.run(ctx, "release", func() error { return s.Store.ReleaseTurn(ctx, conv, turn, owner, maxReleases) })
}
