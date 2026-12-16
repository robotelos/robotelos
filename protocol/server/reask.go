// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// maxReasks is how often one choice may be asked again (ADR 0038 M9). A re-ask writes the next
// version of the obligation and an answer only closes it, so while a choice is open its version
// minus one is the number of re-asks so far: version 3 is the last one that can be written. The cap
// keeps an agent from asking the same question over and over when the audio never reaches the person.
const maxReasks = 2

// reasksLeft is how often a choice at this version may still be asked again.
func reasksLeft(version int) int {
	return max(maxReasks-(version-1), 0)
}

// The outcome label of the re-ask counter: reasked, or rejected_ and one of these reasons.
const (
	reaskDone           = "reasked"
	reaskNotVoice       = "not_voice"      // the message the turn answers was not spoken
	reaskResume         = "resume"         // a Resume turn: the server never calls Resume twice
	reaskCombined       = "combined"       // the turn also asks for an approval or a choice, binds, reports an outcome or is silent
	reaskVersion        = "version"        // the choice is at another version than the agent saw
	reaskCap            = "cap"            // the choice was already asked again maxReasks times
	reaskHeard          = "heard"          // the speaker heard the question before the message
	reaskNotRaiser      = "not_raiser"     // another agent raised the choice
	reaskNotResponder   = "not_responder"  // the speaker may not answer the choice
	reaskClosed         = "closed"         // no such open choice
	reaskExpired        = "expired"        // the choice has expired
	reaskNewerQuestion  = "newer_question" // the current question was written after the message
	reaskNoText         = "no_text"        // the agent wrote no words for the question
	reaskRejectedPrefix = "rejected_"
)

// reaskResult is what became of an agent's re-ask, kept for the log line and the counter that
// follow the commit.
type reaskResult struct {
	outcome    string // reaskDone, or rejected_ and the reason
	obligation string
	version    int // the version the agent named
	newVersion int // the version written; 0 when rejected
}

func (r reaskResult) rejected() bool { return r.outcome != reaskDone }

func rejectedReask(req protocol.ReaskRequest, reason string) reaskResult {
	return reaskResult{outcome: reaskRejectedPrefix + reason, obligation: req.ObligationID, version: req.Version}
}

// spoken reports whether a message came in over a voice connection. The modality is stamped by the
// server from the kind the connection declared (modalityOf); it is a hint, not a security boundary
// (INV-22).
func spoken(e protocol.Event) bool {
	var mc protocol.MessageContent
	return json.Unmarshal(e.Content, &mc) == nil && mc.Modality == protocol.ModalityVoice
}

// unheardChoicesFor lists the open, unexpired choices the agent raised that the speaker of the
// trigger may answer and whose question was written before the trigger but not heard by the
// speaker before it, or that name no question. The caller passes only a spoken trigger.
func (s *Server) unheardChoicesFor(r store.Reader, agent string, trigger protocol.Event) []protocol.UnheardChoice {
	trig, ok := r.Event(trigger.EventID)
	if !ok {
		return nil
	}
	var out []protocol.UnheardChoice
	for _, se := range r.State() {
		if se.Event.Type != protocol.TypeObligation || se.Event.StateKey == nil {
			continue
		}
		var oc protocol.ObligationContent
		if json.Unmarshal(se.Event.Content, &oc) != nil || oc.Kind != protocol.ObligationKindChoice ||
			oc.Status != protocol.ObligationOpen || oc.RaisedBy != agent ||
			!slices.Contains(oc.Responders, trigger.Sender) || s.expired(oc) {
			continue
		}
		reason := protocol.UnheardNoQuestion
		if oc.QuestionEventID != "" {
			q, ok := r.Event(oc.QuestionEventID)
			if !ok || q.Seq >= trig.Seq || heardBefore(r, oc.QuestionEventID, trigger) {
				continue
			}
			reason = protocol.UnheardNotHeard
		}
		out = append(out, protocol.UnheardChoice{
			ObligationID: *se.Event.StateKey, Version: oc.Version, Prompt: protocol.MessageText(oc.Prompt),
			Options: oc.Options, Reason: reason, ReasksLeft: reasksLeft(oc.Version),
		})
	}
	slices.SortFunc(out, func(a, b protocol.UnheardChoice) int {
		switch {
		case a.ObligationID < b.ObligationID:
			return -1
		case a.ObligationID > b.ObligationID:
			return 1
		}
		return 0
	})
	return out
}

