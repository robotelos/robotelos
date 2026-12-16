// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// raiseChoice records a choice obligation and the surface that presents it. Like an
// approval it runs inside the transaction that commits the agent's turn. The prompt is
// the agent's own text; the options and the surface come from the request, by code.
func (s *Server) raiseChoice(tx store.Tx, t *store.Turn, spec AgentSpec, turn protocol.AgentTurn) error {
	if err := turn.Choice.Validate(); err != nil {
		return fmt.Errorf("choice: %w", err)
	}
	owner := ""
	if m, ok := tx.Member(t.ParticipantID); ok {
		owner = m.Owner
	}
	if owner == "" {
		return errors.New("choice: the agent has no owner to ask")
	}
	if len(turn.Parts) == 0 {
		return errors.New("choice: the agent must write the question")
	}
	oblID := protocol.NewID("obl")
	oc := protocol.ObligationContent{
		Kind: protocol.ObligationKindChoice, Version: 1, Status: protocol.ObligationOpen, RaisedBy: t.ParticipantID,
		Responders: []string{owner}, Prompt: turn.Parts, Options: turn.Choice.Options,
		ExpiresAt: s.now().Add(s.ttl).UTC().Format(time.RFC3339),
	}
	sc, err := choiceSurface(oblID, oc, 1, t.TriggerEventID)
	if err != nil {
		return err
	}
	// The agent's question is a normal message, so every client and the voice gateway
	// read it; the obligation and its surface follow in the same commit. The obligation
	// names the question by the id the journal gives it. The question asks to pick an option, not to confirm a guess: the keys of
	// AsksConfirmation are dropped.
	questionID, err := s.commitTurn(tx, t.ConversationID, spec, t.ParticipantID, protocol.AgentTurn{Parts: turn.Parts}, t.TriggerEventID)
	if err != nil {
		return err
	}
	// A backstop: the turn passed to commitTurn is never silent and has parts, so an empty
	// id cannot happen today. It stops an obligation that names nothing if that changes.
	if questionID == "" {
		return errors.New("choice: the question was not written, so the choice has no question to name")
	}
	oc.QuestionEventID = questionID
	_, err = s.appendDrafts(tx, t.ConversationID, "", "", []draft{
		{
			typ: protocol.TypeObligation, sender: t.ParticipantID, stateKey: new(oblID), content: oc,
			relations: []protocol.Relation{{EventID: t.TriggerEventID, RelType: protocol.RelCause}},
		},
		{typ: protocol.TypeSurface, sender: t.ParticipantID, stateKey: new("srf_" + oblID), content: sc},
	})
	if err != nil {
		return err
	}
	// Counted once the writes are in, so a failed turn does not leave the gauge too high.
	s.metrics.Gauge(context.Background(), s.metrics.ApprovalsOpen, 1)
	return nil
}

// choiceSurface builds the A2UI surface of a choice from its options only. A button
// carries the obligation id and the option id, nothing else.
func choiceSurface(oblID string, oc protocol.ObligationContent, revision int, anchor string) (protocol.SurfaceContent, error) {
	surfaceID := "srf_" + oblID
	question := ""
	var questionSb66 strings.Builder
	for _, p := range oc.Prompt {
		if p.Text != nil {
			questionSb66.WriteString(*p.Text)
		}
	}
	question += questionSb66.String()
	text := func(id, s, variant string) map[string]any {
		m := map[string]any{"id": id, "component": "Text", "text": s}
		if variant != "" {
			m["variant"] = variant
		}
		return m
	}
	comps := []map[string]any{{"id": "root", "component": "Card", "child": "layout"}}
	var fallback string
	switch oc.Status {
	case protocol.ObligationOpen:
		ids := make([]string, 0, len(oc.Options))
		fallback = question
		var fallbackSb84 strings.Builder
		for i, o := range oc.Options {
			id := fmt.Sprintf("opt%d", i)
			ids = append(ids, id)
			comps = append(comps,
				map[string]any{
					"id": id, "component": "Button", "child": id + "_label", "variant": "default",
					"action": map[string]any{"event": map[string]any{
						"name":    protocol.CmdAnswerObligation,
						"context": map[string]any{"obligation_id": oblID, "option_id": o.ID},
					}},
				},
				text(id+"_label", o.Label, ""))
			fmt.Fprintf(&fallbackSb84, "\n%d. %s", i+1, o.Label)
		}
		fallback += fallbackSb84.String()
		comps = append(comps,
			map[string]any{"id": "layout", "component": "Column", "children": []string{"question", "buttons"}},
			text("question", question, ""),
			map[string]any{"id": "buttons", "component": "Row", "children": ids})
	default:
		chosen := ""
		if oc.Answer != nil {
			for _, o := range oc.Options {
				if o.ID == oc.Answer.OptionID {
					chosen = o.Label
				}
			}
		}
		comps = append(comps,
			map[string]any{"id": "layout", "component": "Column", "children": []string{"question", "status"}},
			text("question", question, ""),
			text("status", "Chosen: "+chosen, "caption"))
		fallback = question + "\nChosen: " + chosen
	}
	msgs := []any{
		map[string]any{"version": "1.0", "createSurface": map[string]any{"surfaceId": surfaceID, "catalogId": basicCatalogID}},
		map[string]any{"version": "1.0", "updateComponents": map[string]any{"surfaceId": surfaceID, "components": comps}},
	}
	raw := make([]json.RawMessage, 0, len(msgs))
	for _, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			return protocol.SurfaceContent{}, fmt.Errorf("marshal surface: %w", err)
		}
		raw = append(raw, b)
	}
	return protocol.SurfaceContent{
		Format: "a2ui/1.0", CatalogID: basicCatalogID, Revision: revision, Messages: raw,
		Fallback: []protocol.Part{protocol.TextPart(fallback)}, ObligationID: oblID, AnchorEventID: anchor,
	}, nil
}

// answerChoice applies a select answer to an open choice obligation. The caller has
// checked the responder, the version and the expiry.
func answerChoice(oc protocol.ObligationContent, in protocol.AnswerObligationContent, source, via string) (protocol.ObligationContent, string) {
	if in.Answer.Kind != protocol.AnswerSelect {
		return oc, "answer.kind must be select for a choice"
	}
	known := false
	for _, o := range oc.Options {
		known = known || o.ID == in.Answer.OptionID
	}
	if !known {
		return oc, "unknown option"
	}
	oc.Version++
	oc.Status = protocol.ObligationAnswered
	oc.Answer = &protocol.Answer{Kind: protocol.AnswerSelect, OptionID: in.Answer.OptionID, Source: source, ViaEvent: via}
	return oc, ""
}
