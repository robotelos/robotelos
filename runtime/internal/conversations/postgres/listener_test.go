// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

type listenerSQL struct {
	query  string
	result chan error
}

type controlledListenerConn struct {
	sql           chan listenerSQL
	disconnected  chan struct{}
	notifications chan *pgconn.Notification
}

var errTestListener = errors.New("test listener failure")

func (c *controlledListenerConn) Exec(ctx context.Context, query string, _ ...any) (pgconn.CommandTag, error) {
	step := listenerSQL{query, make(chan error, 1)}
	select {
	case c.sql <- step:
	case <-ctx.Done():
		return pgconn.CommandTag{}, ctx.Err()
	}
	select {
	case err := <-step.result:
		return pgconn.CommandTag{}, err
	case <-ctx.Done():
		return pgconn.CommandTag{}, ctx.Err()
	}
}

func (c *controlledListenerConn) WaitForNotification(ctx context.Context) (*pgconn.Notification, error) {
	select {
	case n := <-c.notifications:
		return n, nil
	default:
	}
	select {
	case n := <-c.notifications:
		return n, nil
	case <-c.disconnected:
		return nil, errTestListener
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *controlledListenerConn) IsClosed() bool {
	select {
	case <-c.disconnected:
		return true
	default:
		return false
	}
}

func (*controlledListenerConn) Close(context.Context) error { return nil }

func newControlledListener(t *testing.T) (*Listener, chan<- *controlledListenerConn) {
	t.Helper()
	conns := make(chan *controlledListenerConn, 1)
	l := NewListener("")
	l.connect = func(ctx context.Context) (listenerConn, error) {
		select {
		case c := <-conns:
			return c, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	t.Cleanup(l.Close)
	return l, conns
}

func newListenerConnection(conns chan<- *controlledListenerConn) *controlledListenerConn {
	c := &controlledListenerConn{
		sql: make(chan listenerSQL, 1), disconnected: make(chan struct{}),
		notifications: make(chan *pgconn.Notification, 1),
	}
	conns <- c
	return c
}

func nextListenerSQL(t *testing.T, c *controlledListenerConn, want string) listenerSQL {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-c.sql:
		if got.query != want {
			t.Fatalf("SQL = %q, want %q", got.query, want)
		}
		return got
	default:
		t.Fatalf("missing SQL %q", want)
		return listenerSQL{}
	}
}

type listenerAddResult struct {
	release func()
	err     error
}

func addListenerAsync(l *Listener, ctx context.Context, channel string) <-chan listenerAddResult {
	result := make(chan listenerAddResult, 1)
	go func() {
		release, err := l.Add(ctx, channel)
		result <- listenerAddResult{release, err}
	}()
	return result
}

func assertListenerPending(t *testing.T, result <-chan listenerAddResult) {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-result:
		t.Fatalf("Add returned before LISTEN succeeded: %v", got.err)
	default:
	}
}

func finishListenerAdd(t *testing.T, result <-chan listenerAddResult) func() {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-result:
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got.release
	default:
		t.Fatal("Add did not finish")
		return nil
	}
}

func TestListenerReconcilesChurnDuringConnectAndReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, conns := newControlledListener(t)
		l.mu.Lock()
		l.refs["old"] = 1
		l.mu.Unlock()
		l.begin()
		first := newListenerConnection(conns)
		old := nextListenerSQL(t, first, `LISTEN "old"`)
		added := addListenerAsync(l, t.Context(), "new")
		assertListenerPending(t, added)
		l.release("old")
		old.result <- nil
		// During reconciliation either SQL operation can come first.
		synctest.Wait()
		pending := map[string]bool{`UNLISTEN "old"`: true, `LISTEN "new"`: true}
		for len(pending) > 0 {
			select {
			case step := <-first.sql:
				if !pending[step.query] {
					t.Fatalf("unexpected SQL %s", step.query)
				}
				delete(pending, step.query)
				step.result <- nil
				synctest.Wait()
			default:
				t.Fatal("connection did not reconcile changed interest")
			}
		}
		release := finishListenerAdd(t, added)

		close(first.disconnected)
		second := newListenerConnection(conns)
		replay := <-second.sql
		if replay.query != `LISTEN "new"` {
			t.Fatalf("reconnect SQL = %q", replay.query)
		}
		dup := addListenerAsync(l, t.Context(), "new")
		assertListenerPending(t, dup)
		release()
		replay.result <- nil
		finishListenerAdd(t, dup)()
		nextListenerSQL(t, second, `UNLISTEN "new"`).result <- nil
	})
}

