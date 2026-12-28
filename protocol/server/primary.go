// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// maxSegments bounds the walk from a primary conversation to its latest segment: a chain longer than this is a fault, not a history.
const maxSegments = 10000

// createPrimary answers create_conversation of a direct conversation with a personal agent (ADR 0063): each verified principal has one
// assistant of it in the environment this server serves, and that assistant has one conversation. The first call creates it; every later
// call, from any device and with any command id, is answered with the same conversation, or with its latest segment once it rolled over
// (ADR 0004).
func (s *Server) createPrimary(ctx context.Context, p Principal, cmd protocol.Command, primaries store.Primaries, spec AgentSpec,
	convID string, create func(store.Tx) error, rcp *protocol.Receipt,
) (protocol.Receipt, *protocol.Error) {
	actx := store.WithAccount(ctx, p.Account)
	inst := store.Instance{Environment: s.environment, AgentID: spec.ID, Principal: p.ID}
	primary, created, err := primaries.CreatePrimary(actx, inst, convID, create)
	if err != nil {
		return commitFailure(cmd, err)
	}
	if created {
		return *rcp, nil
	}
	latest, err := s.latestSegment(actx, primary)
	if err != nil {
		return commitFailure(cmd, err)
	}
	return protocol.Receipt{ReceiptID: protocol.NewID("rcp"), CommandID: cmd.CommandID, ConversationID: latest, Disposition: protocol.Accepted}, nil
}

// latestSegment follows the successors of a conversation to the one that has none.
func (s *Server) latestSegment(ctx context.Context, id string) (string, error) {
	for range maxSegments {
		var next string
		err := s.store.View(ctx, id, func(r store.Reader) error {
			cur, ok := r.Latest(protocol.TypeConversation, "")
			if !ok {
				return errors.New("conversation without a robotelos.conversation event")
			}
			var content protocol.ConversationContent
			if err := unmarshal(cur.Event.Content, &content); err != nil {
				return err
			}
			next = content.Successor
			return nil
		})
		if err != nil {
			return "", err
		}
		if next == "" {
			return id, nil
		}
		id = next
	}
	return "", errors.New("the primary conversation has too many segments")
}
