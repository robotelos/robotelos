// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

type gatedViewStore struct {
	store.Store
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (s *gatedViewStore) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	if s.armed.Swap(false) {
		close(s.entered)
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.Store.View(ctx, id, fn)
}

type admissionTestConn struct {
	active atomic.Bool
	sends  atomic.Int64
}

func (*admissionTestConn) Recv(context.Context) ([]byte, error) { return nil, transport.ErrClosed }
func (c *admissionTestConn) Send(context.Context, []byte) error { c.sends.Add(1); return nil }
func (*admissionTestConn) Close() error                         { return nil }
func (c *admissionTestConn) AdmitRequest(string) bool           { return c.active.Load() }

func TestCanceledSSESubscribeDoesNotStartSubscription(t *testing.T) {
	blocked := &gatedViewStore{Store: memstore.New(), entered: make(chan struct{}), release: make(chan struct{})}
	rig := newFeedRig(t, func(c *Config) { c.Store = blocked })
	owner := rig.dial(Principal{ID: "par_owner", Account: "acct", Via: ViaDirect})
	created, err := owner.CreateGroup(context.Background(), "create-subscribe-admission", "admission", "mock")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create group: %+v, %v", created, err)
	}
	conn := &admissionTestConn{}
	conn.active.Store(true)
	se := &session{s: rig.srv, conn: conn, p: Principal{ID: "par_owner", Account: "acct", Via: ViaDirect}, ctx: rig.srv.ctx, subs: map[string]*subscriptionGeneration{}}
	body, err := json.Marshal(protocol.SubscribeRequest{ConversationID: created.ConversationID})
	if err != nil {
		t.Fatal(err)
	}
	blocked.armed.Store(true)
	done := make(chan error, 1)
	go func() { done <- se.subscribe(protocol.Envelope{ID: "subscribe-1", Body: body}) }()
	select {
	case <-blocked.entered:
	case <-time.After(time.Second):
		t.Fatal("subscribe did not reach the gated snapshot read")
	}
	conn.active.Store(false) // the SSE POST caller disconnects during the read
	close(blocked.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("subscribe returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("subscribe did not finish after releasing the snapshot")
	}
	se.mu.Lock()
	n := len(se.subs)
	se.mu.Unlock()
	if n != 0 {
		t.Fatalf("canceled subscribe replaced the generation; active subscriptions = %d", n)
	}
	if got := conn.sends.Load(); got != 0 {
		t.Fatalf("canceled subscribe attempted %d response sends, want none", got)
	}
}
