// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

// heardReader answers "You said: <text>" and records what server.Heard gave it for each message.
type heardReader struct {
	mu   sync.Mutex
	seen map[string][]server.HeardReply
}

func (a *heardReader) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	var mc protocol.MessageContent
	_ = json.Unmarshal(history[len(history)-1].Content, &mc)
	said := protocol.MessageText(mc.Parts)
	a.mu.Lock()
	a.seen[said] = server.Heard(ctx)
	a.mu.Unlock()
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("You said: " + said)}}, nil
}

func (a *heardReader) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

// A voice client marks a reply as cut short; the agent's next turn reads how far it was heard
// (ADR 0038 A8, issue #202), through the real server path.
func TestTheAgentReadsWhatAVoiceClientHeard(t *testing.T) {
	agent := &heardReader{seen: map[string][]server.HeardReply{}}
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Store:  memstore.New(),
		Agents: []server.AgentSpec{{ID: "reader", Version: "1", Display: "Reader", Agent: agent}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	c := bindings[0].setup(t, srv)(t, alice)
	startAs(t, c, protocol.ModalityVoice)
	conv := newConversation(t, c, "reader")
	sub, err := c.Subscribe(ctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendText(ctx(t), conv, "m1", "hello"); err != nil {
		t.Fatal(err)
	}
	nextMessage(t, sub, isMessage) // the person's own message
	reply := nextMessage(t, sub, isMessage)
	cutShort := protocol.HeardContent{Interrupted: true, PlayedMs: 1000, TotalMs: 5000, HeardText: "You said:", Method: protocol.HeardMethodEstimate}
	if r := markHeard(t, c, conv, "h1", reply.EventID, cutShort); r.Disposition != protocol.Accepted {
		t.Fatalf("marker: %+v", r)
	}
	if _, err := c.SendText(ctx(t), conv, "m2", "next"); err != nil {
		t.Fatal(err)
	}
	for {
		if e := nextMessage(t, sub, isMessage); e.Sender != alice.ID {
			break
		}
	}
	agent.mu.Lock()
	defer agent.mu.Unlock()
	if got := agent.seen["hello"]; got != nil {
		t.Errorf("the first turn was told %+v, want nothing", got)
	}
	want := []server.HeardReply{{EventID: reply.EventID, Interrupted: true, PlayedMs: 1000, TotalMs: 5000, HeardText: "You said:"}}
	if got := agent.seen["next"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("the next turn was told %+v, want %+v", got, want)
	}
}
