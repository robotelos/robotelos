// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// markHeard records how much of an agent message the sender heard (ADR 0038 M2). The marker is a new
// event related to the message; the message is never changed (INV-21). The sender is the principal.
// The connection kind is not looked at: it is a hint and never an authority (INV-22). A joined
// observer may mark too, because a marker says what was heard and not what was said.
func (s *Server) markHeard(_ context.Context, tx store.Tx, p Principal, cmd protocol.Command) (protocol.Receipt, error) {
	if m, _ := tx.Member(p.ID); m.Kind != "member" {
		return reject(cmd, protocol.CodeNotAuthorized, "only a member can record what it heard"), nil
	}
	var target protocol.MarkHeardTarget
	var in protocol.HeardContent
	if len(cmd.Target) == 0 {
		return reject(cmd, protocol.CodeInvalidCommand, "target: event_id is required"), nil
	}
	if err := unmarshal(cmd.Target, &target); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "target: "+err.Error()), nil
	}
	if err := unmarshal(cmd.Content, &in); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "content: "+err.Error()), nil
	}
	if target.EventID == "" {
		return reject(cmd, protocol.CodeInvalidCommand, "target: event_id is required"), nil
	}
	msg, ok := tx.Event(target.EventID)
	if !ok {
		return reject(cmd, protocol.CodeUnknownTarget, "unknown target message"), nil
	}
	var mc protocol.MessageContent
	if msg.Event.Type != protocol.TypeMessage || json.Unmarshal(msg.Event.Content, &mc) != nil || mc.Agent == nil {
		return reject(cmd, protocol.CodeInvalidCommand, "the target is not an agent message"), nil
	}
	text := protocol.MessageText(mc.Parts)
	switch {
	case in.Method != protocol.HeardMethodEstimate:
		return reject(cmd, protocol.CodeInvalidCommand, `method must be "estimate"`), nil
	case in.PlayedMs < 0 || in.PlayedMs > in.TotalMs:
		return reject(cmd, protocol.CodeInvalidCommand, "played_ms must be between 0 and total_ms"), nil
	case in.TotalMs > protocol.HeardTotalCapMs(text):
		return reject(cmd, protocol.CodeInvalidCommand, "total_ms is more than the message text can take to speak"), nil
	case !protocol.HeardTextIsPrefix(text, in.HeardText):
		return reject(cmd, protocol.CodeInvalidCommand, "heard_text must be a prefix of the message text that ends at a word boundary"), nil
	}
	evs, err := s.appendDrafts(tx, cmd.ConversationID, p.ID, cmd.CommandID, []draft{{
		typ: protocol.TypeHeard, sender: p.ID, content: in,
		relations: []protocol.Relation{{EventID: target.EventID, RelType: protocol.RelAnnotation}},
	}})
	if err != nil {
		return protocol.Receipt{}, err
	}
	return receiptFor(cmd.ConversationID, cmd, evs), nil
}
