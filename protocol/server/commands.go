// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/protocol/telemetry"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// maxInitialAgents bounds the agents a group starts with; more can be added later.
const maxInitialAgents = 8

func marshal(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal content: %w", err)
	}
	return b, nil
}

// unmarshal decodes JSON and rejects unknown fields: v1 content types are closed.
func unmarshal(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("decode content: %w", err)
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}

func reject(cmd protocol.Command, code, msg string) protocol.Receipt {
	return protocol.Receipt{
		ReceiptID:   protocol.NewID("rcp"),
		CommandID:   cmd.CommandID,
		Disposition: protocol.Rejected,
		Error:       &protocol.Error{Code: code, Message: msg},
	}
}

func conflictReceipt(cmd protocol.Command) protocol.Receipt {
	r := reject(cmd, protocol.CodeCommandConflict, "command_id was used with a different payload")
	r.Disposition = protocol.Conflict
	return r
}

// commitFailure turns a failed commit into an answer. A refusal the command
// itself caused (an oversized event, say) is a REJECTED receipt. Anything else is
// an infrastructure failure, for example a lost database connection: it says
// nothing about the command, so it is a retryable error and not a receipt, and a
// client that retries the same command_id finds out what happened.
func commitFailure(cmd protocol.Command, err error) (protocol.Receipt, *protocol.Error) {
	if pe, ok := errors.AsType[*protocol.Error](err); ok {
		return reject(cmd, pe.Code, pe.Message), nil
	}
	return protocol.Receipt{}, &protocol.Error{Code: protocol.CodeInternal, Message: "the command could not be committed; retry it", Retryable: true}
}

func unknownConversation(cmd protocol.Command) protocol.Receipt {
	return reject(cmd, protocol.CodeUnknownConversation, "unknown conversation")
}

// receiptFor builds the receipt of an accepted command from what it appended.
func receiptFor(convID string, cmd protocol.Command, appended []store.StoredEvent) protocol.Receipt {
	r := protocol.Receipt{
		ReceiptID:      protocol.NewID("rcp"),
		CommandID:      cmd.CommandID,
		ConversationID: convID,
		Disposition:    protocol.Accepted,
	}
	for _, st := range appended {
		r.Events = append(r.Events, st.Event.EventID)
		r.Frames = append(r.Frames, protocol.FrameRef{ProjectionID: projectionID(convID), Sequence: st.Seq})
	}
	return r
}

// execute runs a command through admission, decision and commit. An accepted
// command saves its receipt in the same transaction as its events (INV-05);
// a rejection saves nothing, so a retry is evaluated again.
func (s *Server) execute(ctx context.Context, p Principal, cmd protocol.Command) (protocol.Receipt, *protocol.Error) {
	kind := commandKind(cmd.Type)
	ctx, span := s.tracer.Start(ctx, "robotelos.command "+kind, trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(telemetry.KeyCommandType.String(kind), telemetry.KeyCommandID.String(cmd.CommandID),
			telemetry.KeyParticipantID.String(p.ID), telemetry.KeyConversationID.String(cmd.ConversationID)))
	rcp, perr := s.executeCommand(ctx, p, cmd)
	switch {
	case perr != nil:
		span.SetAttributes(telemetry.KeyErrorType.String(perr.Code))
		telemetry.EndSpan(span, perr)
		return rcp, perr
	default:
		attrs := []attribute.KeyValue{attr(telemetry.KeyCommandType, kind), attr(telemetry.KeyDisposition, rcp.Disposition)}
		if rcp.Error != nil {
			attrs = append(attrs, attr(telemetry.KeyErrorType, rcp.Error.Code))
		}
		s.metrics.Count(ctx, s.metrics.Commands, 1, attrs...)
		span.SetAttributes(telemetry.KeyDisposition.String(rcp.Disposition))
		if rcp.ConversationID != "" {
			span.SetAttributes(telemetry.KeyConversationID.String(rcp.ConversationID))
		}
		span.End()
	}
	return rcp, perr
}

func (s *Server) executeCommand(ctx context.Context, p Principal, cmd protocol.Command) (protocol.Receipt, *protocol.Error) {
	if cmd.CommandID == "" {
		return reject(cmd, protocol.CodeInvalidCommand, "command_id is required"), nil
	}
	digest, err := protocol.CommandDigest(cmd)
	if err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, err.Error()), nil
	}
	switch cmd.Type {
	case protocol.CmdCreateConversation:
		return s.createConversation(ctx, p, cmd, digest)
	case protocol.CmdSubmitMessage, protocol.CmdAnswerObligation, protocol.CmdUpdateParticipant:
		return s.inConversation(ctx, p, cmd, digest)
	}
	return reject(cmd, protocol.CodeInvalidCommand, fmt.Sprintf("unknown command type %q", cmd.Type)), nil
}

