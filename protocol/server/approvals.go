// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

const basicCatalogID = "https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json"

func stale(cmd protocol.Command, msg string) protocol.Receipt {
	r := reject(cmd, protocol.CodeStaleTarget, msg)
	r.Disposition = protocol.Stale
	return r
}

// raiseApproval records an obligation and the surface that presents it, and
// remembers the agent turn to resume. It runs inside the transaction that
// commits the agent's turn.
func (s *Server) raiseApproval(tx store.Tx, t *store.Turn, spec AgentSpec, turn protocol.AgentTurn) error {
	req := *turn.Approval
	digest, err := protocol.ApprovalDigest(req)
	if err != nil {
		return err
	}
	owner := ""
	if m, ok := tx.Member(t.ParticipantID); ok {
		owner = m.Owner
	}
	oblID := protocol.NewID("obl")
	prompt := turn.Parts
	if len(prompt) == 0 {
		prompt = []protocol.Part{protocol.TextPart(req.Summary)}
	}
	oc := protocol.ObligationContent{
		Kind: "approval", Version: 1, Status: protocol.ObligationOpen, RaisedBy: t.ParticipantID,
		Responders: []string{owner}, Prompt: prompt,
		Target: &protocol.ObligationTarget{
			OperationRef: protocol.NewID("op"), EffectiveDigest: digest, Summary: req.Summary,
		},
		ExpiresAt: s.now().Add(s.ttl).UTC().Format(time.RFC3339),
	}
	srfID := "srf_" + oblID
	sc, err := approvalSurface(oblID, oc, 1, t.TriggerEventID)
	if err != nil {
		return err
	}
	if _, err := s.appendDrafts(tx, t.ConversationID, "", "", []draft{
		{
			typ: protocol.TypeObligation, sender: t.ParticipantID, stateKey: new(oblID), content: oc,
			relations: []protocol.Relation{{EventID: t.TriggerEventID, RelType: protocol.RelCause}},
		},
		{typ: protocol.TypeSurface, sender: t.ParticipantID, stateKey: new(srfID), content: sc},
	}); err != nil {
		return err
	}
	s.metrics.Count(context.Background(), s.metrics.ApprovalsRaised, 1, attr(telemetry.KeyAgentID, spec.ID))
	s.metrics.Gauge(context.Background(), s.metrics.ApprovalsOpen, 1)
	tx.PutPending(store.PendingApproval{
		ObligationID: oblID, ParticipantID: t.ParticipantID, AgentID: spec.ID,
		Request: req, HistoryUpTo: t.HistoryUpTo, SurfaceID: srfID,
	})
	return nil
}

