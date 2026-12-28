// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// CallerGateway is the caller class of a connection whose credential is a gateway's, acting for end users (auth.WithIdentity).
const CallerGateway = "gateway"

// maxSegments bounds the walk from a primary conversation to its latest segment: a chain longer than this is a fault, not a history.
const maxSegments = 10000

// primaryTries bounds the replacements of a stale primary conversation that one create races with.
const primaryTries = 3

const noPrimaries = "this server keeps no conversations of personal agents"

// createPrimary answers create_conversation of a direct conversation with a personal agent (ADR 0063): each verified principal has one
// assistant of it in the environment this server serves, and that assistant has one conversation. The first call creates it; every later
// call, from any device and with any command id, is answered with the same conversation, or with its latest segment once it rolled over
// (ADR 0004), and its receipt is stored like any other. A conversation the person left, or that the agent left, no longer serves them:
// it is replaced by a new one.
func (s *Server) createPrimary(ctx context.Context, p Principal, cmd protocol.Command, digest string, primaries store.Primaries, spec AgentSpec,
	convID string, create func(store.Tx) error, rcp *protocol.Receipt,
) (protocol.Receipt, *protocol.Error) {
	actx := store.WithAccount(ctx, p.Account)
	inst := store.Instance{Environment: s.environment, AgentID: spec.ID, Principal: p.ID}
	primary, created, err := primaries.CreatePrimary(actx, inst, convID, create)
	for try := 0; ; try++ {
		switch {
		case errors.Is(err, store.ErrNoPrimaries):
			return reject(cmd, protocol.CodeInvalidCommand, noPrimaries), nil
		case err != nil:
			return commitFailure(cmd, err)
		case created:
			return *rcp, nil
		}
		latest, lerr := s.latestSegment(actx, primary)
		if lerr != nil {
			return commitFailure(cmd, lerr)
		}
		got, serves, aerr := s.answerFromPrimary(actx, p, cmd, digest, spec, latest)
		switch {
		case aerr != nil:
			return commitFailure(cmd, aerr)
		case serves:
			return got, nil
		case try == primaryTries:
			return commitFailure(cmd, errors.New("the primary conversation was replaced too often at once"))
		}
		primary, created, err = primaries.ReplacePrimary(actx, inst, primary, convID, create)
	}
}

// answerFromPrimary stores and returns the receipt of a later create in the latest segment of the primary conversation, or the receipt
// a retry of the same command stored there. It reports false when the segment no longer serves the person: they are not a joined
// member, or the agent is not.
func (s *Server) answerFromPrimary(ctx context.Context, p Principal, cmd protocol.Command, digest string, spec AgentSpec, latest string) (protocol.Receipt, bool, error) {
	key := store.ReceiptKey{Sender: p.ID, CommandID: cmd.CommandID}
	var rcp protocol.Receipt
	serves := false
	err := s.store.Update(ctx, latest, func(tx store.Tx) error {
		if rec, ok := tx.Receipt(key); ok {
			serves, rcp = true, rec.Receipt
			if rec.Digest != digest {
				rcp = conflictReceipt(cmd)
			}
			return nil
		}
		if !joinedMember(tx, p.ID) || !agentJoined(tx, spec.ID) {
			return nil
		}
		serves = true
		rcp = protocol.Receipt{ReceiptID: protocol.NewID("rcp"), CommandID: cmd.CommandID, ConversationID: latest, Disposition: protocol.Accepted}
		tx.PutReceipt(key, store.ReceiptRecord{Digest: digest, Receipt: rcp})
		return nil
	})
	return rcp, serves, err
}

// agentJoined reports whether the agent is a joined participant of the conversation.
func agentJoined(r store.Reader, agentID string) bool {
	for _, m := range r.Members() {
		if m.Kind == "agent" && m.AgentID == agentID && m.Membership == "join" {
			return true
		}
	}
	return false
}

// latestSegment follows the successors of a conversation to the one that has none. A successor that no longer exists (retention removed
// it before its predecessor) ends the walk at the last segment that does.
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
		if next == "" || !s.exists(ctx, next) {
			return id, nil
		}
		id = next
	}
	return "", errors.New("the primary conversation has too many segments")
}

// exists reports whether the conversation can be read in the context's account.
func (s *Server) exists(ctx context.Context, id string) bool {
	return s.store.View(ctx, id, func(store.Reader) error { return nil }) == nil
}
