// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// Lease timing, tested in a synctest bubble: the clock is fake, so a lease of
// half a minute and a turn of ten minutes cost no real time, and the order of
// events is exact. The in-memory store reads time.Now, which the bubble replaces.
// (PostgreSQL decides lease expiry with the database clock; the bubble cannot
// reach it, which is why those cases are in the integration tests.)

// agentFunc is an agent made of a function; calls counts its Reply calls.
type agentFunc struct {
	calls atomic.Int32
	reply func(ctx context.Context) (protocol.AgentTurn, error)
}

func (a *agentFunc) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	a.calls.Add(1)
	return a.reply(ctx)
}

func (a *agentFunc) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return a.Reply(ctx, h)
}

func answer(text string) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(text)}}, nil
}

var leasePrincipal = server.Principal{ID: "par_lease", Account: "acct_lease", Display: "Lease", Via: server.ViaDirect}

// leaseLength is the turn lease of every server in these tests.
const leaseLength = 30 * time.Second

func leaseServer(t *testing.T, st store.Store, agent server.Agent) *server.Server {
	t.Helper()
	srv, err := server.New(server.Config{
		Store:     st,
		Agents:    []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: agent}},
		TurnLease: leaseLength,
		TurnPoll:  time.Second,
		Workers:   1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// queueTurn creates a conversation and one message through a server that runs no turns.
func queueTurn(t *testing.T, st store.Store) string {
	t.Helper()
	front, err := server.New(server.Config{
		Store:   st,
		Agents:  []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: &agentFunc{reply: func(context.Context) (protocol.AgentTurn, error) { return answer("unused") }}}},
		Workers: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer front.Close()
	a, b := transport.Pipe()
	go func() { _ = front.Serve(context.Background(), b, leasePrincipal) }()
	c := client.New(a)
	defer func() { _ = c.Close() }()
	ctx := context.Background()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "lease"}}); err != nil {
		t.Fatal(err)
	}
	content, _ := json.Marshal(protocol.CreateConversationContent{Kind: "direct", Participants: []protocol.ParticipantRef{{AgentID: "mock"}}})
	created, err := c.Command(ctx, protocol.Command{CommandID: "create", Type: protocol.CmdCreateConversation, Content: content})
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	if rcp, err := c.SendText(ctx, created.ConversationID, "m1", "hello"); err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("send: %+v %v", rcp, err)
	}
	return created.ConversationID
}

func agentReplies(t *testing.T, st store.Store, conv string) int {
	t.Helper()
	n := 0
	err := st.View(store.WithAccount(context.Background(), leasePrincipal.Account), conv, func(r store.Reader) error {
		for _, m := range r.Messages(r.Head()) {
			if m.Sender != leasePrincipal.ID {
				n++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A worker that is alive keeps its lease with heartbeats, however long the turn
// takes: a second worker polling the whole time never takes the turn.
func TestHeartbeatKeepsALongTurnWithItsWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const lease, turn = leaseLength, 4 * time.Minute // a turn may not run past 5 minutes
		st := memstore.New()
		conv := queueTurn(t, st)

		slow := &agentFunc{reply: func(ctx context.Context) (protocol.AgentTurn, error) {
			select {
			case <-time.After(turn):
				return answer("slow worker's answer")
			case <-ctx.Done():
				return protocol.AgentTurn{}, ctx.Err()
			}
		}}
		rival := &agentFunc{reply: func(context.Context) (protocol.AgentTurn, error) { return answer("rival's answer") }}
		a := leaseServer(t, st, slow)
		defer a.Close()
		for slow.calls.Load() == 0 { // the first worker claims the turn
			time.Sleep(time.Second)
		}
		b := leaseServer(t, st, rival)
		defer b.Close()

		time.Sleep(turn + time.Minute) // ten lease periods
		if got := rival.calls.Load(); got != 0 {
			t.Fatalf("the second worker took a turn whose worker was alive and heartbeating (%d calls)", got)
		}
		if got := agentReplies(t, st, conv); got != 1 {
			t.Fatalf("%d replies, want exactly 1", got)
		}
	})
}

// A worker that stops (its process is gone, so no heartbeat) loses the turn once
// its lease has run out, and not before. The second worker answers once.
func TestLeaseExpiryHandsTheTurnToAnotherWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const lease = leaseLength
		st := memstore.New()
		conv := queueTurn(t, st)

		stuck := &agentFunc{reply: func(ctx context.Context) (protocol.AgentTurn, error) {
			<-ctx.Done()
			return protocol.AgentTurn{}, ctx.Err()
		}}
		a := leaseServer(t, st, stuck)
		for stuck.calls.Load() == 0 {
			time.Sleep(time.Second)
		}
		died := time.Now()
		a.Close() // the worker stops; it does not release the turn

		rival := &agentFunc{reply: func(context.Context) (protocol.AgentTurn, error) { return answer("rival's answer") }}
		b := leaseServer(t, st, rival)
		defer b.Close()

		time.Sleep(lease / 2)
		if rival.calls.Load() != 0 {
			t.Fatalf("the turn was taken after %v, before its lease of %v had run out", time.Since(died), lease)
		}
		for rival.calls.Load() == 0 && time.Since(died) < 3*lease {
			time.Sleep(time.Second)
		}
		took := time.Since(died)
		if rival.calls.Load() == 0 {
			t.Fatalf("the turn was not taken within %v", 3*lease)
		}
		if took < lease/2 || took > 2*lease {
			t.Fatalf("the turn was taken after %v, want about the lease of %v", took, lease)
		}
		time.Sleep(5 * time.Second)
		if got := agentReplies(t, st, conv); got != 1 {
			t.Fatalf("%d replies, want exactly 1", got)
		}
	})
}
