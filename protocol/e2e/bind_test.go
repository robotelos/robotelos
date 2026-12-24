// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
)

// bindingAgent raises choices like the mock agent and binds a message that is exactly the
// label of one option of an open choice, as the real agent's binder does for clear answers.
type bindingAgent struct{ mockagent.Agent }

func (a bindingAgent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	last := history[len(history)-1]
	var mc protocol.MessageContent
	_ = json.Unmarshal(last.Content, &mc)
	said := ""
	if len(mc.Parts) > 0 && mc.Parts[0].Text != nil {
		said = strings.ToLower(strings.TrimSpace(*mc.Parts[0].Text))
	}
	for _, c := range server.OpenChoices(ctx) {
		for _, o := range c.Options {
			if strings.EqualFold(o.Label, said) {
				return protocol.AgentTurn{Answers: &protocol.AnswerEffect{ObligationID: c.ObligationID, Version: c.Version, OptionID: o.ID}}, nil
			}
		}
	}
	return a.Agent.Reply(ctx, history)
}

func answered(e protocol.Event) bool {
	return e.Type == protocol.TypeObligation && strings.Contains(string(e.Content), `"answered"`)
}

func TestASpokenAnswerIsBoundAndRecordedWithItsSource(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "binder")
		sub, _ := c.Subscribe(ctx(t), conv, nil)
		oblID := startChoice(t, c, sub, conv, "Tea,Coffee")

		said, err := c.SendText(ctx(t), conv, "say-coffee", "coffee")
		if err != nil {
			t.Fatal(err)
		}
		nextMessage(t, sub, answered)
		got, _ := sub.View().Obligation(oblID)
		if got.Status != protocol.ObligationAnswered || got.Answer.OptionID != "coffee" || got.Answer.Source != "text" ||
			got.Answer.ViaEvent != said.Events[0] || got.Version != 2 {
			t.Fatalf("obligation %+v, message %v", got, said.Events)
		}
		// The surface was revised, and the tap that comes too late is stale.
		nextMessage(t, sub, func(e protocol.Event) bool {
			return e.Type == protocol.TypeSurface && strings.Contains(string(e.Content), "Chosen: Coffee")
		})
		// The agent words the acknowledgement; the server only applied the answer.
		nextMessage(t, sub, func(e protocol.Event) bool {
			return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "Got it: coffee")
		})
		r, err := c.SelectOption(ctx(t), sub, oblID, "tea")
		if err != nil || r.Disposition == protocol.Accepted {
			t.Fatalf("a tap after the spoken answer: %+v %v", r, err)
		}
	})
}

func TestATapThatWonIsNotOverwrittenByALaterSpokenAnswer(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "binder")
		sub, _ := c.Subscribe(ctx(t), conv, nil)
		oblID := startChoice(t, c, sub, conv, "Tea,Coffee")
		if r, err := c.SelectOption(ctx(t), sub, oblID, "tea"); err != nil || r.Disposition != protocol.Accepted {
			t.Fatalf("tap: %+v %v", r, err)
		}
		nextMessage(t, sub, answered)
		// "coffee" now binds to nothing (the choice is closed) and is an ordinary message.
		if _, err := c.SendText(ctx(t), conv, "late", "coffee"); err != nil {
			t.Fatal(err)
		}
		nextMessage(t, sub, func(e protocol.Event) bool {
			return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "You said: coffee")
		})
		if got, _ := sub.View().Obligation(oblID); got.Answer.OptionID != "tea" || got.Version != 2 {
			t.Fatalf("the first answer must stay canonical: %+v", got)
		}
	})
}

// Acknowledge words the reply to an applied answer, as the real agent does with the narrator.
func (a bindingAgent) Acknowledge(_ context.Context, _ []protocol.Event, e protocol.AnswerEffect) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Got it: " + e.OptionID)}}, nil
}

// forgingAgent proposes whatever effect the test prepares for a message "forge", after an
// optional hook ran (to let a tap commit between the agent's read and its answer).
type forgingAgent struct {
	mockagent.Agent
	mutate func(c protocol.OpenChoice, e *protocol.AnswerEffect)
	hook   func()
}

