// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// surfaceAction records a press of a surface's button (ADR 0054, decision 4) and wakes the agent that made the surface. The press names
// the surface, the revision the member saw and an action id the surface declares, and nothing else: no capability, no input, no text.
// A press on an older revision is stale, so a button that was replaced does nothing, and a button is pressed once per revision: the
// press is state keyed by the surface, revision and action (PressKey), so a second press of it (a double click, a second tab, another
// member) is stale and runs nothing twice. Only a member who has joined may press; what the
// action may do for them is decided where it is done. The surface of an obligation is answered with robotelos.answer_obligation.
func (s *Server) surfaceAction(ctx context.Context, tx store.Tx, p Principal, cmd protocol.Command) (protocol.Receipt, error) {
	if m, _ := tx.Member(p.ID); m.Kind != "member" {
		return reject(cmd, protocol.CodeNotAuthorized, "only a member can press a button"), nil
	}
	var (
		target protocol.SurfaceActionTarget
		in     protocol.SurfaceActionContent
	)
	if err := unmarshal(cmd.Target, &target); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "target: "+err.Error()), nil
	}
	if err := unmarshal(cmd.Content, &in); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "content: "+err.Error()), nil
	}
	if !protocol.ValidSurfaceID(target.SurfaceID) || !protocol.ValidActionID(in.ActionID) || target.Revision < 1 {
		return reject(cmd, protocol.CodeInvalidCommand, "a press names a surface, its revision and one of its action ids"), nil
	}
	cur, ok := tx.Latest(protocol.TypeSurface, target.SurfaceID)
	if !ok {
		return reject(cmd, protocol.CodeUnknownTarget, "unknown surface"), nil
	}
	var sc protocol.SurfaceContent
	if err := json.Unmarshal(cur.Event.Content, &sc); err != nil {
		return reject(cmd, protocol.CodeInternal, "unreadable surface"), nil
	}
	if sc.Revision != target.Revision {
		return stale(cmd, "the surface has changed since this button was shown"), nil
	}
	if !slices.Contains(sc.Actions, in.ActionID) {
		return reject(cmd, protocol.CodeUnknownTarget, "the surface has no such action"), nil
	}
	key := protocol.PressKey(target.SurfaceID, target.Revision, in.ActionID)
	if _, pressed := tx.Latest(protocol.TypeSurfacePress, key); pressed {
		return stale(cmd, "this button was pressed already"), nil
	}
	maker, ok := tx.Member(cur.Event.Sender)
	if !ok || maker.Kind != "agent" || maker.Membership != "join" {
		return stale(cmd, "whoever made the surface is no longer in the conversation"), nil
	}
	if spec, ok := s.agent(maker.AgentID); !ok {
		return reject(cmd, protocol.CodeUnknownTarget, "the agent that made the surface does not run here"), nil
	} else if !takesPresses(spec.Agent) {
		return reject(cmd, protocol.CodeUnknownTarget, "the agent that made the surface takes no presses"), nil
	}
	evs, err := s.appendDrafts(tx, cmd.ConversationID, p.ID, cmd.CommandID, []draft{{
		typ: protocol.TypeSurfacePress, sender: p.ID, stateKey: &key,
		content: protocol.SurfacePressContent{SurfaceID: target.SurfaceID, Revision: target.Revision, ActionID: in.ActionID, AnchorEventID: sc.AnchorEventID},
	}})
	if err != nil {
		return protocol.Receipt{}, err
	}
	tx.EnqueueTurn(store.Turn{
		ID: protocol.NewID("trn"), ConversationID: cmd.ConversationID, Kind: store.TurnReply,
		ParticipantID: cur.Event.Sender, AgentID: maker.AgentID, TriggerEventID: evs[0].Event.EventID, HistoryUpTo: tx.Head(),
		Subject:     p.ID,
		Traceparent: traceparentOf(ctx),
		RunID:       runIDFrom(ctx),
	})
	return receiptFor(cmd.ConversationID, cmd, evs), nil
}

// Presser is an agent that does what a button of its surfaces means (ADR 0054). Its turn for a press gets the conversation's messages
// and the press event (robotelos.surface_press): who pressed, and SurfacePressContent. A press is refused for a surface whose agent is
// not a Presser.
type Presser interface {
	Press(ctx context.Context, history []protocol.Event, press protocol.Event) (protocol.AgentTurn, error)
}

// pressFor reads the press that caused a reply turn, if one did.
func pressFor(r store.Reader, t *store.Turn) (protocol.Event, bool) {
	if t.Kind != store.TurnReply || t.TriggerEventID == "" {
		return protocol.Event{}, false
	}
	ev, ok := r.Event(t.TriggerEventID)
	if !ok || ev.Event.Type != protocol.TypeSurfacePress {
		return protocol.Event{}, false
	}
	return ev.Event, true
}

// pressOf reads the press that caused the turn, when one did. A read that fails gives the turn back to the queue, as a failed read of
// its history does, so that a press is never taken for a message.
func (s *Server) pressOf(ctx context.Context, t *store.Turn) (protocol.Event, bool, error) {
	var (
		pr protocol.Event
		ok bool
	)
	err := s.store.View(store.AsSystem(ctx), t.ConversationID, func(r store.Reader) error {
		pr, ok = pressFor(r, t)
		return nil
	})
	return pr, ok, err
}

// takesPresses says whether an agent does what its buttons mean: it is a Presser, and one that wraps another says whether that one is.
func takesPresses(a Agent) bool {
	if _, ok := a.(Presser); !ok {
		return false
	}
	if w, ok := a.(interface{ TakesPresses() bool }); ok {
		return w.TakesPresses()
	}
	return true
}