// inConversation runs a command that acts on an existing conversation inside
// one transaction on it. The lookup of an earlier receipt happens inside the
// transaction too, so two concurrent tries of the same command see each other.
func (s *Server) inConversation(ctx context.Context, p Principal, cmd protocol.Command, digest string) (protocol.Receipt, *protocol.Error) {
	key := store.ReceiptKey{Sender: p.ID, ConversationID: cmd.ConversationID, CommandID: cmd.CommandID}
	var rcp protocol.Receipt
	err := s.store.Update(ctx, cmd.ConversationID, func(tx store.Tx) error {
		if rec, ok := tx.Receipt(key); ok {
			if rec.Digest == digest {
				rcp = rec.Receipt
				s.metrics.Count(ctx, s.metrics.CommandsReplayed, 1, attr(telemetry.KeyCommandType, commandKind(cmd.Type)))
			} else {
				rcp = conflictReceipt(cmd)
			}
			return nil
		}
		// A conversation the principal cannot see is reported as unknown.
		// An invited member may answer the invitation, so for update_participant an
		// invitation counts as a way in.
		if m, ok := tx.Member(p.ID); !ok || (m.Membership != "join" && (m.Membership != "invite" || cmd.Type != protocol.CmdUpdateParticipant)) {
			rcp = unknownConversation(cmd)
			return nil
		}
		var err error
		if cmd.Type == protocol.CmdSubmitMessage && tx.SegmentEnded() {
			rcp, err = s.endSegment(ctx, tx, p, cmd)
			return err
		}
		switch cmd.Type {
		case protocol.CmdSubmitMessage:
			rcp, err = s.submitMessage(ctx, tx, p, cmd)
		case protocol.CmdAnswerObligation:
			rcp, err = s.answerObligation(ctx, tx, p, cmd)
		case protocol.CmdUpdateParticipant:
			rcp, err = s.updateParticipant(ctx, tx, p, cmd)
		}
		if err != nil {
			return err
		}
		if rcp.Disposition == protocol.Accepted {
			tx.PutReceipt(key, store.ReceiptRecord{Digest: digest, Receipt: rcp})
		}
		return nil
	})
	switch {
	case errors.Is(err, store.ErrNotFound):
		return unknownConversation(cmd), nil
	case err != nil:
		return commitFailure(cmd, err)
	}
	return rcp, nil
}

func (s *Server) createConversation(ctx context.Context, p Principal, cmd protocol.Command, digest string) (protocol.Receipt, *protocol.Error) {
	key := store.ReceiptKey{Sender: p.ID, CommandID: cmd.CommandID}
	known := func(rec store.ReceiptRecord) protocol.Receipt {
		if rec.Digest == digest {
			s.metrics.Count(ctx, s.metrics.CommandsReplayed, 1, attr(telemetry.KeyCommandType, commandKind(cmd.Type)))
			return rec.Receipt
		}
		return conflictReceipt(cmd)
	}
	if p.Account == "" {
		return reject(cmd, protocol.CodeNotAuthorized, "principal has no home account"), nil
	}
	if rec, ok, err := s.store.Receipt(store.WithAccount(ctx, p.Account), key); err == nil && ok {
		return known(rec), nil
	}
	var in protocol.CreateConversationContent
	if err := unmarshal(cmd.Content, &in); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "content: "+err.Error()), nil
	}
	switch in.Kind {
	case "direct":
		if len(in.Participants) != 1 || in.Participants[0].AgentID == "" {
			return reject(cmd, protocol.CodeInvalidCommand, "a direct conversation has exactly one agent"), nil
		}
	case "group":
		if len(in.Participants) > maxInitialAgents {
			return reject(cmd, protocol.CodeInvalidCommand, fmt.Sprintf("a group starts with at most %d agents", maxInitialAgents)), nil
		}
	default:
		return reject(cmd, protocol.CodeInvalidCommand, `kind must be "direct" or "group"`), nil
	}
	var specs []AgentSpec
	for _, ref := range in.Participants {
		spec, ok := s.agents[ref.AgentID]
		if !ok {
			return reject(cmd, protocol.CodeUnknownTarget, "unknown agent"), nil
		}
		specs = append(specs, spec)
	}

	convID := protocol.NewID("conv")
	var rcp protocol.Receipt
	// A conversation belongs to the account of the principal that creates it.
	existing, err := s.store.Create(store.WithAccount(ctx, p.Account), key, convID, func(tx store.Tx) error {
		drafts := []draft{
			{typ: protocol.TypeConversation, sender: p.ID, stateKey: new(""), content: protocol.ConversationContent{
				Kind: in.Kind, ConversationVersion: protocol.ConversationVersion, Title: in.Title, HomeAccount: p.Account,
				Channel: p.Channel, CallerClass: p.CallerClass, Labels: maps.Clone(p.Claims),
			}},
			{typ: protocol.TypeParticipant, sender: p.ID, stateKey: new(p.ID), content: protocol.ParticipantContent{
				Kind: "member", Role: "owner", Membership: "join", Display: p.Display, Verification: "authenticated",
			}},
		}
		for _, spec := range specs {
			drafts = append(drafts, draft{
				typ: protocol.TypeParticipant, sender: p.ID, stateKey: new(protocol.NewID("par")),
				content: protocol.ParticipantContent{
					Kind: "agent", Role: "participant", Membership: "join", Display: spec.Display, Owner: p.ID,
					Agent: &protocol.AgentRef{AgentID: spec.ID, Version: spec.Version}, Verification: "authenticated",
				},
			})
		}
		evs, err := s.appendDrafts(tx, convID, p.ID, cmd.CommandID, drafts)
		if err != nil {
			return err
		}
		rcp = receiptFor(convID, cmd, evs)
		tx.PutReceipt(key, store.ReceiptRecord{Digest: digest, Receipt: rcp})
		return nil
	})
	switch {
	case err != nil:
		return commitFailure(cmd, err)
	case existing != nil: // a concurrent try of the same command won
		return known(*existing), nil
	}
	return rcp, nil
}

