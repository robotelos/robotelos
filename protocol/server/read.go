// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// markRead records how far the sender has read the conversation (ADR 0053). The read state is one state event per member, keyed by the
// member, so the snapshot and every device of the member carry the latest. It only moves forward: a mark at or before the one stored
// changes nothing and is accepted, because a device that was behind is not wrong. Only a member marks, for itself; an agent never does.
func (s *Server) markRead(_ context.Context, tx store.Tx, p Principal, cmd protocol.Command) (protocol.Receipt, error) {
	if m, _ := tx.Member(p.ID); m.Kind != "member" {
		return reject(cmd, protocol.CodeNotAuthorized, "only a member can record what it read"), nil
	}
	var target protocol.MarkReadTarget
	if len(cmd.Target) == 0 {
		return reject(cmd, protocol.CodeInvalidCommand, "target: event_id is required"), nil
	}
	if err := unmarshal(cmd.Target, &target); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "target: "+err.Error()), nil
	}
	if len(cmd.Content) > 0 && string(cmd.Content) != "null" && string(cmd.Content) != "{}" {
		return reject(cmd, protocol.CodeInvalidCommand, "content: mark_read takes no content"), nil
	}
	if target.EventID == "" {
		return reject(cmd, protocol.CodeInvalidCommand, "target: event_id is required"), nil
	}
	ev, ok := tx.Event(target.EventID)
	if !ok {
		return reject(cmd, protocol.CodeUnknownTarget, "unknown target event"), nil
	}
	if ev.Event.IsState() {
		// A state event is no line of the conversation: a client finds no place for it in the timeline it shows.
		return reject(cmd, protocol.CodeInvalidCommand, "target: a state event cannot be read"), nil
	}
	if prev, ok := tx.Latest(protocol.TypeRead, p.ID); ok {
		var rc protocol.ReadContent
		if json.Unmarshal(prev.Event.Content, &rc) == nil && rc.Seq >= ev.Seq {
			return receiptFor(cmd.ConversationID, cmd, nil), nil
		}
	}
	evs, err := s.appendDrafts(tx, cmd.ConversationID, p.ID, cmd.CommandID, []draft{{
		typ: protocol.TypeRead, sender: p.ID, stateKey: new(p.ID), content: protocol.ReadContent{EventID: target.EventID, Seq: ev.Seq},
	}})
	if err != nil {
		return protocol.Receipt{}, err
	}
	return receiptFor(cmd.ConversationID, cmd, evs), nil
}
