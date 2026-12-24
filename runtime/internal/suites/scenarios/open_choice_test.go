// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package scenarios

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

// waiter is the goal agent in a conversation in which a list to pick from is open: it raises the list when it is asked for the menu, and
// leaves every other turn to the goal agent.
type waiter struct{ server.Agent }

func (a waiter) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	var said protocol.MessageContent
	_ = json.Unmarshal(history[len(history)-1].Content, &said)
	if len(said.Parts) > 0 && said.Parts[0].Text != nil && *said.Parts[0].Text == "The menu, please" {
		return protocol.AgentTurn{
			Parts:  []protocol.Part{protocol.TextPart("What would you like to drink?")},
			Choice: &protocol.ChoiceRequest{Options: []protocol.Option{{ID: "tea", Label: "Tea"}, {ID: "coffee", Label: "Coffee"}, {ID: "water", Label: "Still water"}}},
		}, nil
	}
	return a.Agent.Reply(ctx, history)
}

// An answer to an open list is read in any language: the model names one of the open options, code checks it, and the server records the
// choice. An exact answer needs no model. What picks nothing, or an option that is not there, leaves the list open.
func TestOC1_AnAnswerToAnOpenListIsReadInAnyLanguage(t *testing.T) {
	for name, c := range map[string]struct {
		say, ref, want string
		asked          int
	}{
		"by position, French":           {"la deuxième, s'il vous plaît", "o2", "coffee", 1},
		"by position, Japanese":         {"2番目でお願いします", "o2", "coffee", 1},
		"by name in another language":   {"stilles Wasser", "o3", "water", 1},
		"the exact label":               {"coffee!", "", "coffee", 0},
		"the number":                    {"3", "", "water", 0},
		"none of them":                  {"no coffee", interaction.None, "", 1},
		"an option that does not exist": {"the seventh", "o7", "", 2},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			if c.ref != "" {
				w.chooser.On(c.say, c.ref)
			}
			conv, err := w.client.Start(w.ctx, "waiter", "Drinks")
			if err != nil {
				t.Fatal(err)
			}
			if err := conv.Send(w.ctx, "The menu, please"); err != nil {
				t.Fatal(err)
			}
			state := func() protocol.ObligationContent {
				var o protocol.ObligationContent
				_ = json.Unmarshal([]byte(w.str(`SELECT coalesce((SELECT (event->'content')::text FROM robotelos_conversation_events WHERE event_type = $1 ORDER BY seq DESC LIMIT 1), '{}')`, protocol.TypeObligation)), &o)
				return o
			}
			w.eventually("the list to be open", func() bool { return state().Status == protocol.ObligationOpen })
			if err := conv.Send(w.ctx, c.say); err != nil {
				t.Fatal(err)
			}
			if c.want != "" {
				w.eventually("the choice", func() bool { return state().Status == protocol.ObligationAnswered })
				if got := state().Answer; got == nil || got.OptionID != c.want {
					t.Errorf("chosen %+v, want %s", got, c.want)
				}
			} else {
				w.eventually("the turn to be read as any other", func() bool { return w.interp.Calls() > 0 })
				if got := state().Status; got != protocol.ObligationOpen {
					t.Errorf("the list is %s", got)
				}
			}
			if got := len(w.chooser.Asked()); got != c.asked {
				t.Errorf("the model was asked %d times, want %d", got, c.asked)
			}
			for _, r := range w.chooser.Asked() {
				if r.Question != "What would you like to drink?" || len(r.Candidates) != 3 || r.Candidates[2].Objective != "Still water" {
					t.Errorf("the model was told %q %+v", r.Question, r.Candidates)
				}
			}
		})
	}
}