func (s *Server) submitMessage(ctx context.Context, tx store.Tx, p Principal, cmd protocol.Command) (protocol.Receipt, error) {
	if m, _ := tx.Member(p.ID); m.Role == "observer" {
		return reject(cmd, protocol.CodeNotAuthorized, "observers may not speak"), nil
	}
	var in protocol.SubmitMessageContent
	if err := unmarshal(cmd.Content, &in); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "content: "+err.Error()), nil
	}
	if perr := s.validateMessage(tx, in); perr != nil {
		return reject(cmd, perr.Code, perr.Message), nil
	}
	evs, err := s.appendDrafts(tx, cmd.ConversationID, p.ID, cmd.CommandID, []draft{{
		typ: protocol.TypeMessage, sender: p.ID,
		content:   protocol.MessageContent{Parts: in.Parts, Mentions: in.Mentions, Modality: modalityOf(ctx)},
		relations: in.Relations,
	}})
	if err != nil {
		return protocol.Receipt{}, err
	}
	s.enqueueReplies(ctx, tx, cmd.ConversationID, p.ID, evs[0].Event.EventID, in.Mentions)
	return receiptFor(cmd.ConversationID, cmd, evs), nil
}

func (s *Server) validateMessage(r store.Reader, in protocol.SubmitMessageContent) *protocol.Error {
	bad := func(code, msg string) *protocol.Error { return &protocol.Error{Code: code, Message: msg} }
	if len(in.Parts) == 0 || len(in.Parts) > s.limits.MaxParts {
		return bad(protocol.CodeInvalidCommand, fmt.Sprintf("a message has 1 to %d parts", s.limits.MaxParts))
	}
	for i, part := range in.Parts {
		if err := part.Validate(); err != nil {
			return bad(protocol.CodeInvalidCommand, fmt.Sprintf("part %d: %v", i, err))
		}
	}
	if len(in.Mentions) > s.limits.MaxMentions {
		return bad(protocol.CodeInvalidCommand, "too many mentions")
	}
	for _, m := range in.Mentions {
		if mm, ok := r.Member(m); !ok || mm.Membership != "join" {
			return bad(protocol.CodeNotParticipant, "a mention is not a participant")
		}
	}
	if len(in.Relations) > s.limits.MaxRelations {
		return bad(protocol.CodeInvalidCommand, "too many relations")
	}
	for _, rel := range in.Relations {
		if !r.HasEvent(rel.EventID) || rel.RelType == "" {
			return bad(protocol.CodeInvalidCommand, "a relation must reference an earlier event of this conversation")
		}
	}
	return nil
}

// clientKindKey carries the kind the connection declared at initialize to the command handlers.
type clientKindKey struct{}

// modalityOf is the modality the server stamps on a message: voice when the sending connection is a
// voice client. A command has no field for it, so a message cannot claim it.
func modalityOf(ctx context.Context) string {
	if k, _ := ctx.Value(clientKindKey{}).(string); k == protocol.ModalityVoice {
		return protocol.ModalityVoice
	}
	return ""
}
