// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"strings"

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
	case !validSpoke(in.SpokeBeforeEnd):
		return reject(cmd, protocol.CodeInvalidCommand, `spoke_before_end must be "yes", "no" or "unknown", or left out`), nil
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

// HeardInFull reports whether sender heard the whole question questionEventID before saying yesEventID (ADR 0038 M14, issue #522): a
// spoken yes approves only such a question; a question that asks to confirm a guessed value is judged the same way. It is true only
// when all of this holds, and false for anything it cannot find or read:
//   - the question is an agent message that asks for an approval (protocol.MessageContent.AsksApproval) or to confirm a guessed value
//     (a non-empty protocol.MessageContent.AsksConfirmation), and has text;
//   - the yes is an event of the conversation; only markers committed before it are read;
//   - the first heard marker of sender for the question committed before the yes (firstHeardMarker) says some of it was played
//     (played_ms > 0), the playback was not cut, the heard text is the whole question text, and the person did not speak before its end
//     (spoke_before_end "no"; "yes", "unknown" and a marker of the old shape without it are not heard).
//
// It judges the one question it is given: which question a yes answers is the caller's to say.
func HeardInFull(r store.Reader, questionEventID, yesEventID, sender string) bool {
	q, ok := r.Event(questionEventID)
	if !ok {
		return false
	}
	var mc protocol.MessageContent
	if q.Event.Type != protocol.TypeMessage || json.Unmarshal(q.Event.Content, &mc) != nil || mc.Agent == nil || (!mc.AsksApproval && len(mc.AsksConfirmation) == 0) {
		return false
	}
	text := protocol.MessageText(mc.Parts)
	y, ok := r.Event(yesEventID)
	if !ok || strings.TrimSpace(text) == "" {
		return false
	}
	hc, ok := firstHeardMarker(r, questionEventID, sender, y.Seq)
	if !ok || hc.PlayedMs <= 0 || hc.Interrupted || hc.SpokeBeforeEnd != protocol.SpokeNo {
		return false
	}
	return protocol.HeardTextIsPrefix(text, hc.HeardText) && protocol.HeardTextIsPrefix(hc.HeardText, text)
}

// firstHeardMarker returns the first robotelos.heard marker of sender for the message questionEventID committed before the sequence
// before, and whether there is one. Of one sender's markers of one message the first is judged whole (ADR 0038 M14): a later one does
// not change its spoke_before_end. A marker committed at or after before, for example after the person's answer, is not read.
// An unreadable first marker means no usable marker: the later ones are not read either. HeardInFull is its one consumer.
func firstHeardMarker(r store.Reader, questionEventID, sender string, before uint64) (protocol.HeardContent, bool) {
	for _, m := range r.HeardMarkersOf(questionEventID) {
		if m.Seq >= before || m.Event.Sender != sender {
			continue
		}
		var hc protocol.HeardContent
		if json.Unmarshal(m.Event.Content, &hc) != nil {
			// Fail closed: an unreadable first marker is no usable marker, and a later one does not stand in for it.
			return protocol.HeardContent{}, false
		}
		return hc, true
	}
	return protocol.HeardContent{}, false
}

// validSpoke reports whether v is a value of the closed enum spoke_before_end, or empty for a marker of the old shape.
func validSpoke(v string) bool {
	switch v {
	case "", protocol.SpokeYes, protocol.SpokeNo, protocol.SpokeUnknown:
		return true
	}
	return false
}
