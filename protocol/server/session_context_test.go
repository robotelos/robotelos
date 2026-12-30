// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

type contextBlockingViewStore struct {
	store.Store
	seen    chan context.Context
	release chan struct{}
	once    sync.Once
}

type contextBoundConn struct{ sends atomic.Int64 }

func (c *contextBoundConn) Send(context.Context, []byte) error {
	c.sends.Add(1)
	return errors.New("unexpected response send")
}
func (*contextBoundConn) Recv(context.Context) ([]byte, error) { return nil, transport.ErrClosed }
func (*contextBoundConn) Close() error                         { return nil }

func (s *contextBlockingViewStore) View(ctx context.Context, _ string, _ func(store.Reader) error) error {
	s.seen <- ctx
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.release:
		return errors.New("test released blocked view")
	}
}

func (s *contextBlockingViewStore) unblock() { s.once.Do(func() { close(s.release) }) }

func TestReadAfterUsesSessionContextForJournalRead(t *testing.T) {
	st := &contextBlockingViewStore{Store: memstore.New(), seen: make(chan context.Context, 1), release: make(chan struct{})}
	srv, err := New(limitCfg(func(c *Config) { c.Store = st }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	t.Cleanup(st.unblock)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	conn := &contextBoundConn{}
	se := &session{s: srv, conn: conn, p: Principal{ID: "par_a", Account: "acct", Via: ViaDirect}, ctx: ctx}
	body, err := json.Marshal(protocol.ReadAfterRequest{ConversationID: "conv_test", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- se.readAfter(protocol.Envelope{ID: "read", Body: body}) }()

	var readCtx context.Context
	select {
	case readCtx = <-st.seen:
	case <-time.After(time.Second):
		t.Fatal("read_after did not reach the journal read")
	}
	if readCtx != ctx {
		st.unblock()
		t.Fatalf("read_after used context %T, want the session context", readCtx)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("read_after after session cancellation = %v, want context.Canceled", err)
		}
		if got := conn.sends.Load(); got != 0 {
			t.Fatalf("read_after attempted %d response sends after cancellation", got)
		}
	case <-time.After(time.Second):
		t.Fatal("read_after did not return after its session context was canceled")
	}
}
