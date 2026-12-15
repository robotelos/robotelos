// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Sayer is the engine's provider for the capability conversation.say: it appends the text in
// the input to the conversation of the call as a message from the agent, unchanged. The event id
// comes from the input, so invoking the same call twice appends one message; Lookup is the
// evidence the engine uses to resolve an unknown outcome.
type Sayer struct {
	Conversations store.Store
}

var _ engine.Provider = Sayer{}

// ErrForeignConversation is the refusal of an input that does not name the conversation of its
// call, or of a call without an account.
var ErrForeignConversation = fmt.Errorf("goalagent: the input does not name the conversation of the call: %w", engine.ErrRefused)

var errNotMember = fmt.Errorf("the agent is not in the conversation: %w", engine.ErrRefused)

// refuseMissing marks the error of a conversation that does not exist as a refusal: nothing was
// written. Every other error is returned as it is, so the outcome stays unknown.
func refuseMissing(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: %w", err, engine.ErrRefused)
	}
	return err
}

type sayInput struct {
	ConversationID string `json:"conversation_id"`
	AgentID        string `json:"agent_id"`
	EventID        string `json:"event_id"`
	Text           string `json:"text"`
}

// decodeSay reads the input of a call and checks it before the store is touched. The store takes
// the account from the conversation, so row level security does not stop a call that names the
// conversation of another account: only the comparison with the call does.
func decodeSay(c engine.Call) (sayInput, error) {
	var in sayInput
	dec := json.NewDecoder(bytes.NewReader(c.Input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		// The decoding error can quote the input, so it is not passed on.
		return sayInput{}, fmt.Errorf("goalagent: bad conversation.say input: %w", engine.ErrRefused)
	}
	if in.ConversationID == "" || in.ConversationID != c.ConversationID || c.AccountID == "" {
		return sayInput{}, ErrForeignConversation
	}
	if in.AgentID == "" || in.EventID == "" || in.Text == "" {
		return sayInput{}, fmt.Errorf("goalagent: bad conversation.say input: %w", engine.ErrRefused)
	}
	return in, nil
}

// Invoke implements engine.Provider.
func (s Sayer) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	in, err := decodeSay(c)
	if err != nil {
		return nil, err
	}
	done, err := json.Marshal(map[string]string{"event_id": in.EventID})
	if err != nil {
		return nil, fmt.Errorf("goalagent: encode the result: %w", err)
	}
	posted, err := s.has(ctx, c.AccountID, in)
	if err != nil {
		return nil, fmt.Errorf("goalagent: read %s: %w", in.ConversationID, refuseMissing(err))
	}
	if posted {
		return done, nil // an earlier attempt posted it
	}
	notMember := false
	// The call acts for the run's account: a conversation of another account is not found.
	err = s.Conversations.Update(store.WithAccount(ctx, c.AccountID), in.ConversationID, func(tx store.Tx) error {
		if tx.HasEvent(in.EventID) {
			return nil
		}
		sender := ""
		for id, m := range tx.Members() {
			if m.Kind == "agent" && m.AgentID == in.AgentID && m.Membership == "join" {
				sender = id
				break
			}
		}
		if sender == "" {
			// Not an error here: a failed read of the members looks the same, and the store
			// reports that failure only if this function succeeds.
			notMember = true
			return nil
		}
		content, err := json.Marshal(protocol.MessageContent{
			Parts: []protocol.Part{protocol.TextPart(in.Text)},
			Agent: &protocol.AgentRef{AgentID: in.AgentID},
		})
		if err != nil {
			return fmt.Errorf("encode the message: %w", err)
		}
		_, err = tx.Append("", "", []protocol.Event{{
			EventID: in.EventID, ConversationID: in.ConversationID, Type: protocol.TypeMessage, Sender: sender,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Content: content,
		}})
		return err
	})
	if err == nil && notMember {
		err = errNotMember
	}
	if err != nil {
		return nil, fmt.Errorf("goalagent: say in %s: %w", in.ConversationID, refuseMissing(err))
	}
	return done, nil
}

func (s Sayer) has(ctx context.Context, account string, in sayInput) (bool, error) {
	found := false
	err := s.Conversations.View(store.WithAccount(ctx, account), in.ConversationID, func(rd store.Reader) error {
		found = rd.HasEvent(in.EventID)
		return nil
	})
	return found, err
}

// Lookup implements engine.Provider. For a call that does not name its own conversation it finds
// nothing and does not read the store.
func (s Sayer) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	in, err := decodeSay(c)
	if errors.Is(err, ErrForeignConversation) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	found, err := s.has(ctx, c.AccountID, in)
	if err != nil {
		return nil, false, fmt.Errorf("goalagent: read %s: %w", in.ConversationID, err)
	}
	if !found {
		return nil, false, nil
	}
	out, err := json.Marshal(map[string]string{"event_id": in.EventID})
	if err != nil {
		return nil, false, fmt.Errorf("goalagent: encode the result: %w", err)
	}
	return out, true, nil
}
