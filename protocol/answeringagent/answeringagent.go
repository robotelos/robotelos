// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package answeringagent is the mock agent of the voice chain that answers its own choices. It is a test double, served by
// robotelos-mockserver and used as the target of the runner's tests of the chain specs; it is not part of the product.
package answeringagent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
)

// Agent is the mock agent with answers to its own choices, for the voice specs of an answer given before the
// question was heard (ADR 0038 M8, M9; issue #207). It is a package of its own and not part of mockagent, because it reads the open and the
// unheard choices from the server, and mockagent must not import the server. Embedding keeps every other method of the
// mock agent (Resume).
//
//   - A message that is exactly one option (its id or label, any case, without end punctuation) of an open choice binds it.
//   - Otherwise, a message that is an option of a choice whose question the speaker has not heard, with re-asks left,
//     asks that choice again in a short question that starts with "Once more:".
//   - Anything else gets the mock agent's reply.
//
// The server decides whether a binding applies. When it refuses a spoken answer to an unheard question, it calls Reply
// again with no open choices and the unheard ones, so the second rule asks again.
type Agent struct{ mockagent.Agent }

// Reply implements the server's Agent port.
func (a Agent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	said := spokenWords(history)
	for _, c := range server.OpenChoices(ctx) {
		if o, ok := matchOption(c.Options, said); ok {
			return protocol.AgentTurn{Answers: &protocol.AnswerEffect{ObligationID: c.ObligationID, Version: c.Version, OptionID: o.ID}}, nil
		}
	}
	for _, u := range server.UnheardChoices(ctx) {
		if _, ok := matchOption(u.Options, said); ok && u.ReasksLeft > 0 {
			return protocol.AgentTurn{
				Parts: []protocol.Part{protocol.TextPart("Once more: " + labels(u.Options) + "?")},
				Reask: &protocol.ReaskRequest{ObligationID: u.ObligationID, Version: u.Version},
			}, nil
		}
	}
	return a.Agent.Reply(ctx, history)
}

// Acknowledge implements server.Acknowledger: it says which option the server applied.
func (a Agent) Acknowledge(_ context.Context, history []protocol.Event, effect protocol.AnswerEffect) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("You chose: " + optionLabel(history, effect.OptionID))}}, nil
}

// optionLabel finds the label of the option in the latest "pick" or "longpick" message of the history that has it; the
// choice is closed when the agent acknowledges, so its options are no longer offered. Without one it is the option ID.
func optionLabel(history []protocol.Event, optionID string) string {
	for _, e := range slices.Backward(history) {
		var mc protocol.MessageContent
		if json.Unmarshal(e.Content, &mc) != nil {
			continue
		}
		for _, o := range mockagent.ChoiceOptions(protocol.MessageText(mc.Parts)) {
			if o.ID == optionID {
				return o.Label
			}
		}
	}
	return optionID
}

// spokenWords is the text of the last message, without surrounding spaces and end punctuation.
func spokenWords(history []protocol.Event) string {
	if len(history) == 0 {
		return ""
	}
	var mc protocol.MessageContent
	if json.Unmarshal(history[len(history)-1].Content, &mc) != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(protocol.MessageText(mc.Parts)), ".!?"))
}

// matchOption finds the option whose id or label is exactly the words, in any case.
func matchOption(opts []protocol.Option, said string) (protocol.Option, bool) {
	if said == "" {
		return protocol.Option{}, false
	}
	for _, o := range opts {
		if strings.EqualFold(o.ID, said) || strings.EqualFold(o.Label, said) {
			return o, true
		}
	}
	return protocol.Option{}, false
}

// labels joins the option labels for speech: "tea or coffee", "tea, coffee or water".
func labels(opts []protocol.Option) string {
	l := make([]string, 0, len(opts))
	for _, o := range opts {
		l = append(l, o.Label)
	}
	if len(l) < 2 {
		return strings.Join(l, "")
	}
	return strings.Join(l[:len(l)-1], ", ") + " or " + l[len(l)-1]
}