func TestListenerFailedListenAndCloseDoNotReportReadiness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, conns := newControlledListener(t)
		first := newListenerConnection(conns)
		l.begin()
		synctest.Wait()
		added := addListenerAsync(l, t.Context(), "new")
		step := nextListenerSQL(t, first, `LISTEN "new"`)
		dup := addListenerAsync(l, t.Context(), "new")
		assertListenerPending(t, dup)
		step.result <- errTestListener
		assertListenerPending(t, added)
		l.Close()
		for _, result := range []<-chan listenerAddResult{added, dup} {
			if got := <-result; got.err == nil {
				t.Fatal("closed listener reported readiness")
			}
		}
		if l.Held("new") || l.listening("new") {
			t.Fatal("closed listener retained a reference or readiness")
		}
	})
}

func TestListenerReopensAfterFailedUnlistenAndDropsCanceledInterest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, conns := newControlledListener(t)
		first := newListenerConnection(conns)
		old := addListenerAsync(l, t.Context(), "old")
		nextListenerSQL(t, first, `LISTEN "old"`).result <- nil
		finishListenerAdd(t, old)()
		unlisten := nextListenerSQL(t, first, `UNLISTEN "old"`)

		ctx, cancel := context.WithCancel(t.Context())
		canceled := addListenerAsync(l, ctx, "canceled")
		assertListenerPending(t, canceled)
		cancel()
		if got := <-canceled; !errors.Is(got.err, context.Canceled) || l.Held("canceled") {
			t.Fatalf("canceled Add = %v, held = %t", got.err, l.Held("canceled"))
		}

		kept := addListenerAsync(l, t.Context(), "kept")
		unlisten.result <- errTestListener
		assertListenerPending(t, kept)
		if l.listening("kept") {
			t.Fatal("failed UNLISTEN left the connection ready")
		}
		second := newListenerConnection(conns)
		step := <-second.sql
		if step.query != `LISTEN "kept"` {
			t.Fatalf("reconnect SQL = %q, want only current interest", step.query)
		}
		step.result <- nil
		release := finishListenerAdd(t, kept)
		release()
		release()
		nextListenerSQL(t, second, `UNLISTEN "kept"`).result <- nil
		if l.Held("kept") {
			t.Fatal("released reference still held")
		}
	})
}

func TestListenerServicesActiveChannelsDuringUnrelatedChurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, conns := newControlledListener(t)
		delivered := make(chan string, 1)
		l.Handle(func(channel, _ string) { delivered <- channel })
		conn := newListenerConnection(conns)
		stable := addListenerAsync(l, t.Context(), "stable")
		nextListenerSQL(t, conn, `LISTEN "stable"`).result <- nil
		defer finishListenerAdd(t, stable)()

		release, err := l.hold(t.Context(), "churn")
		if err != nil {
			t.Fatal(err)
		}
		listen := nextListenerSQL(t, conn, `LISTEN "churn"`)
		release()
		conn.notifications <- &pgconn.Notification{Channel: "stable"}
		listen.result <- nil
		unlisten := nextListenerSQL(t, conn, `UNLISTEN "churn"`)
		select {
		case got := <-delivered:
			if got != "stable" {
				t.Fatalf("delivered channel = %q", got)
			}
		default:
			t.Fatal("notification on an active channel was starved by unrelated reconciliation")
		}
		defer finishListenerAdd(t, addListenerAsync(l, t.Context(), "stable"))()
		unlisten.result <- nil
	})
}

func TestListenerReplacesAConnectionStalledDuringListen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, conns := newControlledListener(t)
		first := newListenerConnection(conns)
		added := addListenerAsync(l, t.Context(), "stalled")
		_ = nextListenerSQL(t, first, `LISTEN "stalled"`)
		assertListenerPending(t, added)

		// Leave the old command blocked. Its deadline and reconnect backoff
		// elapse in virtual time while we wait for the replacement's command.
		second := newListenerConnection(conns)
		step := <-second.sql
		if step.query != `LISTEN "stalled"` {
			t.Fatalf("reconnect SQL = %q", step.query)
		}
		step.result <- nil
		finishListenerAdd(t, added)()
	})
}

func TestListenerReconcilesWhenEachCommandMeetsItsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, conns := newControlledListener(t)
		for _, channel := range []string{"a", "b"} {
			release, err := l.hold(t.Context(), channel)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
		}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		added := addListenerAsync(l, ctx, "c")
		assertListenerPending(t, added)
		conn := newListenerConnection(conns)
		for range 3 {
			select {
			case step := <-conn.sql:
				time.Sleep(750 * time.Millisecond)
				step.result <- nil
			case <-ctx.Done():
				t.Fatal("snapshot did not issue all three LISTEN commands")
			}
		}
		got := <-added
		if got.err != nil {
			t.Fatalf("healthy connection with separate successful commands: %v", got.err)
		}
		got.release()
	})
}
