// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// A conversation is a segment with a bounded lifetime (ADR 0004). When it ends, a
// new message is not accepted: the server makes sure the successor exists, marks
// the old conversation with it, and answers conversation_ended with the
// successor's id, which the client then uses. Other commands still work in the
// ended segment, so an open approval can be answered and a participant can leave.
//
// The two conversations are written in two transactions, successor first, with an
// id derived from the old one. A crash between them leaves a successor that the
// old conversation does not yet point to; the next message finds it by its id,
// completes the link and gets the same answer.

// successorID is the id of the conversation that follows id. It is derived, not
// random, so that a retry finds the successor a crashed attempt created.
func successorID(id string) string {
	sum := sha256.Sum256([]byte("robotelos.successor/" + id))
	return "conv_" + hex.EncodeToString(sum[:16])
}

// endSegment answers a message sent to a conversation whose segment has ended. It
// runs inside the transaction on the old conversation, so concurrent messages see
// each other's result.
func (s *Server) endSegment(ctx context.Context, tx store.Tx, p Principal, cmd protocol.Command) (protocol.Receipt, error) {
	cur, ok := tx.Latest(protocol.TypeConversation, "")
	if !ok {
		return protocol.Receipt{}, errors.New("conversation without a robotelos.conversation event")
	}
	var content protocol.ConversationContent
	if err := unmarshal(cur.Event.Content, &content); err != nil {
		return protocol.Receipt{}, fmt.Errorf("decode conversation event: %w", err)
	}
	if content.Successor == "" {
		next := successorID(cmd.ConversationID)
		if err := s.createSuccessor(ctx, tx, p, cmd.ConversationID, next, content); err != nil {
			return protocol.Receipt{}, err
		}
		content.Successor = next
		if _, err := s.appendAs(tx, cmd.ConversationID, p, cmd.CommandID,
			[]draft{{typ: protocol.TypeConversation, stateKey: new(""), content: content}}); err != nil {
			return protocol.Receipt{}, err
		}
	}
	rcp := reject(cmd, protocol.CodeConversationEnded, "this conversation has ended; continue in the successor")
	rcp.Error.Successor = content.Successor
	return rcp, nil
}

// createSuccessor creates the next segment with the same members. It is safe to
// call again: if the successor exists, nothing changes.
func (s *Server) createSuccessor(ctx context.Context, tx store.Tx, p Principal, oldID, newID string, old protocol.ConversationContent) error {
	next := old
	next.Predecessor, next.Successor = oldID, ""
	drafts := []draft{{typ: protocol.TypeConversation, stateKey: new(""), content: next}}
	for _, st := range tx.State() {
		if st.Event.Type != protocol.TypeParticipant || st.Event.StateKey == nil {
			continue
		}
		var pc protocol.ParticipantContent
		// Not the strict unmarshal: a newer version may have stored a field this one does not know, and a participant left
		// out here is lost for good.
		if err := json.Unmarshal(st.Event.Content, &pc); err != nil {
			return fmt.Errorf("decode participant %s: %w", *st.Event.StateKey, err)
		}
		if pc.Membership != "join" {
			continue
		}
		drafts = append(drafts, draft{typ: protocol.TypeParticipant, stateKey: new(*st.Event.StateKey), content: pc})
	}
	commandID := "rollover:" + oldID
	key := store.ReceiptKey{Sender: "robotelos.system", CommandID: commandID}
	_, err := s.store.Create(store.WithAccount(ctx, old.HomeAccount), key, newID, func(ntx store.Tx) error {
		if _, err := s.appendAs(ntx, newID, p, commandID, drafts); err != nil {
			return err
		}
		ntx.PutReceipt(key, store.ReceiptRecord{Digest: "rollover", Receipt: protocol.Receipt{
			ReceiptID: protocol.NewID("rcp"), CommandID: commandID, ConversationID: newID, Disposition: protocol.Accepted,
		}})
		return nil
	})
	if err != nil {
		return fmt.Errorf("create successor of %s: %w", oldID, err)
	}
	return nil
}
