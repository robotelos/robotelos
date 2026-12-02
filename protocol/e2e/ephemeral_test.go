// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
)

// startEphemeral initializes a client that asks for ephemeral frames.
func startEphemeral(tb testing.TB, c *client.Client) protocol.InitializeResult {
	tb.Helper()
	res, err := c.Initialize(ctx(tb), protocol.InitializeRequest{
		Client:       protocol.ClientInfo{Name: "e2e", Kind: "voice"},
		Capabilities: protocol.EphemeralCapabilities(),
	})
	if err != nil {
		tb.Fatalf("initialize: %v", err)
	}
	return res
}

func progress(conv, key, text string) protocol.EphemeralFrame {
	data, _ := json.Marshal(protocol.ProgressData{Text: text})
	return protocol.EphemeralFrame{ConversationID: conv, Kind: protocol.EphemeralProgress, Key: key, Data: data}
}

// frame waits for the next ephemeral frame, or fails.
func frame(tb testing.TB, sub *client.Subscription) protocol.EphemeralFrame {
	tb.Helper()
	select {
	case f, ok := <-sub.Ephemeral():
		if !ok {
			tb.Fatal("the ephemeral stream closed")
		}
		return f
	case <-time.After(5 * time.Second):
		tb.Fatal("no ephemeral frame arrived")
	}
	return protocol.EphemeralFrame{}
}

// silent asserts that no ephemeral frame arrives for a short while.
func silent(tb testing.TB, sub *client.Subscription) {
	tb.Helper()
	select {
	case f, ok := <-sub.Ephemeral():
		if ok { // a closed stream (the subscription ended) is silent too
			tb.Fatalf("an unexpected ephemeral frame arrived: %+v", f)
		}
	case <-time.After(300 * time.Millisecond):
	}
}

func TestEphemeralCapabilityIsNegotiated(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		with := startEphemeral(t, dial(t, alice))
		if agreed, _ := with.Agreed[protocol.FeatureEphemeralFrames].(bool); !agreed {
			t.Errorf("agreed %v: a client that asked for ephemeral frames must get them", with.Agreed)
		}
		if !contains(with.Capabilities.Features, protocol.FeatureEphemeralFrames) {
			t.Errorf("features %v", with.Capabilities.Features)
		}
		c := dial(t, alice)
		res, err := c.Initialize(ctx(t), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "plain"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := res.Agreed[protocol.FeatureEphemeralFrames]; ok {
			t.Errorf("agreed %v: a client that did not ask must not get ephemeral frames", res.Agreed)
		}
	})
}

func contains(xs []string, x string) bool {
	return slices.Contains(xs, x)
}

// A frame reaches the clients that listen and asked for it, never the others, and it
// leaves no trace in the conversation.
func TestEphemeralFrameReachesOnlyListenersThatAskedForIt(t *testing.T) {
	forEachBinding(t, func(t *testing.T, srv *server.Server, dial dialer) {
		t.Helper()
		listener, plain := dial(t, alice), dial(t, alice)
		startEphemeral(t, listener)
		start(t, plain)
		conv := newConversation(t, listener, "mock")
		ls, err := listener.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		ps, err := plain.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		awaitListeners(t, srv, conv)
		before := len(ls.View().Timeline)

		n, err := srv.PublishEphemeral(ctx(t), progress(conv, "run-1/plan", "Found a table, booking it now."))
		if err != nil || n != 1 {
			t.Fatalf("delivered to %d clients, %v; want exactly the one that asked", n, err)
		}
		got := frame(t, ls)
		p, ok := got.Progress()
		if got.ConversationID != conv || got.Key != "run-1/plan" || !ok || p.Text != "Found a table, booking it now." {
			t.Fatalf("frame %+v", got)
		}
		silent(t, ps)
		if len(ls.View().Timeline) != before || len(ps.View().Timeline) != before {
			t.Error("an ephemeral frame must not add anything to the conversation")
		}
	})
}

// Two clients get the same text: it is written once and delivered as it is.
func TestEphemeralFrameIsTheSameForEveryListener(t *testing.T) {
	forEachBinding(t, func(t *testing.T, srv *server.Server, dial dialer) {
		t.Helper()
		a, b := dial(t, alice), dial(t, alice)
		startEphemeral(t, a)
		startEphemeral(t, b)
		conv := newConversation(t, a, "mock")
		sa, err := a.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		sb, err := b.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		// Subscribe returns before the server has registered each listener, so wait for both.
		awaitListenerCount(t, srv, conv, 2)
		if n, err := srv.PublishEphemeral(ctx(t), progress(conv, "run-1/step-1", "Step one is done.")); err != nil || n != 2 {
			t.Fatalf("delivered to %d, %v", n, err)
		}
		fa, fb := frame(t, sa), frame(t, sb)
		ja, _ := json.Marshal(fa)
		jb, _ := json.Marshal(fb)
		if !bytes.Equal(ja, jb) {
			t.Errorf("the clients got different frames:\n%s\n%s", ja, jb)
		}
	})
}

