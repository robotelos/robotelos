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

type silentAgent struct{ called chan struct{} }

func (a silentAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	a.called <- struct{}{}
	return protocol.AgentTurn{Silent: true}, nil
}

func (a silentAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Silent: true}, nil
}

// A silent turn is a decision to say nothing: the turn completes, no event is
// written, and the turn is not run again.
func TestSilentTurnWritesNothingAndCompletes(t *testing.T) {
	ms := memstore.New()
	ag := silentAgent{called: make(chan struct{}, 4)}
	srv, err := New(Config{
		Store: ms, Workers: 1, TurnPoll: 10 * time.Millisecond,
		Agents: []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: ag}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, testPrincipal) }()
	call := func(id string, cmd protocol.Command) protocol.Receipt {
		body, _ := json.Marshal(cmd)
		req, _ := json.Marshal(protocol.Request{ID: id, Op: protocol.OpCommand, Body: body})
		if err := a.Send(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		for {
			m, err := a.Recv(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var env protocol.Envelope
			if json.Unmarshal(m, &env) == nil && env.Kind() == "response" && env.ID == id {
				var r protocol.Receipt
				_ = json.Unmarshal(env.Result, &r)
				return r
			}
		}
	}
	initBody, _ := json.Marshal(protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	req, _ := json.Marshal(protocol.Request{ID: "init", Op: protocol.OpInitialize, Body: initBody})
	_ = a.Send(context.Background(), req)
	if _, err := a.Recv(context.Background()); err != nil {
		t.Fatal(err)
	}
	created := call("c", protocol.Command{
		CommandID: "c1", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	})
	call("m", protocol.Command{
		CommandID: "m1", Type: protocol.CmdSubmitMessage, ConversationID: created.ConversationID,
		Content: json.RawMessage(`{"parts":[{"text":"talking to someone else"}]}`),
	})

	select {
	case <-ag.called:
	case <-time.After(5 * time.Second):
		t.Fatal("the agent was never asked")
	}
	time.Sleep(150 * time.Millisecond) // time to commit, and to wrongly run again
	var head uint64
	if err := ms.View(store.AsSystem(context.Background()), created.ConversationID, func(r store.Reader) error { head = r.Head(); return nil }); err != nil {
		t.Fatal(err)
	}
	if head != 4 { // conversation, owner, agent, the user's message
		t.Errorf("head is %d: a silent turn must write nothing", head)
	}
	if turn, _ := ms.ClaimTurn(context.Background(), "x", time.Minute); turn != nil {
		t.Errorf("the silent turn was left claimable: %+v", turn)
	}
	if len(ag.called) != 0 {
		t.Error("the silent turn ran more than once")
	}
}