func (a forgingAgent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	last := history[len(history)-1]
	var mc protocol.MessageContent
	_ = json.Unmarshal(last.Content, &mc)
	if len(mc.Parts) > 0 && mc.Parts[0].Text != nil && *mc.Parts[0].Text == "forge" {
		if cs := server.OpenChoices(ctx); len(cs) > 0 {
			e := protocol.AnswerEffect{ObligationID: cs[0].ObligationID, Version: cs[0].Version, OptionID: cs[0].Options[0].ID}
			if a.mutate != nil {
				a.mutate(cs[0], &e)
			}
			if a.hook != nil {
				a.hook()
			}
			return protocol.AgentTurn{Answers: &e}, nil
		}
	}
	return a.Agent.Reply(ctx, history)
}

func forgeServer(t *testing.T, ag forgingAgent, now func() time.Time) *client.Client {
	t.Helper()
	srv, err := server.New(server.Config{Now: now, ObligationTTL: time.Minute, Agents: []server.AgentSpec{
		{ID: "forger", Version: "1", Display: "Forger", Agent: ag},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	start(t, c)
	return c
}

// An effect the server cannot apply is never applied, and the person's message still gets
// its normal reply: nothing is swallowed.
func TestAnEffectThatFailsTheChecksIsNotAppliedAndTheMessageIsAnswered(t *testing.T) {
	cases := map[string]func(c protocol.OpenChoice, e *protocol.AnswerEffect){
		"unknown option":     func(_ protocol.OpenChoice, e *protocol.AnswerEffect) { e.OptionID = "juice" },
		"wrong version":      func(_ protocol.OpenChoice, e *protocol.AnswerEffect) { e.Version = 7 },
		"unknown obligation": func(_ protocol.OpenChoice, e *protocol.AnswerEffect) { e.ObligationID = "obl_nope" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := forgeServer(t, forgingAgent{mutate: mutate}, nil)
			conv := newConversation(t, c, "forger")
			sub, _ := c.Subscribe(ctx(t), conv, nil)
			oblID := startChoice(t, c, sub, conv, "Tea,Coffee")
			if _, err := c.SendText(ctx(t), conv, "f", "forge"); err != nil {
				t.Fatal(err)
			}
			nextMessage(t, sub, func(e protocol.Event) bool {
				return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "You said: forge")
			})
			if oc, _ := sub.View().Obligation(oblID); oc.Status != protocol.ObligationOpen || oc.Version != 1 {
				t.Fatalf("a failed effect changed the obligation: %+v", oc)
			}
		})
	}
}

// The real race: the agent has read the open choice at version 1, then a tap commits, then
// the agent's effect arrives. The tap stays canonical and the message is answered normally.
func TestATapBetweenTheAgentsReadAndItsAnswerWins(t *testing.T) {
	var c *client.Client
	var sub *client.Subscription
	var oblID string
	tapped := make(chan struct{})
	ag := forgingAgent{hook: func() {
		if _, err := c.SelectOption(ctx(t), sub, oblID, "coffee"); err != nil {
			t.Error(err)
		}
		close(tapped)
	}}
	c = forgeServer(t, ag, nil)
	conv := newConversation(t, c, "forger")
	sub, _ = c.Subscribe(ctx(t), conv, nil)
	oblID = startChoice(t, c, sub, conv, "Tea,Coffee")
	if _, err := c.SendText(ctx(t), conv, "f", "forge"); err != nil {
		t.Fatal(err)
	}
	<-tapped
	nextMessage(t, sub, func(e protocol.Event) bool {
		return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "You said: forge")
	})
	got, _ := sub.View().Obligation(oblID)
	if got.Answer == nil || got.Answer.OptionID != "coffee" || got.Answer.Source != "ui" || got.Version != 2 {
		t.Fatalf("the tap must stay canonical: %+v", got)
	}
}

// An obligation that has expired cannot be answered by a bound message either.
func TestAnExpiredChoiceIsNotAnsweredByABoundMessage(t *testing.T) {
	var mu sync.Mutex
	clock := time.Now()
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	ag := forgingAgent{}
	// The agent sees the choice as open (the clock has not moved); the clock moves past the
	// expiry before the server commits the effect.
	ag.hook = func() { mu.Lock(); clock = clock.Add(2 * time.Minute); mu.Unlock() }
	c := forgeServer(t, ag, now)
	conv := newConversation(t, c, "forger")
	sub, _ := c.Subscribe(ctx(t), conv, nil)
	oblID := startChoice(t, c, sub, conv, "Tea,Coffee")
	if _, err := c.SendText(ctx(t), conv, "f", "forge"); err != nil {
		t.Fatal(err)
	}
	nextMessage(t, sub, func(e protocol.Event) bool {
		return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "You said: forge")
	})
	if oc, _ := sub.View().Obligation(oblID); oc.Status != protocol.ObligationOpen {
		t.Fatalf("an expired choice was answered: %+v", oc)
	}
}

