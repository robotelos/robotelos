//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
)

func appendEvent(t *testing.T, st *Store, conv, eventID string) {
	t.Helper()
	err := st.Update(store.WithAccount(context.Background(), storetest.Account), conv, func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{{EventID: eventID, ConversationID: conv, Type: protocol.TypeMessage, Sender: "o", Content: json.RawMessage(`{}`)}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A process that waits for one conversation is woken by the commits of that conversation, and
// not by the commits of conversations on other channels. This is what keeps an idle gateway
// idle while the others work.
func TestProcessIsNotWokenByCommitsOfOtherShards(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	reader := sdkmetric.NewManualReader()
	a := sd.newStore(t, WithNotify(sd.App), WithPollInterval(time.Hour), WithTelemetry(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), nil))
	b := sd.newStore(t, WithNotify(sd.App), WithPollInterval(time.Hour))
	storetest.Seed(t, a, "conv_watched")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Wait(store.AsSystem(ctx), "conv_watched", 3) }()
	time.Sleep(400 * time.Millisecond) // the wait is registered and the listener is in LISTEN
	before := wakeupsOf(t, reader, "notify")

	others := 0
	for i := 0; others < 40; i++ {
		if i > 2000 {
			t.Fatalf("only %d conversations on another channel than the watched one: the commit channels are not sharded", others)
		}
		id := fmt.Sprintf("conv_other_%d", i)
		if a.commitChannel(id) == a.commitChannel("conv_watched") {
			continue
		}
		storetest.Seed(t, b, id)
		others++
	}
	time.Sleep(500 * time.Millisecond)
	if got := wakeupsOf(t, reader, "notify") - before; got != 0 {
		t.Fatalf("the process was woken %d times by commits of conversations it does not wait for", got)
	}

	appendEvent(t, b, "conv_watched", "evt_w1") // the positive control: the poll is an hour
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the commit of the watched conversation did not wake the waiter")
	}
}

// A notification carries the head the commit reached, so the waiter that it wakes does not read the
// head again: the commit costs the waiting process no statement at all.
func TestWakeUpWithHeadCostsNoRead(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	counter := &stmtCounter{}
	a := New(countingDB(t, sd.App, 10, counter), WithWorkerDB(openDB(t, sd.Worker, 2)), WithNotify(sd.App), WithPollInterval(time.Hour))
	t.Cleanup(func() { _ = a.Close() })
	b := sd.newStore(t, WithNotify(sd.App))
	storetest.Seed(t, b, "conv_h")

	done := make(chan error, 1)
	go func() { done <- a.Wait(store.AsSystem(context.Background()), "conv_h", 3) }()
	time.Sleep(500 * time.Millisecond) // registered, first read done, listening
	before := counter.total.Load()
	appendEvent(t, b, "conv_h", "evt_h1")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := counter.total.Load() - before; got != 0 {
		t.Fatalf("the woken waiter ran %d statements; the notification already said where the journal ends", got)
	}
}

// The store and the bus share one listening connection.
func TestStoreAndBusShareOneListeningConnection(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	admin := openDB(t, sd.Admin, 3)
	count := func() int {
		var n int
		if err := admin.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND query ILIKE '%LISTEN %' AND pid <> pg_backend_pid()`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	base := count()
	l := NewListener(sd.App)
	st := sd.newStore(t, WithListener(l))
	bus := NewBus(openDB(t, sd.App, 2), "", WithBusListener(l))
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = bus.Subscribe(ctx, func(string, protocol.EphemeralFrame) {}) }()
	rel, err := bus.Watch(ctx, "conv_s")
	if err != nil {
		t.Fatal(err)
	}
	relS, err := st.Watch(ctx, "conv_s")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && count()-base < 1; i++ {
		time.Sleep(50 * time.Millisecond) // the connection comes up in the background
	}
	time.Sleep(300 * time.Millisecond) // a second one, if there were one, has come up as well
	if got := count() - base; got != 1 {
		t.Fatalf("%d listening connections for a store and a bus, want 1", got)
	}
	rel()
	relS()
	cancel()
	_ = bus.Close()
	l.Close()
}

// Idle waiters cost the database nothing while the listening connection is up: they do not poll.
func TestIdleWaitersDoNotPollWhileListening(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	counter := &stmtCounter{}
	a := New(countingDB(t, sd.App, 20, counter), WithWorkerDB(openDB(t, sd.Worker, 2)), WithNotify(sd.App))
	t.Cleanup(func() { _ = a.Close() })
	b := sd.newStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const idle = 40
	for i := 0; i < idle; i++ {
		id := fmt.Sprintf("conv_idle_%d", i)
		storetest.Seed(t, b, id)
		// A waiter that starts before its channel is listened to polls once more, after unhealthyPoll. That is
		// not what this test is about, so the channel is listened to first.
		release, err := a.lis.Add(ctx, a.commitChannel(id))
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		go func() { _ = a.Wait(store.AsSystem(ctx), id, 100) }()
	}
	before := settledStatements(t, a, counter, idle)
	time.Sleep(4 * time.Second) // longer than the old poll of 2 s
	if got := counter.total.Load() - before; got != 0 {
		t.Fatalf("%d idle waiters ran %d statements in 4 s; they must wait for notifications", idle, got)
	}
}

// settledStatements waits until n conversations have a waiter and the store has run no statement for a second, so that
// every waiter has read once and is waiting. It returns the number of statements until then.
func settledStatements(t *testing.T, s *Store, c *stmtCounter, n int) int64 {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	last, since := c.total.Load(), time.Now()
	for time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		s.mu.Lock()
		waiting := len(s.wake)
		s.mu.Unlock()
		if got := c.total.Load(); got != last || waiting != n {
			last, since = got, time.Now()
		} else if time.Since(since) >= time.Second {
			return last
		}
	}
	t.Fatalf("%d waiters did not settle", n)
	return 0
}
