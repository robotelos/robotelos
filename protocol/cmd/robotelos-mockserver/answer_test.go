// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
)

// The answering agent keeps every part of the server's Agent port of the mock agent and adds the acknowledgement.
var (
	_ server.Agent        = answeringAgent{}
	_ server.Acknowledger = answeringAgent{}
)

// call is one conversation with the answering agent over a connection of one kind (voice or adapter).
type call struct {
	t    *testing.T
	c    *client.Client
	sub  *client.Subscription
	conv string
}

func newCall(t *testing.T, kind string) *call {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Store:  memstore.New(),
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: answeringAgent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() {
		_ = srv.Serve(context.Background(), b, server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"})
	}()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	k := &call{t: t, c: c}
	if _, err := c.Initialize(k.ctx(), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "t", Kind: kind}}); err != nil {
		t.Fatal(err)
	}
	r, err := c.CreateConversation(k.ctx(), "create", "mock", "test")
	if err != nil || r.Disposition != protocol.Accepted {
		t.Fatalf("create conversation: %+v %v", r, err)
	}
	k.conv = r.ConversationID
	if k.sub, err = c.Subscribe(k.ctx(), k.conv, nil); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k *call) ctx() context.Context {
	c, cancel := context.WithTimeout(k.t.Context(), 10*time.Second)
	k.t.Cleanup(cancel)
	return c
}

func (k *call) say(text string) {
	k.t.Helper()
	if rc, err := k.c.SendText(k.ctx(), k.conv, protocol.NewID("cmd"), text); err != nil || rc.Disposition != protocol.Accepted {
		k.t.Fatalf("say %q: %+v %v", text, rc, err)
	}
}

// next waits for the next event that want accepts.
func (k *call) next(want func(protocol.Event) bool) protocol.Event {
	k.t.Helper()
	for {
		f, err := k.sub.Next(k.ctx())
		if err != nil {
			k.t.Fatalf("next frame: %v", err)
		}
		if want(f.Event) {
			return f.Event
		}
	}
}

// agentSaid waits for an agent message that contains s.
func (k *call) agentSaid(s string) {
	k.t.Helper()
	k.next(func(e protocol.Event) bool {
		if e.Type != protocol.TypeMessage || e.Sender == "par_e2e" {
			return false
		}
		var mc protocol.MessageContent
		return json.Unmarshal(e.Content, &mc) == nil && strings.Contains(protocol.MessageText(mc.Parts), s)
	})
}

// choice raises a choice with the words given and returns its obligation ID.
func (k *call) choice(words string) string {
	k.t.Helper()
	k.say(words)
	return *k.next(func(e protocol.Event) bool { return e.Type == protocol.TypeObligation }).StateKey
}

// obligation waits until the choice is at the version given and returns it.
func (k *call) obligation(id string, version int) protocol.ObligationContent {
	k.t.Helper()
	for {
		if oc, ok := k.sub.View().Obligation(id); ok && oc.Version == version {
			return oc
		}
		k.next(func(e protocol.Event) bool { return e.Type == protocol.TypeObligation && *e.StateKey == id })
	}
}

// heard marks the current question of the choice as heard, as the voice gateway does once it has played it.
func (k *call) heard(id string, version int) {
	k.t.Helper()
	oc := k.obligation(id, version)
	if rc, err := k.c.MarkHeard(k.ctx(), k.conv, protocol.NewID("cmd"), oc.QuestionEventID, protocol.HeardContent{PlayedMs: 600, TotalMs: 1000}); err != nil || rc.Disposition != protocol.Accepted {
		k.t.Fatalf("marker: %+v %v", rc, err)
	}
}

func (k *call) answered(id string) protocol.ObligationContent {
	k.t.Helper()
	k.next(func(e protocol.Event) bool {
		return e.Type == protocol.TypeObligation && *e.StateKey == id && strings.Contains(string(e.Content), `"answered"`)
	})
	oc, _ := k.sub.View().Obligation(id)
	return oc
}

// A spoken answer that is exactly an option of a question the person heard binds, and the agent says what was chosen.
func TestASpokenOptionBindsToAHeardQuestionAndIsAcknowledged(t *testing.T) {
	k := newCall(t, "voice")
	id := k.choice("longpick tea,coffee")
	k.heard(id, 1)
	k.say("tea")
	if oc := k.answered(id); oc.Answer == nil || oc.Answer.OptionID != "tea" || oc.Answer.Source != "voice" {
		t.Fatalf("answer %+v", oc)
	}
	k.agentSaid("You chose: tea")
}

// A spoken answer to a question the person has not heard is refused by the server; the agent asks the choice again in a
// short question with the marker "Once more", and the answer after that question was heard binds.
func TestAnAnswerToAnUnheardQuestionIsRefusedAndTheChoiceAskedAgain(t *testing.T) {
	k := newCall(t, "voice")
	id := k.choice("longpick tea,coffee")
	k.say("tea")
	v2 := k.obligation(id, 2)
	if q := protocol.MessageText(v2.Prompt); !strings.HasPrefix(q, "Once more:") || len(strings.Fields(q)) > 10 || v2.Status != protocol.ObligationOpen {
		t.Fatalf("re-asked choice %+v (%q)", v2, q)
	}
	k.heard(id, 2)
	k.say("Tea.")
	if oc := k.answered(id); oc.Answer == nil || oc.Answer.OptionID != "tea" || oc.Answer.Source != "voice" || oc.Version != 3 {
		t.Fatalf("answer %+v", oc)
	}
	k.agentSaid("You chose: tea")
}