// startAs initializes a connection as a client of the given kind.
func startAs(tb testing.TB, c *client.Client, kind string) {
	tb.Helper()
	if _, err := c.Initialize(ctx(tb), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "e2e", Kind: kind}}); err != nil {
		tb.Fatalf("initialize as %s: %v", kind, err)
	}
}

// A message that came in over a connection of kind voice was spoken; the server marks it, the
// client cannot claim it per message, and the answer bound from it is recorded as voice.
func TestAnAnswerBoundFromASpokenMessageIsRecordedAsVoice(t *testing.T) {
	for _, tc := range []struct{ kind, source, modality string }{
		{"voice", "voice", "voice"},
		{"adapter", "text", ""},
	} {
		forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
			t.Helper()
			c := dial(t, alice)
			startAs(t, c, tc.kind)
			conv := newConversation(t, c, "binder")
			sub, _ := c.Subscribe(ctx(t), conv, nil)
			oblID := startChoice(t, c, sub, conv, "Tea,Coffee")
			if tc.kind == "voice" {
				// A spoken answer binds only to a question the speaker heard (ADR 0038 M8); the
				// gateway records that before it forwards the answer (M12).
				oc, _ := sub.View().Obligation(oblID)
				in := protocol.HeardContent{PlayedMs: 500, TotalMs: 1000, Method: protocol.HeardMethodEstimate}
				if r := markHeard(t, c, conv, "heard-"+tc.kind, oc.QuestionEventID, in); r.Disposition != protocol.Accepted {
					t.Fatalf("marker: %+v", r)
				}
			}
			said, err := c.SendText(ctx(t), conv, "say-coffee-"+tc.kind, "coffee")
			if err != nil {
				t.Fatal(err)
			}
			ev := nextMessage(t, sub, func(e protocol.Event) bool { return e.EventID == said.Events[0] })
			var mc protocol.MessageContent
			if err := json.Unmarshal(ev.Content, &mc); err != nil || mc.Modality != tc.modality {
				t.Fatalf("modality of the message: %q (%v), want %q", mc.Modality, err, tc.modality)
			}
			nextMessage(t, sub, answered)
			got, _ := sub.View().Obligation(oblID)
			if got.Answer == nil || got.Answer.Source != tc.source {
				t.Fatalf("answer %+v, want source %s", got.Answer, tc.source)
			}
		})
	}
}

// listeningAgent keeps how many open choices it is told of at each message.
type listeningAgent struct{ told chan int }

func (a listeningAgent) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	a.told <- len(server.OpenChoices(ctx))
	return protocol.AgentTurn{Silent: true}, nil
}

func (a listeningAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

// An agent is not told of a choice that another agent raised: an answer it bound to that choice would not be applied.
func TestAnAgentIsToldOnlyTheChoicesItRaised(t *testing.T) {
	other := listeningAgent{told: make(chan int, 1)}
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{
		{ID: "asker", Version: "1", Display: "Asker", Agent: mockagent.Agent{}},
		{ID: "other", Version: "1", Display: "Other", Agent: other},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	start(t, c)
	r, err := c.CreateGroup(ctx(t), "create", "Drinks", "asker", "other")
	if err != nil {
		t.Fatal(err)
	}
	sub, _ := c.Subscribe(ctx(t), r.ConversationID, nil)
	mention := func(display string) []string {
		for {
			for k, e := range sub.View().State {
				if k.Type == protocol.TypeParticipant && strings.Contains(string(e.Content), `"`+display+`"`) {
					return []string{k.Key}
				}
			}
			if _, err := sub.Next(ctx(t)); err != nil {
				t.Fatalf("no participant %s: %v", display, err)
			}
		}
	}
	if _, err := c.SendMessage(ctx(t), r.ConversationID, "ask", "pick Tea,Coffee", mention("Asker")); err != nil {
		t.Fatal(err)
	}
	nextMessage(t, sub, isType(protocol.TypeObligation))
	if _, err := c.SendMessage(ctx(t), r.ConversationID, "say", "coffee", mention("Other")); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-other.told:
		if n != 0 {
			t.Errorf("the other agent is told of %d choices, want none", n)
		}
	case <-ctx(t).Done():
		t.Fatal("the other agent was not called")
	}
}
