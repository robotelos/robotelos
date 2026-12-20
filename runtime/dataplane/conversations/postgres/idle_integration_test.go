// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
)

// idleMessage is a message event for the idle tests.
func idleMessage(t *testing.T, conv, id string) []protocol.Event {
	t.Helper()
	raw, err := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(id)}})
	if err != nil {
		t.Fatal(err)
	}
	return []protocol.Event{{
		EventID: id, ConversationID: conv, Type: protocol.TypeMessage, Sender: "par_owner",
		CreatedAt: "2026-01-01T00:00:00Z", Content: raw,
	}}
}

// idleStore is a store whose single connection carries an idle-in-transaction bound of idle, built the way a process builds
// its DSN (pgdsn.WithBoundsDSN), with the default lock bound.
func idleStore(t *testing.T, sd schemaDB, idle time.Duration) *Store {
	t.Helper()
	dsn, err := pgdsn.WithBoundsDSN(sd.App, pgdsn.DefaultBound, idle)
	if err != nil {
		t.Fatal(err)
	}
	st := New(openDB(t, dsn, 1), WithWorkerDB(openDB(t, sd.Worker, 2)), WithPollInterval(25*time.Millisecond))
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func storedEvent(t *testing.T, sd schemaDB, id string) bool {
	t.Helper()
	var n int
	if err := openDB(t, sd.Admin, 1).QueryRowContext(context.Background(),
		`SELECT count(*) FROM robotelos_conversation_events WHERE event_id = $1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// A process that freezes inside a store transaction, holding the conversation row lock (FOR NO KEY UPDATE), keeps it no
// longer than its idle bound: PostgreSQL ends the session, a second writer gets the lock well within its lock wait, the
// frozen transaction's next statement fails with 25P03, nothing it wrote is stored, and its pool serves again.
func TestAFrozenTransactionLosesTheConversationLockAtTheIdleBound(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	waiter := sd.newStore(t)
	const conv = "conv_idle_frozen"
	storetest.Seed(t, waiter, conv)
	frozen := idleStore(t, sd, time.Second)
	ctx := store.WithAccount(context.Background(), storetest.Account)

	locked, waiterDone := make(chan struct{}), make(chan struct{})
	frozenErr := make(chan error, 1)
	msg := idleMessage(t, conv, "evt_frozen")
	go func() {
		frozenErr <- frozen.Update(ctx, conv, func(tx store.Tx) error {
			if _, err := tx.Append("par_owner", "cmd_frozen", msg); err != nil {
				return err
			}
			close(locked)
			select { // frozen: no statement until the waiter is through, or 8 s (under the waiter's 10 s lock wait)
			case <-waiterDone:
			case <-time.After(8 * time.Second):
			}
			return nil
		})
	}()
	select {
	case <-locked:
	case err := <-frozenErr:
		t.Fatalf("the frozen writer ended before it held the lock: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the frozen writer never took the lock")
	}

	start := time.Now()
	err := waiter.Update(ctx, conv, func(tx store.Tx) error {
		_, err := tx.Append("par_owner", "cmd_waiter", idleMessage(t, conv, "evt_waiter"))
		return err
	})
	elapsed := time.Since(start)
	close(waiterDone)
	if err != nil {
		t.Fatalf("the second writer: %v", err)
	}
	if elapsed > 4*time.Second {
		t.Fatalf("the second writer waited %v for the lock; want about the 1s idle bound, far under the 10s lock wait", elapsed)
	}

	// The client reads either the server's FATAL 25P03 or, when the closed socket discarded it (seen on Windows), a bare
	// connection error. Only 25P03 tells the caller that the transaction rolled back; the stored state below proves it here.
	ferr := <-frozenErr
	if ferr == nil {
		t.Fatal("the frozen writer committed after its session was ended")
	}
	if pgErr := (*pgconn.PgError)(nil); errors.As(ferr, &pgErr) && pgErr.Code != "25P03" {
		t.Fatalf("the frozen writer: %v; want SQLSTATE 25P03 (idle_in_transaction_session_timeout) or a connection error", ferr)
	}
	t.Logf("the frozen writer failed with: %v", ferr)
	if storedEvent(t, sd, "evt_frozen") {
		t.Fatal("the event of the ended transaction is stored")
	}
	if !storedEvent(t, sd, "evt_waiter") {
		t.Fatal("the event of the second writer is missing")
	}

	// The pool of the frozen store has one connection; PostgreSQL ended it, and the next write gets a new one.
	if err := frozen.Update(ctx, conv, func(tx store.Tx) error {
		_, err := tx.Append("par_owner", "cmd_after", idleMessage(t, conv, "evt_after"))
		return err
	}); err != nil {
		t.Fatalf("the pool did not recover: %v", err)
	}
	if !storedEvent(t, sd, "evt_after") {
		t.Fatal("the write after the recovery is missing")
	}
}

// A transaction idle for less than the bound commits as before.
func TestATransactionIdleUnderTheBoundCommits(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	const conv = "conv_idle_short"
	storetest.Seed(t, sd.newStore(t), conv)
	st := idleStore(t, sd, time.Second)
	ctx := store.WithAccount(context.Background(), storetest.Account)
	if err := st.Update(ctx, conv, func(tx store.Tx) error {
		if _, err := tx.Append("par_owner", "cmd_short", idleMessage(t, conv, "evt_short")); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond)
		return nil
	}); err != nil {
		t.Fatalf("a transaction idle for 300ms under a 1s bound: %v", err)
	}
	if !storedEvent(t, sd, "evt_short") {
		t.Fatal("the event is missing")
	}
}