// applyReask executes an agent's request to ask a choice again, inside the transaction that
// completes the turn. The agent proposes; this decides, from the journal and not from what the
// agent says it saw. A valid re-ask writes the agent's question as a message, the next version of
// the same obligation (same options, responders and raiser, the new question, a new expiry) and the
// revised surface. Anything else writes nothing. The version is computed here, from the latest
// state in this transaction, so a transaction that runs again bumps it once.
func (s *Server) applyReask(tx store.Tx, t *store.Turn, spec AgentSpec, turn protocol.AgentTurn) (reaskResult, error) {
	req := *turn.Reask
	if turn.Approval != nil || turn.Choice != nil || turn.Answers != nil || turn.Outcome != "" || turn.Silent {
		return rejectedReask(req, reaskCombined), nil
	}
	trigger, ok := tx.Event(t.TriggerEventID)
	if !ok || !spoken(trigger.Event) {
		return rejectedReask(req, reaskNotVoice), nil
	}
	cur, ok := tx.Latest(protocol.TypeObligation, req.ObligationID)
	if !ok {
		return rejectedReask(req, reaskClosed), nil
	}
	var oc protocol.ObligationContent
	if json.Unmarshal(cur.Event.Content, &oc) != nil || oc.Kind != protocol.ObligationKindChoice || oc.Status != protocol.ObligationOpen {
		return rejectedReask(req, reaskClosed), nil
	}
	switch {
	case s.expired(oc):
		return rejectedReask(req, reaskExpired), nil
	case oc.RaisedBy != t.ParticipantID:
		return rejectedReask(req, reaskNotRaiser), nil
	case !slices.Contains(oc.Responders, trigger.Event.Sender):
		return rejectedReask(req, reaskNotResponder), nil
	case oc.Version != req.Version:
		return rejectedReask(req, reaskVersion), nil
	case oc.Version > maxReasks:
		return rejectedReask(req, reaskCap), nil
	}
	if oc.QuestionEventID != "" {
		// A marker committed after the message does not count: it says nothing about what the person
		// had heard when it spoke (M12).
		if heardBefore(tx, oc.QuestionEventID, trigger.Event) {
			return rejectedReask(req, reaskHeard), nil
		}
		// A second message queued before the question was asked again predates it: that question
		// cannot have been heard yet, and asking it once more would only repeat it.
		if q, ok := tx.Event(oc.QuestionEventID); !ok || q.Seq >= trigger.Seq {
			return rejectedReask(req, reaskNewerQuestion), nil
		}
	}
	if protocol.MessageText(turn.Parts) == "" {
		return rejectedReask(req, reaskNoText), nil
	}
	// The question is a normal message in reply to the trigger, written like the first one
	// (raiseChoice), so every client and the voice gateway read it. Like that one it drops the keys of AsksConfirmation.
	questionID, err := s.commitTurn(tx, t.ConversationID, spec, t.ParticipantID, protocol.AgentTurn{Parts: turn.Parts}, t.TriggerEventID)
	if err != nil {
		return reaskResult{}, err
	}
	oc.Version++
	oc.Prompt = turn.Parts
	oc.QuestionEventID = questionID
	oc.ExpiresAt = s.now().Add(s.ttl).UTC().Format(time.RFC3339)
	anchor := ""
	if sv, ok := tx.Latest(protocol.TypeSurface, "srf_"+req.ObligationID); ok {
		var prev protocol.SurfaceContent
		if json.Unmarshal(sv.Event.Content, &prev) == nil {
			anchor = prev.AnchorEventID
		}
	}
	sc, err := choiceSurface(req.ObligationID, oc, oc.Version, anchor)
	if err != nil {
		return reaskResult{}, err
	}
	if _, err := s.appendDrafts(tx, t.ConversationID, "", "", []draft{
		{
			typ: protocol.TypeObligation, sender: t.ParticipantID, stateKey: new(req.ObligationID), content: oc,
			relations: []protocol.Relation{{EventID: t.TriggerEventID, RelType: protocol.RelCause}},
		},
		{typ: protocol.TypeSurface, sender: t.ParticipantID, stateKey: new("srf_" + req.ObligationID), content: sc},
	}); err != nil {
		return reaskResult{}, err
	}
	return reaskResult{outcome: reaskDone, obligation: req.ObligationID, version: req.Version, newVersion: oc.Version}, nil
}
