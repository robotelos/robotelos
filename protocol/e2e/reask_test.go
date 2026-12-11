// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

// reaskingAgent raises choices like the mock agent, binds "forge" to the first option of the first
// open choice, and otherwise asks the first unheard choice with re-asks left again in its own words
// ("Again: <prompt>"), as ADR 0038 M9 lets an agent do (issue #201).
type reaskingAgent struct{ mockagent.Agent }

func (a reaskingAgent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	var mc protocol.MessageContent
	_ = json.Unmarshal(history[len(history)-1].Content, &mc)
	if protocol.MessageText(mc.Parts) == "forge" {
		if cs := server.OpenChoices(ctx); len(cs) > 0 {
			return protocol.AgentTurn{Answers: &protocol.AnswerEffect{ObligationID: cs[0].ObligationID, Version: cs[0].Version, OptionID: cs[0].Options[0].ID}}, nil
		}
	}
	for _, u := range server.UnheardChoices(ctx) {
		if u.ReasksLeft > 0 {
			return protocol.AgentTurn{
				Parts: []protocol.Part{protocol.TextPart("Again: " + u.Prompt)},
				Reask: &protocol.ReaskRequest{ObligationID: u.ObligationID, Version: u.Version},
			}, nil
		}
	}
	return a.Agent.Reply(ctx, history)
}

type reaskE2E struct {
	t     *testing.T
	voice *client.Client
	sub   *client.Subscription
	conv  string
	obl   string
}

func newReaskE2E(t *testing.T) *reaskE2E {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Store:  memstore.New(),
		Agents: []server.AgentSpec{{ID: "reasker", Version: "1", Display: "Reasker", Agent: reaskingAgent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	r := &reaskE2E{t: t, voice: bindings[0].setup(t, srv)(t, alice)}
	startAs(t, r.voice, protocol.ModalityVoice)
	r.conv = newConversation(t, r.voice, "reasker")
	if r.sub, err = r.voice.Subscribe(ctx(t), r.conv, nil); err != nil {
		t.Fatal(err)
	}
	r.obl = startChoice(t, r.voice, r.sub, r.conv, "Tea,Coffee")
	return r
}

func (r *reaskE2E) forge() string {
	r.t.Helper()
	rc, err := r.voice.SendText(ctx(r.t), r.conv, protocol.NewID("cmd"), "forge")
	if err != nil || rc.Disposition != protocol.Accepted {
		r.t.Fatalf("say: %+v %v", rc, err)
	}
	return rc.Events[0]
}

// wantReasked waits for the re-asked version and checks it is the same choice with a new question.
func (r *reaskE2E) wantReasked(version int, prev protocol.ObligationContent) protocol.ObligationContent {
	r.t.Helper()
	nextMessage(r.t, r.sub, func(e protocol.Event) bool {
		return e.Type == protocol.TypeObligation && *e.StateKey == r.obl && strings.Contains(string(e.Content), `"version":`+string(rune('0'+version)))
	})
	oc, _ := r.sub.View().Obligation(r.obl)
	if oc.Version != version || oc.Status != protocol.ObligationOpen || oc.QuestionEventID == "" || oc.QuestionEventID == prev.QuestionEventID ||
		len(oc.Options) != len(prev.Options) || !strings.HasPrefix(protocol.MessageText(oc.Prompt), "Again: ") {
		r.t.Fatalf("re-asked choice %+v, was %+v", oc, prev)
	}
	return oc
}

// The voice scenario: the question was never heard, an early spoken answer is refused, the agent asks
// again (same obligation, version 2, a new question), the gateway marks the new question heard, and the
// answer binds.
func TestAnUnheardQuestionIsAskedAgainAndTheAnswerThenBinds(t *testing.T) {
	r := newReaskE2E(t)
	v1, _ := r.sub.View().Obligation(r.obl)
	r.forge()
	v2 := r.wantReasked(2, v1)
	if rc, err := r.voice.MarkHeard(ctx(t), r.conv, protocol.NewID("cmd"), v2.QuestionEventID, protocol.HeardContent{PlayedMs: 600, TotalMs: 1000}); err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("marker: %+v %v", rc, err)
	}
	via := r.forge()
	nextMessage(t, r.sub, answered)
	if oc, _ := r.sub.View().Obligation(r.obl); oc.Version != 3 || oc.Answer == nil || oc.Answer.Source != "voice" || oc.Answer.ViaEvent != via || oc.Answer.OptionID != "tea" {
		t.Fatalf("answer %+v", oc)
	}
}

// A question that is again not heard is asked again up to the cap; after that the spoken answer gets a
// plain reply and the choice stays open at version 3.
func TestAQuestionIsAskedAgainAtMostTwice(t *testing.T) {
	r := newReaskE2E(t)
	v1, _ := r.sub.View().Obligation(r.obl)
	r.forge()
	v2 := r.wantReasked(2, v1)
	r.forge()
	r.wantReasked(3, v2)
	r.forge()
	nextMessage(t, r.sub, func(e protocol.Event) bool {
		return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "You said: forge")
	})
	if oc, _ := r.sub.View().Obligation(r.obl); oc.Version != 3 || oc.Status != protocol.ObligationOpen {
		t.Fatalf("choice %+v", oc)
	}
}