// A frame is never replayed: a client that connects later, or resumes, does not see it.
func TestEphemeralFrameIsNeverReplayed(t *testing.T) {
	forEachBinding(t, func(t *testing.T, srv *server.Server, dial dialer) {
		t.Helper()
		first := dial(t, alice)
		startEphemeral(t, first)
		conv := newConversation(t, first, "mock")
		fs, err := first.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		awaitListeners(t, srv, conv)
		if n, _ := srv.PublishEphemeral(ctx(t), progress(conv, "run-1/plan", "Working on it.")); n != 1 {
			t.Fatalf("delivered to %d", n)
		}
		frame(t, fs)

		// A new connection after the frame: nothing to see.
		late := dial(t, alice)
		startEphemeral(t, late)
		ls, err := late.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		silent(t, ls)
		// A resume from the old view: nothing either.
		prior := fs.View()
		again := dial(t, alice)
		startEphemeral(t, again)
		rs, err := again.Subscribe(ctx(t), conv, &prior)
		if err != nil {
			t.Fatal(err)
		}
		silent(t, rs)
	})
}

// Once a client unsubscribes it is not a listener any more.
func TestEphemeralFrameStopsAfterUnsubscribe(t *testing.T) {
	forEachBinding(t, func(t *testing.T, srv *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		startEphemeral(t, c)
		conv := newConversation(t, c, "mock")
		sub, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Unsubscribe(ctx(t), conv); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for srv.HasListeners(conv) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if srv.HasListeners(conv) {
			t.Fatal("the server still lists a listener after unsubscribe")
		}
		if n, err := srv.PublishEphemeral(ctx(t), progress(conv, "run-1/plan", "Nobody hears this.")); err != nil || n != 0 {
			t.Fatalf("delivered to %d, %v", n, err)
		}
		silent(t, sub)
	})
}

// A client that is not a member of the conversation cannot be a listener, and a frame
// for another person's conversation never reaches it.
func TestEphemeralFrameIsNotDeliveredToOutsiders(t *testing.T) {
	forEachBinding(t, func(t *testing.T, srv *server.Server, dial dialer) {
		t.Helper()
		owner, outsider := dial(t, alice), dial(t, bob)
		startEphemeral(t, owner)
		startEphemeral(t, outsider)
		conv := newConversation(t, owner, "mock")
		if _, err := outsider.Subscribe(ctx(t), conv, nil); err == nil {
			t.Fatal("an outsider subscribed to a conversation")
		}
		if srv.HasListeners(conv) {
			t.Error("the conversation has a listener before the owner subscribed")
		}
		if n, err := srv.PublishEphemeral(ctx(t), progress(conv, "run-1/plan", "private")); err != nil || n != 0 {
			t.Fatalf("delivered to %d, %v", n, err)
		}
	})
}

func TestEphemeralFrameIsValidatedBeforeItIsPublished(t *testing.T) {
	forEachBinding(t, func(t *testing.T, srv *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		startEphemeral(t, c)
		conv := newConversation(t, c, "mock")
		bad := map[string]protocol.EphemeralFrame{
			"no conversation": progress("", "k", "x"),
			"no key":          progress(conv, "", "x"),
			"long key":        progress(conv, strings.Repeat("k", 257), "x"),
			"unknown kind":    {ConversationID: conv, Kind: "typing", Key: "k", Data: json.RawMessage(`{"text":"x"}`)},
			"empty text":      progress(conv, "k", ""),
			"too large":       progress(conv, "k", strings.Repeat("x", protocol.MaxEphemeralDataBytes)),
		}
		for name, f := range bad {
			if _, err := srv.PublishEphemeral(ctx(t), f); err == nil {
				t.Errorf("%s: published", name)
			}
		}
	})
}

// awaitListeners waits until the server has registered a listener for conv. Subscribe returns when
// the client has its answer, which can be before the server's fan-out knows the listener, so a test
// that publishes right after must wait.
func awaitListeners(tb testing.TB, srv *server.Server, conv string) {
	tb.Helper()
	awaitListenerCount(tb, srv, conv, 1)
}

// awaitListenerCount waits until the server has registered want listeners for conv. A single
// listener check is not enough when a test subscribes several clients: one may be registered
// while another is still pending.
func awaitListenerCount(tb testing.TB, srv *server.Server, conv string, want int) {
	tb.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for srv.ListenerCount(conv) < want {
		if time.Now().After(deadline) {
			tb.Fatalf("the server registered %d listeners, want %d", srv.ListenerCount(conv), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
