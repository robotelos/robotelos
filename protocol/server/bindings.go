// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

type choicesKey struct{}

// OpenChoices returns the open choices the person who wrote the message a turn answers
// may be answering. An agent calls it from Reply to bind a spoken or typed answer. The
// list is empty outside a turn.
func OpenChoices(ctx context.Context) []protocol.OpenChoice {
	c, _ := ctx.Value(choicesKey{}).([]protocol.OpenChoice)
	return c
}

// openChoicesFor lists the open, unexpired choice obligations that the sender of the
// message may answer.
func (s *Server) openChoicesFor(r store.Reader, sender string) []protocol.OpenChoice {
	var out []protocol.OpenChoice
	for _, se := range r.State() {
		if se.Event.Type != protocol.TypeObligation || se.Event.StateKey == nil {
			continue
		}
		var oc protocol.ObligationContent
		if json.Unmarshal(se.Event.Content, &oc) != nil || oc.Kind != protocol.ObligationKindChoice ||
			oc.Status != protocol.ObligationOpen || !slices.Contains(oc.Responders, sender) || s.expired(oc) {
			continue
		}
		q := ""
		var qSb40 strings.Builder
		for _, p := range oc.Prompt {
			if p.Text != nil {
				qSb40.WriteString(*p.Text)
			}
		}
		q += qSb40.String()
		out = append(out, protocol.OpenChoice{ObligationID: *se.Event.StateKey, Version: oc.Version, Question: q, Options: oc.Options})
	}
	slices.SortFunc(out, func(a, b protocol.OpenChoice) int {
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

func (s *Server) expired(oc protocol.ObligationContent) bool {
	exp, err := time.Parse(time.RFC3339, oc.ExpiresAt)
	return err == nil && !s.now().Before(exp)
}

// applyAnswerEffect executes an agent's binding of a message to an open choice. The agent
// proposes; this decides. The effect applies only if the message's sender is a responder,
// the obligation is open at the version the agent saw, it has not expired and the option
// exists. Otherwise nothing is written: a tap that arrived first stays canonical, and the
// answer is simply not applied. It reports whether the answer was applied.
func (s *Server) applyAnswerEffect(tx store.Tx, t *store.Turn, effect protocol.AnswerEffect) (bool, error) {
	msgs := tx.Messages(t.HistoryUpTo)
	if len(msgs) == 0 {
		return false, nil
	}
	trigger := msgs[len(msgs)-1]
	if trigger.EventID != t.TriggerEventID {
		return false, nil // the effect must be about the message that caused the turn
	}
	cur, ok := tx.Latest(protocol.TypeObligation, effect.ObligationID)
	if !ok {
		return false, nil
	}
	var oc protocol.ObligationContent
	if json.Unmarshal(cur.Event.Content, &oc) != nil || oc.Kind != protocol.ObligationKindChoice ||
		oc.Status != protocol.ObligationOpen || oc.Version != effect.Version ||
		oc.RaisedBy != t.ParticipantID || // an agent answers only the questions it asked
		!slices.Contains(oc.Responders, trigger.Sender) || s.expired(oc) {
		return false, nil
	}
	source := "text"
	var tc protocol.MessageContent
	if json.Unmarshal(trigger.Content, &tc) == nil && tc.Modality == protocol.ModalityVoice {
		source = "voice"
	}
	oc, why := answerChoice(oc, protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerSelect, OptionID: effect.OptionID}}, source, trigger.EventID)
	if why != "" {
		return false, nil
	}
	anchor := ""
	if sv, ok := tx.Latest(protocol.TypeSurface, "srf_"+effect.ObligationID); ok {
		var prev protocol.SurfaceContent
		if json.Unmarshal(sv.Event.Content, &prev) == nil {
			anchor = prev.AnchorEventID
		}
	}
	sc, err := choiceSurface(effect.ObligationID, oc, oc.Version, anchor)
	if err != nil {
		return false, err
	}
	cause := []protocol.Relation{{EventID: trigger.EventID, RelType: protocol.RelCause}}
	_, err = s.appendDrafts(tx, t.ConversationID, "", "", []draft{
		{typ: protocol.TypeObligation, sender: t.ParticipantID, stateKey: new(effect.ObligationID), content: oc, relations: cause},
		{typ: protocol.TypeSurface, sender: t.ParticipantID, stateKey: new("srf_" + effect.ObligationID), content: sc},
	})
	if err == nil {
		s.metrics.Gauge(context.Background(), s.metrics.ApprovalsOpen, -1)
	}
	return err == nil, err
}

// Acknowledger is an optional part of an Agent: it writes the reply to an answer the
// server applied on the agent's finding, so that the person (and the other modality) is
// told. The server decides whether the answer was applied; the agent only words it.
type Acknowledger interface {
	Acknowledge(ctx context.Context, history []protocol.Event, effect protocol.AnswerEffect) (protocol.AgentTurn, error)
}

// acknowledge commits the agent's acknowledgement of an applied answer. It is best effort:
// the answer itself is already committed, so a failure here only costs the sentence.
func (s *Server) acknowledge(ctx context.Context, spec AgentSpec, t *store.Turn, history []protocol.Event, cause string, effect protocol.AnswerEffect) {
	ack, ok := spec.Agent.(Acknowledger)
	if !ok {
		return
	}
	turn, err := s.callAgent(ctx, spec, t, func(ctx context.Context) (protocol.AgentTurn, error) {
		return ack.Acknowledge(ctx, history, effect)
	})
	if err != nil || ctx.Err() != nil {
		if err != nil {
			s.log.Warn("could not acknowledge a bound answer", "agent", spec.ID, "conversation", t.ConversationID, "error", err)
		}
		return
	}
	if len(turn.Parts) == 0 {
		return
	}
	if err := s.store.Update(ctx, t.ConversationID, func(tx store.Tx) error {
		_, cerr := s.commitTurn(tx, t.ConversationID, spec, t.ParticipantID, protocol.AgentTurn{Parts: turn.Parts}, cause)
		return cerr
	}); err != nil {
		s.log.Warn("could not commit the acknowledgement of a bound answer", "agent", spec.ID, "conversation", t.ConversationID, "error", err)
	}
}
