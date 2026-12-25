//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"database/sql"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Issue #750: an owner that freezes inside a transaction of the store holds the lock on the call. PostgreSQL ends a transaction
// that stays idle for half the lease, so that the next owner gets the lock.

// idleTiming has a lease of two seconds, so an idle transaction ends after one second.
var idleTiming = Timing{
	Lease: 2 * time.Second, Margin: time.Second, Command: 5 * time.Second, Settle: 5 * time.Second, LockTimeout: 30 * time.Second,
}

// idleStore has one connection, so the call after a session that PostgreSQL ended shows that the pool recovered.
func (w *world) idleStore() *Store {
	w.t.Helper()
	s, err := New(pgtest.OpenDB(w.t, w.url, 1), idleTiming)
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// idleInCall renews own and then sends nothing for pause, as a frozen owner would, while it holds the lock on the call. locked
// gets the time after the renewal was written, when the session became idle.
func (w *world) idleInCall(s *Store, own Ownership, pause time.Duration, locked chan<- time.Time) error {
	return s.inCall(w.ctx, own.Key, ErrLost, func(tx *sql.Tx, c call) error {
		next := own
		if err := s.keep(w.ctx, tx, &next, c); err != nil {
			return err
		}
		locked <- time.Now()
		time.Sleep(pause)
		_, err := notEnded(w.ctx, tx, own.Key)
		return err
	})
}

func TestATransactionThatStaysIdleForHalfTheLeaseIsEnded(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	s := w.idleStore()
	before := w.rows()
	// The pause is longer than the bound below: without the limit the lock comes only after the pause.
	limit, pause := idleTiming.Lease/2, 3*time.Second
	bound := limit + 500*time.Millisecond
	locked := make(chan time.Time, 1)
	idled := w.start(func() error { return w.idleInCall(s, own, pause, locked) })
	idleFrom := <-locked
	err := w.store.inCall(w.ctx, testKey, ErrLost, func(*sql.Tx, call) error { return nil }) // a lock timeout of 30 s
	waited := time.Since(idleFrom)
	if err != nil {
		t.Fatalf("the other session: %v", err)
	}
	if waited > bound {
		t.Fatalf("the other session got the lock on the call after %v, want at most %v", waited, bound)
	}
	err = <-idled
	if err == nil {
		t.Fatal("the transaction that stayed idle reports success")
	}
	t.Logf("the transaction that stayed idle: %v", err)
	if after := w.rows(); after != before {
		t.Fatalf("the transaction that stayed idle stored something:\n%s\nwant\n%s", after, before)
	}
	if _, _, err := s.Renew(w.ctx, own); err != nil {
		t.Fatalf("the next call of the same store: %v", err)
	}
}

func TestATransactionThatStaysIdleForLessThanHalfTheLeaseCommits(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	s := w.idleStore()
	before := w.rows()
	if err := w.idleInCall(s, own, idleTiming.Lease/4, make(chan time.Time, 1)); err != nil {
		t.Fatalf("a pause of a quarter of the lease: %v", err)
	}
	if w.rows() == before {
		t.Fatal("the renewal stored nothing")
	}
}
