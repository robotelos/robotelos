// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package storetest

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// PresenceFactory returns a Presence for one test. Several calls in one test return
// handles on the same shared state (two servers on one database).
type PresenceFactory func() store.Presence

func listener(account, conv, conn string) store.Listener {
	return store.Listener{AccountID: account, ConversationID: conv, ConnectionID: conn, ClientKind: "voice", Ephemeral: true}
}

func listenerIDs(ls []store.Listener) map[string]bool {
	out := map[string]bool{}
	for _, l := range ls {
		out[l.ConnectionID] = true
	}
	return out
}

// RunPresence is the conformance suite for store.Presence.
func RunPresence(t *testing.T, newPresence PresenceFactory) {
	t.Helper()
	c := context.Background()
	t.Run("a touched listener is listed with its flags", func(t *testing.T) {
		ns := unique()
		p := newPresence()
		if err := p.Touch(c, listener(ns+"a", ns+"c1", ns+"k1"), time.Minute); err != nil {
			t.Fatal(err)
		}
		ls, err := p.Listeners(c, ns+"a", ns+"c1")
		if err != nil || len(ls) != 1 || ls[0].ConnectionID != ns+"k1" || !ls[0].Ephemeral || ls[0].ClientKind != "voice" || ls[0].AccountID != ns+"a" {
			t.Fatalf("%+v, %v", ls, err)
		}
		if !ls[0].LeaseUntil.After(time.Now()) {
			t.Errorf("the lease %v is not in the future", ls[0].LeaseUntil)
		}
	})
	t.Run("touching again keeps one row and extends the lease", func(t *testing.T) {
		ns := unique()
		p := newPresence()
		_ = p.Touch(c, listener(ns+"a", ns+"c1", ns+"k1"), 300*time.Millisecond)
		_ = p.Touch(c, listener(ns+"a", ns+"c1", ns+"k1"), time.Minute)
		time.Sleep(450 * time.Millisecond)
		ls, _ := p.Listeners(c, ns+"a", ns+"c1")
		if len(ls) != 1 {
			t.Fatalf("%d listeners after the first lease ran out, want 1 (the renewed one)", len(ls))
		}
	})
	t.Run("a lease that is not renewed expires", func(t *testing.T) {
		ns := unique()
		p := newPresence()
		_ = p.Touch(c, listener(ns+"a", ns+"c1", ns+"k1"), 150*time.Millisecond)
		time.Sleep(400 * time.Millisecond)
		if ls, err := p.Listeners(c, ns+"a", ns+"c1"); err != nil || len(ls) != 0 {
			t.Fatalf("%+v, %v: an expired listener must not be believed", ls, err)
		}
	})
	t.Run("leaving removes the listener and is idempotent", func(t *testing.T) {
		ns := unique()
		p := newPresence()
		_ = p.Touch(c, listener(ns+"a", ns+"c1", ns+"k1"), time.Minute)
		_ = p.Touch(c, listener(ns+"a", ns+"c1", ns+"k2"), time.Minute)
		if err := p.Leave(c, ns+"a", ns+"c1", ns+"k1"); err != nil {
			t.Fatal(err)
		}
		if err := p.Leave(c, ns+"a", ns+"c1", ns+"k1"); err != nil {
			t.Fatalf("leaving twice: %v", err)
		}
		if err := p.Leave(c, ns+"a", ns+"c1", ns+"never-there"); err != nil {
			t.Fatalf("leaving an unknown listener: %v", err)
		}
		ls, _ := p.Listeners(c, ns+"a", ns+"c1")
		if got := listenerIDs(ls); len(got) != 1 || !got[ns+"k2"] {
			t.Fatalf("%v", got)
		}
	})
	t.Run("conversations and accounts are separate", func(t *testing.T) {
		ns := unique()
		p := newPresence()
		_ = p.Touch(c, listener(ns+"a", ns+"c1", ns+"k1"), time.Minute)
		_ = p.Touch(c, listener(ns+"a", ns+"c2", ns+"k2"), time.Minute)
		_ = p.Touch(c, listener(ns+"b", ns+"c3", ns+"k3"), time.Minute)
		if ls, _ := p.Listeners(c, ns+"a", ns+"c1"); len(ls) != 1 || ls[0].ConnectionID != ns+"k1" {
			t.Errorf("c1: %+v", ls)
		}
		if ls, _ := p.Listeners(c, ns+"a", ns+"c3"); len(ls) != 0 {
			t.Errorf("another account's conversation is visible: %+v", ls)
		}
		if ls, _ := p.Listeners(c, ns+"b", ns+"c1"); len(ls) != 0 {
			t.Errorf("another account sees this account's listener: %+v", ls)
		}
	})
	t.Run("a batch renews many listeners of several accounts at once", func(t *testing.T) {
		ns := unique()
		p := newPresence()
		ls := []store.Listener{listener(ns+"a", ns+"c1", ns+"k1"), listener(ns+"a", ns+"c2", ns+"k2"), listener(ns+"b", ns+"c3", ns+"k3")}
		if err := p.TouchBatch(c, ls, time.Minute); err != nil {
			t.Fatal(err)
		}
		for _, l := range ls {
			got, err := p.Listeners(c, l.AccountID, l.ConversationID)
			if err != nil || len(got) != 1 || got[0].ConnectionID != l.ConnectionID {
				t.Fatalf("%s: %+v, %v", l.ConversationID, got, err)
			}
		}
		// A second batch is a renewal, not a second row.
		if err := p.TouchBatch(c, ls, time.Minute); err != nil {
			t.Fatal(err)
		}
		if got, _ := p.Listeners(c, ls[0].AccountID, ls[0].ConversationID); len(got) != 1 {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("several connections listen at once", func(t *testing.T) {
		ns := unique()
		p, q := newPresence(), newPresence()
		_ = p.Touch(c, listener(ns+"a", ns+"c1", ns+"k1"), time.Minute)
		_ = q.Touch(c, listener(ns+"a", ns+"c1", ns+"k2"), time.Minute) // another server, same database
		ls, _ := p.Listeners(c, ns+"a", ns+"c1")
		if got := listenerIDs(ls); len(got) != 2 {
			t.Fatalf("%v: one server must see the listener of the other", got)
		}
	})
}

// BusFactory returns a bus for one test. Several calls in one test return handles on
// the same shared bus (two servers on one database).
type BusFactory func() store.EphemeralBus

type received struct {
	origin string
	frame  protocol.EphemeralFrame
}

func frame(key string) protocol.EphemeralFrame {
	data, _ := json.Marshal(protocol.ProgressData{Text: "text of " + key})
	return protocol.EphemeralFrame{ConversationID: "c1", Kind: protocol.EphemeralProgress, Key: key, Data: data}
}

// subscribe starts a subscriber and returns its received frames and a stop function.
// A bus may need a moment before a subscription is live, so callers wait with ready.
func subscribe(t *testing.T, b store.EphemeralBus, watchAll bool) (*sync.Mutex, *[]received, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var got []received
	if ib, ok := b.(store.InterestBus); ok && watchAll {
		release, err := ib.Watch(ctx, "c1") // the conversation of every test frame
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = b.Subscribe(ctx, func(origin string, f protocol.EphemeralFrame) {
			mu.Lock()
			got = append(got, received{origin, f})
			mu.Unlock()
		})
	}()
	t.Cleanup(func() { cancel(); <-done })
	return &mu, &got, cancel
}

// ready publishes probes until the subscriber has received one: the subscription is live.
func ready(t *testing.T, pub store.EphemeralBus, mu *sync.Mutex, got *[]received) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_ = pub.Publish(context.Background(), "probe", frame("probe"))
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		n := len(*got)
		mu.Unlock()
		if n > 0 {
			return
		}
	}
	t.Fatal("the subscription never became live")
}

func without(rs []received, key string) []received {
	var out []received
	for _, r := range rs {
		if r.frame.Key != key {
			out = append(out, r)
		}
	}
	return out
}

// RunBus is the conformance suite for store.EphemeralBus.
func RunBus(t *testing.T, newBus BusFactory) {
	t.Helper()
	t.Run("every subscriber gets the frame and its origin", func(t *testing.T) {
		pub := newBus()
		m1, g1, _ := subscribe(t, newBus(), true)
		m2, g2, _ := subscribe(t, newBus(), true)
		ready(t, pub, m1, g1)
		ready(t, pub, m2, g2)
		if err := pub.Publish(context.Background(), "server-1", frame("k1")); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			m1.Lock()
			a := len(without(*g1, "probe"))
			m1.Unlock()
			m2.Lock()
			b := len(without(*g2, "probe"))
			m2.Unlock()
			if a >= 1 && b >= 1 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		for i, g := range []struct {
			mu  *sync.Mutex
			got *[]received
		}{{m1, g1}, {m2, g2}} {
			g.mu.Lock()
			rs := without(*g.got, "probe")
			g.mu.Unlock()
			if len(rs) != 1 || rs[0].origin != "server-1" || rs[0].frame.Key != "k1" || rs[0].frame.ConversationID != "c1" {
				t.Fatalf("subscriber %d got %+v", i+1, rs)
			}
			if p, ok := rs[0].frame.Progress(); !ok || p.Text != "text of k1" {
				t.Errorf("subscriber %d: the text changed on the way: %+v", i+1, rs[0].frame)
			}
		}
	})
	t.Run("text with quotes, backslashes, newlines and markup arrives unchanged", func(t *testing.T) {
		pub := newBus()
		mu, got, _ := subscribe(t, newBus(), true)
		ready(t, pub, mu, got)
		text := "She said \"hi\" \\ then\nleft <b>&</b> für Müller 日本"
		data, _ := json.Marshal(protocol.ProgressData{Text: text})
		f := protocol.EphemeralFrame{ConversationID: "c1", Kind: protocol.EphemeralProgress, Key: `k"\q`, Data: data}
		if err := pub.Publish(context.Background(), "s", f); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			n := len(without(*got, "probe"))
			mu.Unlock()
			if n >= 1 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		mu.Lock()
		rs := without(*got, "probe")
		mu.Unlock()
		if len(rs) != 1 || rs[0].frame.Key != f.Key {
			t.Fatalf("got %+v", rs)
		}
		if p, ok := rs[0].frame.Progress(); !ok || p.Text != text {
			t.Fatalf("the text changed on the way: %q", p.Text)
		}
	})
	t.Run("frames arrive in the order they were published", func(t *testing.T) {
		pub := newBus()
		mu, got, _ := subscribe(t, newBus(), true)
		ready(t, pub, mu, got)
		for _, k := range []string{"k1", "k2", "k3"} {
			_ = pub.Publish(context.Background(), "s", frame(k))
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			n := len(without(*got, "probe"))
			mu.Unlock()
			if n >= 3 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		mu.Lock()
		rs := without(*got, "probe")
		mu.Unlock()
		if len(rs) != 3 || rs[0].frame.Key != "k1" || rs[1].frame.Key != "k2" || rs[2].frame.Key != "k3" {
			t.Fatalf("%+v", rs)
		}
	})
	t.Run("a burst of frames arrives complete and in order", func(t *testing.T) {
		pub := newBus()
		mu, got, _ := subscribe(t, newBus(), true)
		ready(t, pub, mu, got)
		const n = 300
		for i := range n {
			_ = pub.Publish(context.Background(), "s", frame(fmt.Sprintf("b%03d", i)))
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			k := len(without(*got, "probe"))
			mu.Unlock()
			if k >= n {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		mu.Lock()
		rs := without(*got, "probe")
		mu.Unlock()
		if len(rs) != n {
			t.Fatalf("%d of %d frames arrived", len(rs), n)
		}
		for i, r := range rs {
			if r.frame.Key != fmt.Sprintf("b%03d", i) {
				t.Fatalf("frame %d is %s: the order changed", i, r.frame.Key)
			}
		}
	})
	t.Run("publishing with nobody subscribed is not an error", func(t *testing.T) {
		if err := newBus().Publish(context.Background(), "s", frame("k1")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a stopped subscriber gets nothing more", func(t *testing.T) {
		pub := newBus()
		mu, got, stop := subscribe(t, newBus(), true)
		ready(t, pub, mu, got)
		stop()
		time.Sleep(200 * time.Millisecond)
		mu.Lock()
		before := len(*got)
		mu.Unlock()
		_ = pub.Publish(context.Background(), "s", frame("late"))
		time.Sleep(300 * time.Millisecond)
		mu.Lock()
		after := len(*got)
		mu.Unlock()
		if after != before {
			t.Fatalf("%d frames arrived after the subscriber stopped", after-before)
		}
	})
}

// unique returns a prefix that keeps the ids of one subtest apart from every other, so a
// suite can run against one shared store.
func unique() string { return fmt.Sprintf("t%d-", idCounter.Add(1)) }

// RunInterest is the extra conformance suite for a store.InterestBus: a subscriber is
// handed only the conversations its process watches.
func RunInterest(t *testing.T, newBus func() store.InterestBus) {
	t.Helper()
	t.Run("only watched conversations are delivered, until released", func(t *testing.T) {
		pub := newBus()
		sub := newBus()
		mu, got, _ := subscribe(t, sub, false)
		release, err := sub.Watch(context.Background(), "c1")
		if err != nil {
			t.Fatal(err)
		}
		ready(t, pub, mu, got) // probes are for conversation c1
		other := frame("other")
		other.ConversationID = "c2"
		_ = pub.Publish(context.Background(), "s", other)
		_ = pub.Publish(context.Background(), "s", frame("mine"))
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			n := len(without(without(*got, "probe"), "other"))
			mu.Unlock()
			if n >= 1 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		mu.Lock()
		rs := without(*got, "probe")
		mu.Unlock()
		if len(rs) != 1 || rs[0].frame.Key != "mine" {
			t.Fatalf("got %+v: a conversation nobody watches was delivered, or the watched one was not", rs)
		}
		release()
		release() // releasing twice is harmless
		time.Sleep(200 * time.Millisecond)
		mu.Lock()
		before := len(*got)
		mu.Unlock()
		_ = pub.Publish(context.Background(), "s", frame("after-release"))
		time.Sleep(300 * time.Millisecond)
		mu.Lock()
		after := len(*got)
		mu.Unlock()
		if after != before {
			t.Fatalf("%d frames arrived after the interest was released", after-before)
		}
	})
	t.Run("watching the same conversation twice needs two releases", func(t *testing.T) {
		pub := newBus()
		sub := newBus()
		mu, got, _ := subscribe(t, sub, false)
		r1, _ := sub.Watch(context.Background(), "c1")
		r2, _ := sub.Watch(context.Background(), "c1")
		ready(t, pub, mu, got)
		r1()
		time.Sleep(100 * time.Millisecond)
		mu.Lock()
		before := len(*got)
		mu.Unlock()
		_ = pub.Publish(context.Background(), "s", frame("still-watched"))
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			n := len(*got)
			mu.Unlock()
			if n > before {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		mu.Lock()
		n := len(*got)
		mu.Unlock()
		if n <= before {
			t.Fatal("the conversation stopped being delivered after one of two releases")
		}
		r2()
	})
}
