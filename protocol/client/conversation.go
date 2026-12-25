// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"encoding/json"
	"slices"
	"sort"

	"github.com/robotelos/robotelos/protocol"
)

// Participant is a participant of a conversation as a UI shows it.
type Participant struct {
	ID      string `json:"id"`
	Display string `json:"display"`
	Kind    string `json:"kind"`
	Role    string `json:"role"`
	// Membership is "join" for someone in the conversation and "invite" for
	// someone invited who has not accepted; a participant who left has "leave".
	Membership string `json:"membership"`
}

// Message is a timeline entry (a message or an outcome) as a UI shows it.
type Message struct {
	EventID    string `json:"eventId"`
	Type       string `json:"type"`
	Sender     string `json:"sender"`
	SenderName string `json:"senderName"`
	Text       string `json:"text"`
	CreatedAt  string `json:"createdAt"`
	Mine       bool   `json:"mine"`
	ReplyTo    string `json:"replyTo,omitempty"`
	// Modality is "voice" for a spoken message and empty otherwise (protocol.MessageContent).
	Modality string `json:"modality,omitempty"`
	// Interrupted, PlayedMs, TotalMs and HeardText show how much of the message the reading
	// participant heard (their own latest robotelos.heard marker, ADR 0038). Zero values mean no
	// record. HeardText is the prefix that was heard.
	Interrupted bool   `json:"interrupted,omitempty"`
	PlayedMs    int    `json:"playedMs,omitempty"`
	TotalMs     int    `json:"totalMs,omitempty"`
	HeardText   string `json:"heardText,omitempty"`
	// Unread is true on a message of another participant that comes after the reader's own read state (ADR 0053): what arrived
	// since they last read, on any of their devices.
	Unread bool `json:"unread,omitempty"`
	// AsksApproval is true on an agent message that asks for an approval (protocol.MessageContent.AsksApproval).
	AsksApproval bool `json:"asksApproval,omitempty"`
	// AsksConfirmation are the keys of the guessed values an agent message asks to confirm (protocol.MessageContent.AsksConfirmation).
	AsksConfirmation []string `json:"asksConfirmation,omitempty"`
}

// Message is the timeline event e as Project shows it, with the sender named from the current
// state. e need not be in the view any more, and the view is not copied. It never applies a heard
// marker: a marker that arrives later does not update a message already returned. Project is the
// source of truth for the heard fields.
func (s *Subscription) Message(self string, e protocol.Event) Message {
	s.mu.Lock()
	p := s.view.State[protocol.StateKey{Type: protocol.TypeParticipant, Key: e.Sender}]
	s.mu.Unlock()
	var pc protocol.ParticipantContent
	if json.Unmarshal(p.Content, &pc) != nil {
		pc.Display = "" // not in the state: named by its id
	}
	return messageOf(self, pc.Display, e)
}

func messageOf(self, senderName string, e protocol.Event) Message {
	m := Message{
		EventID: e.EventID, Type: e.Type, Sender: e.Sender, CreatedAt: e.CreatedAt,
		Mine: e.Sender == self, SenderName: senderName, Text: textOf(e),
	}
	if m.SenderName == "" {
		m.SenderName = e.Sender
	}
	for _, r := range e.Relations {
		m.ReplyTo = r.EventID
	}
	if e.Type == protocol.TypeMessage {
		var mc protocol.MessageContent
		if json.Unmarshal(e.Content, &mc) == nil {
			m.Modality = mc.Modality
			m.AsksApproval = mc.AsksApproval
			m.AsksConfirmation = mc.AsksConfirmation
		}
	}
	return m
}

// Surface is an A2UI surface: the current materialized messages and the
// plain-text fallback for a client that cannot render them.
type Surface struct {
	ID            string            `json:"id"`
	ObligationID  string            `json:"obligationId,omitempty"`
	Revision      int               `json:"revision"`
	AnchorEventID string            `json:"anchorEventId,omitempty"`
	Messages      []json.RawMessage `json:"messages"`
	Fallback      string            `json:"fallback"`
	// Actions are the action ids its buttons may send (ADR 0054); none for the surface of an obligation.
	Actions []string `json:"actions,omitempty"`
}

// Obligation is an approval request as a UI shows it.
type Obligation struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Version int    `json:"version"`
	Summary string `json:"summary"`
	Answer  string `json:"answer,omitempty"`
	// Kind is "approval" or "choice". For a choice, Options are the answers and
	// Selected is the option id that was chosen once it is answered.
	Kind     string            `json:"kind,omitempty"`
	Options  []protocol.Option `json:"options,omitempty"`
	Selected string            `json:"selected,omitempty"`
	// Source is how the answer came in: command, ui, voice or text.
	Source string `json:"source,omitempty"`
	// QuestionEventID is the message in which the agent asked a choice; empty for an approval.
	QuestionEventID string `json:"questionEventId,omitempty"`
}

// Conversation is a presentation-ready projection of a protocol.View for one
// reader. Every list is non-nil, so it serializes as [] and never as null.
type Conversation struct {
	ConversationID string        `json:"conversationId"`
	Cursor         uint64        `json:"cursor"`
	Participants   []Participant `json:"participants"`
	Messages       []Message     `json:"messages"`
	Surfaces       []Surface     `json:"surfaces"`
	Obligations    []Obligation  `json:"obligations"`
	// ReadUpTo is the latest event the reader has read, on any of their devices (ADR 0053); empty if they never marked one.
	ReadUpTo string `json:"readUpTo,omitempty"`
}