// approvalSurface builds the A2UI surface for an obligation. The server builds
// it from the obligation, so an agent cannot attach its own actions to it.
// The buttons carry only the obligation id and the choice; the digest and the
// version come from the obligation the client already holds.
func approvalSurface(oblID string, oc protocol.ObligationContent, revision int, anchor string) (protocol.SurfaceContent, error) {
	surfaceID := "srf_" + oblID
	text := func(id, s, variant string) map[string]any {
		m := map[string]any{"id": id, "component": "Text", "text": s}
		if variant != "" {
			m["variant"] = variant
		}
		return m
	}
	button := func(id, label, choice, variant string) []map[string]any {
		return []map[string]any{
			{
				"id": id, "component": "Button", "child": id + "_label", "variant": variant,
				"action": map[string]any{"event": map[string]any{
					"name":    protocol.CmdAnswerObligation,
					"context": map[string]any{"obligation_id": oblID, "choice": choice},
				}},
			},
			text(id+"_label", label, ""),
		}
	}
	var comps []map[string]any
	var fallback string
	switch oc.Status {
	case protocol.ObligationOpen:
		comps = append(comps,
			map[string]any{"id": "root", "component": "Card", "child": "layout"},
			map[string]any{"id": "layout", "component": "Column", "children": []string{"title", "summary", "buttons"}},
			text("title", "Approval required", "caption"),
			text("summary", oc.Target.Summary, ""),
			map[string]any{"id": "buttons", "component": "Row", "children": []string{"approve", "reject"}},
		)
		comps = append(comps, button("approve", "Approve", protocol.AnswerApprove, "primary")...)
		comps = append(comps, button("reject", "Reject", protocol.AnswerReject, "default")...)
		fallback = fmt.Sprintf("Approval required: %s. Answer approve or reject.", oc.Target.Summary)
	default:
		label := "Approved"
		if oc.Answer != nil && oc.Answer.Kind == protocol.AnswerReject {
			label = "Rejected"
		}
		comps = append(comps,
			map[string]any{"id": "root", "component": "Card", "child": "layout"},
			map[string]any{"id": "layout", "component": "Column", "children": []string{"title", "summary", "status"}},
			text("title", "Approval", "caption"),
			text("summary", oc.Target.Summary, ""),
			text("status", label, ""),
		)
		fallback = fmt.Sprintf("%s: %s.", label, oc.Target.Summary)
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

// answerObligation decides an answer inside the conversation's transaction.
// Exactly one answer is canonical: a later one finds the obligation answered
// and gets STALE.
func (s *Server) answerObligation(ctx context.Context, tx store.Tx, p Principal, cmd protocol.Command) (protocol.Receipt, error) {
	var target protocol.AnswerObligationTarget
	var in protocol.AnswerObligationContent
	if err := unmarshal(cmd.Target, &target); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "target: "+err.Error()), nil
	}
	if err := unmarshal(cmd.Content, &in); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "content: "+err.Error()), nil
	}
	cur, ok := tx.Latest(protocol.TypeObligation, target.ObligationID)
	if !ok {
		return reject(cmd, protocol.CodeUnknownTarget, "unknown obligation"), nil
	}
	var oc protocol.ObligationContent
	if err := json.Unmarshal(cur.Event.Content, &oc); err != nil {
		return reject(cmd, protocol.CodeInternal, "unreadable obligation"), nil
	}
	if !slices.Contains(oc.Responders, p.ID) {
		return reject(cmd, protocol.CodeNotAuthorized, "you are not a responder of this obligation"), nil
	}
	if oc.Status != protocol.ObligationOpen || oc.Version != target.ExpectedVersion {
		s.metrics.Count(ctx, s.metrics.ApprovalsAnswered, 1, attr(telemetry.KeyAnswer, "stale"))
		return stale(cmd, "the obligation is no longer open at this version"), nil
	}
	if exp, err := time.Parse(time.RFC3339, oc.ExpiresAt); err == nil && !s.now().Before(exp) {
		s.metrics.Count(ctx, s.metrics.ApprovalsAnswered, 1, attr(telemetry.KeyAnswer, "expired"))
		s.metrics.Gauge(ctx, s.metrics.ApprovalsOpen, -1)
		return reject(cmd, protocol.CodeExpired, "the obligation has expired"), nil
	}
	isChoice := oc.Kind == protocol.ObligationKindChoice
	if isChoice {
		var why string
		if oc, why = answerChoice(oc, in, "ui", ""); why != "" {
			return reject(cmd, protocol.CodeInvalidCommand, why), nil
		}
	} else {
		if in.Answer.Kind != protocol.AnswerApprove && in.Answer.Kind != protocol.AnswerReject {
			return reject(cmd, protocol.CodeInvalidCommand, "answer.kind must be approve or reject"), nil
		}
		if in.Answer.Kind == protocol.AnswerApprove && (oc.Target == nil || in.RequestDigest != oc.Target.EffectiveDigest) {
			s.metrics.Count(ctx, s.metrics.ApprovalsAnswered, 1, attr(telemetry.KeyAnswer, "stale"))
			return stale(cmd, "the approval does not match what is being offered"), nil
		}
		oc.Version++
		oc.Status = protocol.ObligationAnswered
		oc.Answer = &protocol.Answer{Kind: in.Answer.Kind, Source: "command"}
	}
	anchor := ""
	if sv, ok := tx.Latest(protocol.TypeSurface, "srf_"+target.ObligationID); ok {
		var prev protocol.SurfaceContent
		if json.Unmarshal(sv.Event.Content, &prev) == nil {
			anchor = prev.AnchorEventID
		}
	}
	build := approvalSurface
	if isChoice {
		build = choiceSurface
	}
	sc, err := build(target.ObligationID, oc, oc.Version, anchor)
	if err != nil {
		return reject(cmd, protocol.CodeInternal, "surface"), nil
	}
	evs, err := s.appendDrafts(tx, cmd.ConversationID, p.ID, cmd.CommandID, []draft{
		{typ: protocol.TypeObligation, sender: p.ID, stateKey: new(target.ObligationID), content: oc},
		{typ: protocol.TypeSurface, sender: p.ID, stateKey: new("srf_" + target.ObligationID), content: sc},
	})
	if err != nil {
		return protocol.Receipt{}, err
	}
	s.metrics.Count(ctx, s.metrics.ApprovalsAnswered, 1, attr(telemetry.KeyAnswer, in.Answer.Kind))
	s.metrics.Gauge(ctx, s.metrics.ApprovalsOpen, -1)
	if started, perr := time.Parse(time.RFC3339, oc.ExpiresAt); perr == nil {
		s.metrics.Seconds(ctx, s.metrics.ApprovalTimeToReply, time.Until(started.Add(-s.ttl))*-1, attr(telemetry.KeyAnswer, in.Answer.Kind))
	}
	if pa, ok := tx.TakePending(target.ObligationID); ok {
		tx.EnqueueTurn(store.Turn{
			ID: protocol.NewID("trn"), ConversationID: cmd.ConversationID, Kind: store.TurnResume,
			ParticipantID: pa.ParticipantID, AgentID: pa.AgentID, TriggerEventID: evs[0].Event.EventID, HistoryUpTo: pa.HistoryUpTo,
			Subject:     p.ID,
			Resume:      &store.ResumeData{Request: pa.Request, Approved: in.Answer.Kind == protocol.AnswerApprove, AnswerEventID: evs[0].Event.EventID},
			Traceparent: traceparentOf(ctx),
			RunID:       runIDFrom(ctx),
		})
	}
	return receiptFor(cmd.ConversationID, cmd, evs), nil
}
