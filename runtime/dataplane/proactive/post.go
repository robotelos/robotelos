// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package proactive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// Message is something the agent tells a person without a message of theirs before it. Whatever decided that it is time
// (a reminder, a schedule, an observation) names it with an EventID that is the same on every attempt: the EventID is
// the whole identity of the message.
type Message struct {
	Account, Conversation, EventID, Text string
}

var errNoAgent = errors.New("the conversation has no agent to speak")

// Post appends the message to the conversation as a message of its agent, unless the conversation holds it already, and
// returns the people who are in the conversation, so that the caller can plan their notifications. It is idempotent and
// safe to call from many processes. A conversation that is not the account's, or is gone, gives store.ErrNotFound.
func Post(ctx context.Context, conversations store.Store, m Message) (people []string, err error) {
	err = conversations.Update(store.WithAccount(ctx, m.Account), m.Conversation, func(tx store.Tx) error {
		people = people[:0]
		var agents []string
		for id, mem := range tx.Members() {
			switch {
			case mem.Kind == "agent" && mem.Membership == "join":
				agents = append(agents, id)
			case mem.Kind == "member" && mem.Membership == "join":
				people = append(people, id)
			}
		}
		if tx.HasEvent(m.EventID) {
			return nil // an earlier attempt appended it
		}
		if len(agents) == 0 {
			return errNoAgent
		}
		slices.Sort(agents)
		sender := agents[0]
		content, err := json.Marshal(protocol.MessageContent{
			Parts: []protocol.Part{protocol.TextPart(m.Text)},
			Agent: &protocol.AgentRef{AgentID: tx.Members()[sender].AgentID},
		})
		if err != nil {
			return fmt.Errorf("encode the message: %w", err)
		}
		_, err = tx.Append("", "", []protocol.Event{{
			EventID: m.EventID, ConversationID: m.Conversation, Type: protocol.TypeMessage, Sender: sender,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Content: content,
		}})
		return err
	})
	slices.Sort(people)
	return people, err
}