// After the server's cap of re-asks the answer gets the echo of the mock agent, and the choice stays open.
func TestAfterTheCapOfReasksTheAnswerIsEchoed(t *testing.T) {
	k := newCall(t, "voice")
	id := k.choice("longpick tea,coffee")
	k.say("tea")
	k.obligation(id, 2)
	k.say("tea")
	k.obligation(id, 3)
	k.say("tea")
	k.agentSaid("You said: tea")
	if oc, _ := k.sub.View().Obligation(id); oc.Version != 3 || oc.Status != protocol.ObligationOpen {
		t.Fatalf("choice %+v", oc)
	}
}

// Only a message that is exactly an option binds: "the second one" and "stop right now" get the echo as before, and "pick"
// keeps its short question.
func TestOnlyAnExactOptionBindsAndPickIsUnchanged(t *testing.T) {
	k := newCall(t, "voice")
	id := k.choice("pick tea,coffee")
	if q := protocol.MessageText(k.obligation(id, 1).Prompt); q != "Which one do you want?" {
		t.Fatalf("pick asked %q", q)
	}
	k.heard(id, 1)
	for _, s := range []string{"the second one", "stop right now"} {
		k.say(s)
		k.agentSaid("You said: " + s)
	}
	if oc, _ := k.sub.View().Obligation(id); oc.Version != 1 || oc.Status != protocol.ObligationOpen {
		t.Fatalf("choice %+v", oc)
	}
}

// A typed option binds without a marker (the heard rule is for speech) and is acknowledged by its label.
func TestATypedOptionBindsByItsLabel(t *testing.T) {
	k := newCall(t, "adapter")
	id := k.choice("longpick Tea,Coffee")
	k.say("Coffee")
	if oc := k.answered(id); oc.Answer == nil || oc.Answer.OptionID != "coffee" || oc.Answer.Source != "text" {
		t.Fatalf("answer %+v", oc)
	}
	k.agentSaid("You chose: Coffee")
}

// The mock server serves the answering agent: a typed option of a long choice is acknowledged over WebSocket.
func TestTheMockServerServesTheAnsweringAgent(t *testing.T) {
	addr, stop := start(t, map[string]string{"ROBOTELOS_MOCK_TOKEN": "mock-token"}, "--listen", "127.0.0.1:0")
	defer stop()
	ctx := t.Context()
	c, err := robotelos.Connect(ctx, robotelos.Options{Transport: dial.WebSocket, URL: "ws://" + addr + "/v1/ws", Token: "mock-token", ClientName: "t"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	conv, err := c.Start(ctx, "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	if reply, err := conv.Ask(ctx, "longpick tea,coffee"); err != nil || reply.Text != mockagent.LongQuestion {
		t.Fatalf("longpick: %q %v", reply.Text, err)
	}
	if reply, err := conv.Ask(ctx, "tea"); err != nil || !strings.Contains(reply.Text, "You chose: tea") {
		t.Fatalf("tea: %q %v", reply.Text, err)
	}
}

// A message of end punctuation only says no option: it gets the echo, and the heard choice stays open.
func TestAMessageWithoutWordsIsEchoedAndBindsNothing(t *testing.T) {
	k := newCall(t, "voice")
	id := k.choice("longpick tea,coffee")
	k.heard(id, 1)
	k.say(".")
	k.agentSaid("You said: .")
	if oc, _ := k.sub.View().Obligation(id); oc.Version != 1 || oc.Status != protocol.ObligationOpen {
		t.Fatalf("choice %+v", oc)
	}
}

// The text helpers of the answering agent on the input no conversation with the server reaches: fewer than two options,
// content that is not a message, and an option no message lists.
func TestTheTextHelpersOfTheAnsweringAgent(t *testing.T) {
	event := func(content string) protocol.Event { return protocol.Event{Content: json.RawMessage(content)} }
	pick := event(`{"parts":[{"text":"pick Tea,Coffee"}]}`)
	for _, tc := range []struct {
		name, got, want string
	}{
		{"labels of one option", labels([]protocol.Option{{ID: "tea", Label: "tea"}}), "tea"},
		{"labels of no option", labels(nil), ""},
		// The history is searched from its end, so the event that is not JSON comes before the match.
		{"label behind an event that is not JSON", optionLabel([]protocol.Event{pick, event("not JSON")}, "tea"), "Tea"},
		{"label no message lists", optionLabel([]protocol.Event{event(`{"parts":[{"text":"hello"}]}`)}, "tea"), "tea"},
		{"words of an empty history", spokenWords(nil), ""},
		{"words of content that decodes only in part", spokenWords([]protocol.Event{event(`{"parts":[{"text":"tea"},5]}`)}), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
