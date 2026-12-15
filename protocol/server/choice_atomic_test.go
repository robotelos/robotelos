// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

var errInjected = errors.New("injected append failure")

// failingAppendStore fails every Append of one event type once it is armed, inside the
// transaction, as a full disk or a lost connection would.
type failingAppendStore struct {
	*memstore.Store
	failType string
	armed    atomic.Bool
	failures atomic.Int32
}

func (f *failingAppendStore) Update(ctx context.Context, convID string, fn func(store.Tx) error) error {
	return f.Store.Update(ctx, convID, func(tx store.Tx) error { return fn(&failingAppendTx{Tx: tx, owner: f}) })
}

type failingAppendTx struct {
	store.Tx
	owner *failingAppendStore
}

func (x *failingAppendTx) Append(origin, commandID string, events []protocol.Event) ([]store.StoredEvent, error) {
	if x.owner.armed.Load() {
		for _, e := range events {
			if e.Type == x.owner.failType {
				x.owner.failures.Add(1)
				return nil, errInjected
			}
		}
	}
	return x.Tx.Append(origin, commandID, events)
}

// A choice turn is one transaction: when the question message or the surface cannot be
// written, no choice obligation (and no half of the turn) stays in the journal.
func TestChoiceTurnLeavesNothingWhenAWriteFails(t *testing.T) {
	for _, failType := range []string{protocol.TypeMessage, protocol.TypeSurface} {
		t.Run(failType, func(t *testing.T) {
			fs := &failingAppendStore{Store: memstore.New(), failType: failType}
			ag := &scriptedAgent{steps: []func(context.Context) (protocol.AgentTurn, error){
				func(context.Context) (protocol.AgentTurn, error) {
					return protocol.AgentTurn{
						Parts:  []protocol.Part{protocol.TextPart("Which one?")},
						Choice: &protocol.ChoiceRequest{Options: []protocol.Option{{ID: "tea", Label: "Tea"}, {ID: "coffee", Label: "Coffee"}}},
					}, nil
				},
			}}
			// No worker while the conversation is set up, so the failure hits the turn's commit.
			h := newTurnHarness(t, fs, Config{Workers: -1, Agents: []AgentSpec{{}}}, ag)
			h.send("m1", "pick")
			head := h.head()
			fs.armed.Store(true)
			runner, err := New(Config{
				Store: fs, Workers: 1, TurnPoll: 10 * time.Millisecond, TurnLease: time.Minute,
				Agents: []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: ag}},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(runner.Close)

			deadline := time.Now().Add(5 * time.Second)
			for fs.failures.Load() == 0 && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if fs.failures.Load() == 0 {
				t.Fatal("the choice turn never reached the failing write")
			}
			fs.armed.Store(false)
			runner.Close()
			if got := h.head(); got != head {
				t.Errorf("head moved from %d to %d: a failed choice turn must leave the journal as it was", head, got)
			}
			err = fs.View(store.AsSystem(context.Background()), h.conv, func(r store.Reader) error {
				for _, st := range r.Range(0, 1000) {
					switch st.Event.Type {
					case protocol.TypeObligation, protocol.TypeSurface:
						t.Errorf("%s left in the journal after a failed turn", st.Event.Type)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func (h *turnHarness) head() uint64 {
	h.t.Helper()
	var head uint64
	if err := h.ms.View(store.AsSystem(context.Background()), h.conv, func(r store.Reader) error { head = r.Head(); return nil }); err != nil {
		h.t.Fatal(err)
	}
	return head
}
