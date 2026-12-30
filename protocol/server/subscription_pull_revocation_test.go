// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

type afterViewGate struct {
	store.Store
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *afterViewGate) View(ctx context.Context, convID string, fn func(store.Reader) error) error {
	err := g.Store.View(ctx, convID, fn)
	g.once.Do(func() {
		close(g.entered)
		select {
		case <-g.release:
		case <-ctx.Done():
		}
	})
	return err
}

func TestPullingSubscriptionDoesNotSendBatchAfterFeedRevocation(t *testing.T) {
	r := newFeedRig(t, nil)
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	conv := r.conversation(alice)
	gate := &afterViewGate{Store: r.srv.store, entered: make(chan struct{}), release: make(chan struct{})}
	r.srv.store = gate
	peer, conn := transport.Pipe()
	se := &session{s: r.srv, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}, ctx: context.Background(), conn: conn, transport: "test"}
	sub := newSubscription(se, conv, 0, false)
	f := &feed{
		s:       r.srv,
		convID:  conv,
		ctx:     t.Context(),
		live:    map[*subscription]struct{}{},
		subs:    map[*subscription]struct{}{},
		members: map[string]bool{"par_a": true},
	}
	sub.f = f
	if !f.register(sub) {
		t.Fatal("could not register the catching-up subscription with its feed")
	}
	done := make(chan bool, 1)
	go func() { done <- sub.pull(context.Background()) }()
	<-gate.entered // membership and journal batch were read; View has not returned

	participant := "par_a"
	var removal []store.StoredEvent
	if err := r.cs.Update(store.AsSystem(context.Background()), conv, func(tx store.Tx) error {
		var err error
		removal, err = tx.Append("par_a", "remove", []protocol.Event{{
			EventID: "remove", Type: protocol.TypeParticipant, StateKey: &participant,
			Content: json.RawMessage(`{"membership":"leave"}`),
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.distribute(removal, true)
	close(gate.release)
	if <-done {
		t.Fatal("pull kept the revoked subscription alive")
	}
	msg, err := peer.Recv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got protocol.Push
	if err := json.Unmarshal(msg, &got); err != nil {
		t.Fatal(err)
	}
	if got.Push != protocol.PushResnapshot {
		t.Fatalf("first push after revocation was %q; want resnapshot, so no stale catch-up frames were sent", got.Push)
	}
	_ = peer.Close()
}

func TestPullingSubscriptionRegistersAcrossStaleLeaveRejoinView(t *testing.T) {
	r := newFeedRig(t, nil)
	alice := r.dial(Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
	conv := r.conversation(alice)
	participant := "par_a"
	appendMembership := func(eventID, membership string) {
		t.Helper()
		if err := r.cs.Update(store.AsSystem(context.Background()), conv, func(tx store.Tx) error {
			_, err := tx.Append("par_a", eventID, []protocol.Event{{
				EventID: eventID, Type: protocol.TypeParticipant, StateKey: &participant,
				Content: json.RawMessage(`{"membership":"` + membership + `"}`),
			}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	appendMembership("leave-before-rejoin", "leave")
	appendMembership("rejoin", "join")

	gate := &afterViewGate{Store: r.srv.store, entered: make(chan struct{}), release: make(chan struct{})}
	r.srv.store = gate
	peer, conn := transport.Pipe()
	se := &session{s: r.srv, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}, ctx: context.Background(), conn: conn, transport: "test"}
	sub := newSubscription(se, conv, 0, false)
	f := &feed{
		s:       r.srv,
		convID:  conv,
		ctx:     t.Context(),
		live:    map[*subscription]struct{}{},
		subs:    map[*subscription]struct{}{},
		members: map[string]bool{"par_a": false}, // the feed observed leave; it has not observed rejoin yet
	}
	sub.f = f
	if !f.register(sub) {
		t.Fatal("stale feed membership prevented an authorized rejoined subscription from registering")
	}
	done := make(chan bool, 1)
	go func() { done <- sub.pull(context.Background()) }()
	<-gate.entered // the authoritative view sees the rejoin; its batch is held before send

	var removal []store.StoredEvent
	if err := r.cs.Update(store.AsSystem(context.Background()), conv, func(tx store.Tx) error {
		var err error
		removal, err = tx.Append("par_a", "remove-after-rejoin", []protocol.Event{{
			EventID: "remove-after-rejoin", Type: protocol.TypeParticipant, StateKey: &participant,
			Content: json.RawMessage(`{"membership":"leave"}`),
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.distribute(removal, true)
	close(gate.release)
	if <-done {
		t.Fatal("rejoined pull kept its subscription alive after the next revocation")
	}
	msg, err := peer.Recv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got protocol.Push
	if err := json.Unmarshal(msg, &got); err != nil {
		t.Fatal(err)
	}
	if got.Push != protocol.PushResnapshot {
		t.Fatalf("first push after the second leave was %q; want resnapshot", got.Push)
	}
	_ = peer.Close()
}
