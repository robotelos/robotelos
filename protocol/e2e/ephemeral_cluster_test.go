// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
)

// cluster is two server processes that share one store, one presence and one bus, as two
// servers on one database do.
type cluster struct {
	a, b     *server.Server
	presence *memstore.Presence
	bus      *memstore.Bus
}

func newCluster(t *testing.T, lease time.Duration) *cluster {
	t.Helper()
	st, presence, bus := memstore.New(), memstore.NewPresence(nil), memstore.NewBus()
	mk := func() *server.Server {
		s, err := server.New(server.Config{
			Store: st, Presence: presence, Bus: bus, PresenceLease: lease,
			Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	cl := &cluster{a: mk(), b: mk(), presence: presence, bus: bus}
	eventually(t, "both servers to subscribe to the bus", func() bool { return bus.Subscribers() == 2 })
	return cl
}

func connectTo(t *testing.T, srv *server.Server, p server.Principal) *client.Client {
	t.Helper()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, p) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// A frame published in one process reaches the clients of both, once each and the same.
func TestEphemeralFrameReachesClientsOfEveryServerOnce(t *testing.T) {
	cl := newCluster(t, 30*time.Second)
	onA, onB := connectTo(t, cl.a, alice), connectTo(t, cl.b, alice)
	startEphemeral(t, onA)
	startEphemeral(t, onB)
	conv := newConversation(t, onA, "mock")
	sa, err := onA.Subscribe(ctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := onB.Subscribe(ctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Subscribe returns when the client has its answer, which can be before a server's fan-out
	// knows the listener; a frame published right after would reach nobody. Wait, as the tests
	// in ephemeral_test.go do.
	awaitListeners(t, cl.a, conv)
	awaitListeners(t, cl.b, conv)

	n, err := cl.a.PublishEphemeral(ctx(t), progress(conv, "run-1/plan", "Found a table, booking it now."))
	if err != nil || n != 1 {
		t.Fatalf("server A delivered to %d of its own clients, %v", n, err)
	}
	fa, fb := frame(t, sa), frame(t, sb)
	ja, _ := json.Marshal(fa)
	jb, _ := json.Marshal(fb)
	if !bytes.Equal(ja, jb) {
		t.Errorf("the clients of the two servers got different frames:\n%s\n%s", ja, jb)
	}
	silent(t, sa) // server A must not deliver its own frame a second time when the bus returns it
	silent(t, sb)
}

// A producer that is not a server (the engine) asks the shared presence and publishes on
// the shared bus; the servers deliver. When nobody listens it can tell and spend nothing.
func TestAProducerWithoutAServerSeesListenersAndReachesThem(t *testing.T) {
	cl := newCluster(t, 30*time.Second)
	pub := server.EphemeralPublisher{Presence: cl.presence, Bus: cl.bus, Origin: "engine"}

	user := connectTo(t, cl.b, alice)
	startEphemeral(t, user)
	conv := newConversation(t, user, "mock")
	if on, err := pub.Listening(ctx(t), alice.Account, conv); err != nil || on {
		t.Fatalf("listening before anybody subscribed: %v, %v", on, err)
	}
	sub, err := user.Subscribe(ctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the listener to appear in the presence", func() bool {
		on, _ := pub.Listening(ctx(t), alice.Account, conv)
		return on
	})
	if on, _ := pub.Listening(ctx(t), "acct_other", conv); on {
		t.Error("another account sees this listener")
	}

	if err := pub.Publish(ctx(t), progress(conv, "run-1/step-1", "Step one is done.")); err != nil {
		t.Fatal(err)
	}
	got := frame(t, sub)
	if p, _ := got.Progress(); p.Text != "Step one is done." {
		t.Fatalf("%+v", got)
	}

	// Once the client leaves, the producer is told nobody listens, so it need not write anything.
	if err := user.Unsubscribe(ctx(t), conv); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the listener to leave the presence", func() bool {
		on, _ := pub.Listening(ctx(t), alice.Account, conv)
		return !on
	})
}

// A client that did not ask for ephemeral frames is not a listener: a producer must not
// believe it can reach somebody through it.
func TestAClientThatCannotReceiveIsNotAListener(t *testing.T) {
	cl := newCluster(t, 30*time.Second)
	plain := connectTo(t, cl.a, alice)
	start(t, plain)
	conv := newConversation(t, plain, "mock")
	if _, err := plain.Subscribe(ctx(t), conv, nil); err != nil {
		t.Fatal(err)
	}
	pub := server.EphemeralPublisher{Presence: cl.presence, Bus: cl.bus}
	time.Sleep(200 * time.Millisecond)
	if on, err := pub.Listening(ctx(t), alice.Account, conv); err != nil || on {
		t.Fatalf("a client without ephemeral frames counts as a listener: %v, %v", on, err)
	}
	if on, _ := cl.a.Listening(ctx(t), conv); on {
		t.Error("the server counts a client without ephemeral frames as a listener")
	}
}
