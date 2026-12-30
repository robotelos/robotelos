// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

type answeringAgent struct{ fuzzAgent }

var testPrincipal = Principal{ID: "par_t", Account: "acct_t", Display: "T", Via: ViaDirect}

// A turn that was claimed too often is not run again: it ends as a failed
// outcome, so a poisonous turn cannot loop for ever.
func TestTurnOverTheAttemptLimitEndsAsAFailedOutcome(t *testing.T) {
	ms := memstore.New()
	agents := []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: answeringAgent{}}}
	front, err := New(Config{Store: ms, Agents: agents, Workers: -1}) // takes commands, runs no turns
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(front.Close)

	a, b := transport.Pipe()
	go func() { _ = front.Serve(context.Background(), b, testPrincipal) }()
	call := func(op string, body any) protocol.Envelope {
		raw, _ := json.Marshal(body)
		req, _ := json.Marshal(protocol.Request{ID: op, Op: op, Body: raw})
		if err := a.Send(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		for {
			m, err := a.Recv(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var env protocol.Envelope
			if json.Unmarshal(m, &env) == nil && env.Kind() == "response" && env.ID == op {
				return env
			}
		}
	}
	call(protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	create := call(protocol.OpCommand, protocol.Command{
		CommandID: "c1", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	})
	var rcp protocol.Receipt
	_ = json.Unmarshal(create.Result, &rcp)
	if rcp.ConversationID == "" {
		t.Fatalf("create: %+v", create)
	}
	call(protocol.OpCommand, protocol.Command{
		CommandID: "m1", Type: protocol.CmdSubmitMessage, ConversationID: rcp.ConversationID,
		Content: json.RawMessage(`{"parts":[{"text":"hi"}]}`),
	})

	// Two workers die while holding the turn: two claims, each with an expired lease.
	for i := range 2 {
		got, err := ms.ClaimTurn(context.Background(), "doomed", time.Millisecond)
		if err != nil || got == nil || got.Attempts != i+1 {
			t.Fatalf("claim %d: %+v %v", i, got, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// A process that allows one attempt picks it up as attempt 3 and gives up.
	runner, err := New(Config{Store: ms, Agents: agents, Workers: 1, MaxTurnAttempts: 1, TurnPoll: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var failed bool
		_ = ms.View(store.AsSystem(context.Background()), rcp.ConversationID, func(r store.Reader) error {
			for _, st := range r.Range(0, 100) {
				if st.Event.Type == protocol.TypeOutcome && json.Valid(st.Event.Content) {
					var oc protocol.OutcomeContent
					if json.Unmarshal(st.Event.Content, &oc) == nil && oc.Status == "failed" {
						failed = true
					}
				}
			}
			return nil
		})
		if failed {
			if got, _ := ms.ClaimTurn(context.Background(), "x", time.Minute); got != nil {
				t.Fatalf("the dead-lettered turn must be done, but it is claimable: %+v", got)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("a turn over the attempt limit must end as a failed outcome")
}