// Project builds the Conversation a reader sees from a View. self is the
// reader's participant id, used to mark the reader's own messages.
func Project(conversationID, self string, v protocol.View) Conversation {
	out := Conversation{
		ConversationID: conversationID,
		Cursor:         v.Cursor.Sequence,
		Participants:   []Participant{},
		Messages:       []Message{},
		Surfaces:       []Surface{},
		Obligations:    []Obligation{},
	}
	names := map[string]string{}
	for k, e := range v.State {
		switch k.Type {
		case protocol.TypeParticipant:
			var pc protocol.ParticipantContent
			if json.Unmarshal(e.Content, &pc) != nil {
				continue
			}
			names[k.Key] = pc.Display
			out.Participants = append(out.Participants, Participant{ID: k.Key, Display: pc.Display, Kind: pc.Kind, Role: pc.Role, Membership: pc.Membership})
		case protocol.TypeSurface:
			var sc protocol.SurfaceContent
			if json.Unmarshal(e.Content, &sc) == nil {
				out.Surfaces = append(out.Surfaces, Surface{
					ID: k.Key, ObligationID: sc.ObligationID,
					Revision: sc.Revision, AnchorEventID: sc.AnchorEventID, Messages: sc.Messages, Fallback: firstText(sc.Fallback), Actions: sc.Actions,
				})
			}
		case protocol.TypeObligation:
			var oc protocol.ObligationContent
			if json.Unmarshal(e.Content, &oc) != nil {
				continue
			}
			o := Obligation{ID: k.Key, Status: oc.Status, Version: oc.Version, Kind: oc.Kind, Options: oc.Options, QuestionEventID: oc.QuestionEventID}
			if oc.Target != nil {
				o.Summary = oc.Target.Summary
			}
			if oc.Kind == protocol.ObligationKindChoice {
				o.Summary = firstText(oc.Prompt)
			}
			if oc.Answer != nil {
				o.Answer = oc.Answer.Kind
				o.Selected = oc.Answer.OptionID
				o.Source = oc.Answer.Source
			}
			out.Obligations = append(out.Obligations, o)
		}
	}
	sort.Slice(out.Participants, func(i, j int) bool { return out.Participants[i].ID < out.Participants[j].ID })
	sort.Slice(out.Surfaces, func(i, j int) bool { return out.Surfaces[i].ID < out.Surfaces[j].ID })
	sort.Slice(out.Obligations, func(i, j int) bool { return out.Obligations[i].ID < out.Obligations[j].ID })

	// Two passes: a marker comes after its message in the timeline. The reader's own latest marker
	// (the later entry in timeline order) per message wins; others' markers are ignored.
	heard := map[string]protocol.HeardContent{}
	for _, e := range v.Timeline {
		if e.Type != protocol.TypeHeard || e.Sender != self {
			continue
		}
		var hc protocol.HeardContent
		if json.Unmarshal(e.Content, &hc) != nil {
			continue
		}
		for _, r := range e.Relations {
			if r.RelType == protocol.RelAnnotation {
				heard[r.EventID] = hc
			}
		}
	}
	if e, ok := v.State[protocol.StateKey{Type: protocol.TypeRead, Key: self}]; ok {
		var rc protocol.ReadContent
		if json.Unmarshal(e.Content, &rc) == nil {
			out.ReadUpTo = rc.EventID
		}
	}
	// What comes after the read event in the timeline is unread; with no read state, or a read event no longer in the timeline that the
	// view holds, every message of others is.
	past := out.ReadUpTo == "" || !slices.ContainsFunc(v.Timeline, func(e protocol.Event) bool { return e.EventID == out.ReadUpTo })
	for _, e := range v.Timeline {
		if e.Type == protocol.TypeHeard || e.Type == protocol.TypeRead {
			past = past || e.EventID == out.ReadUpTo
			continue // a fact about a message or a reader, not a line of the conversation
		}
		m := messageOf(self, names[e.Sender], e)
		m.Unread = past && !m.Mine
		past = past || e.EventID == out.ReadUpTo
		if h, ok := heard[e.EventID]; ok {
			m.Interrupted, m.PlayedMs, m.TotalMs, m.HeardText = h.Interrupted, h.PlayedMs, h.TotalMs, h.HeardText
		}
		out.Messages = append(out.Messages, m)
	}
	return out
}

func textOf(e protocol.Event) string {
	switch e.Type {
	case protocol.TypeMessage:
		var mc protocol.MessageContent
		if json.Unmarshal(e.Content, &mc) == nil {
			return firstText(mc.Parts)
		}
	case protocol.TypeOutcome:
		var oc protocol.OutcomeContent
		if json.Unmarshal(e.Content, &oc) != nil {
			return ""
		}
		if t := firstText(oc.Parts); t != "" {
			return "outcome (" + oc.Status + "): " + t
		}
		return "outcome: " + oc.Status
	}
	return ""
}

func firstText(parts []protocol.Part) string {
	for _, p := range parts {
		if p.Text != nil {
			return *p.Text
		}
	}
	return ""
}

// Successor reports whether a receipt says the conversation has ended, and if so
// where it continues. A conversation has a bounded lifetime (ADR 0004): when its
// segment is over, a message to it is rejected with conversation_ended and the id
// of the successor, which has the same members. Send the message there, with the
// same command_id. The robotelos package does this for you; use Successor in a
// channel adapter that sends commands itself.
func Successor(r protocol.Receipt) (string, bool) {
	if r.Disposition == protocol.Rejected && r.Error != nil && r.Error.Code == protocol.CodeConversationEnded && r.Error.Successor != "" {
		return r.Error.Successor, true
	}
	return "", false
}
