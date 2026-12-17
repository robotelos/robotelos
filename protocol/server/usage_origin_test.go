// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/usage"
)

// accountStore stands for a store that knows the account of a turn, as the PostgreSQL store does.
type accountStore struct{ store.Store }

func (s accountStore) ClaimTurn(ctx context.Context, owner string, lease time.Duration) (*store.Turn, error) {
	t, err := s.Store.ClaimTurn(ctx, owner, lease)
	if t != nil {
		t.AccountID = "acct_1"
	}
	return t, err
}

type originAgent struct {
	mu   sync.Mutex
	seen []*usage.Origin
}

func (a *originAgent) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	o, _ := usage.From(ctx)
	a.mu.Lock()
	a.seen = append(a.seen, o)
	a.mu.Unlock()
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("ok")}}, nil
}

func (a *originAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

func runOriginTurn(t *testing.T, ms store.Store, class func(*store.Turn) string) *usage.Origin {
	t.Helper()
	ag := &originAgent{}
	h := newTurnHarness(t, ms, Config{Workers: 1, TrafficClass: class, Agents: []AgentSpec{{}}}, ag)
	h.send("m1", "hello")
	h.waitResults(1)
	ag.mu.Lock()
	defer ag.mu.Unlock()
	if len(ag.seen) != 1 {
		t.Fatalf("the agent ran %d times", len(ag.seen))
	}
	return ag.seen[0]
}

// The agent of a turn sees where its model calls come from: the account, the turn, the attempt and the class.
func TestTheAgentOfATurnSeesTheOriginOfItsModelCalls(t *testing.T) {
	o := runOriginTurn(t, accountStore{memstore.New()}, func(*store.Turn) string { return usage.ClassLive })
	if o == nil {
		t.Fatal("no origin in the context of the agent")
	}
	if o.AccountID != "acct_1" || o.TrafficClass != usage.ClassLive || o.TurnID == "" || o.ConversationID == "" || o.Attempt != 1 || o.AgentID != "mock" {
		t.Fatalf("origin %+v", o)
	}
}

// Without a class, or without an account, there is no origin: the calls are then unattributed, never live.
func TestATurnWithoutAClassOrAnAccountHasNoOrigin(t *testing.T) {
	if o := runOriginTurn(t, accountStore{memstore.New()}, nil); o != nil {
		t.Errorf("origin %+v without a class", o)
	}
	if o := runOriginTurn(t, accountStore{memstore.New()}, func(*store.Turn) string { return "" }); o != nil {
		t.Errorf("origin %+v for an empty class", o)
	}
	if o := runOriginTurn(t, memstore.New(), func(*store.Turn) string { return usage.ClassLive }); o != nil {
		t.Errorf("origin %+v for a store with no accounts", o)
	}
}
