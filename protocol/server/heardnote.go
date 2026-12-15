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

// HeardReply is an agent message of a turn's history that the person who wrote the turn's message
// did not hear in full, by that person's latest heard marker of it (ADR 0038 M11, A8). The server
// decides from the marker; the agent only words a note for its model.
type HeardReply struct {
	EventID     string // the agent message
	Interrupted bool   // the playback was cut
	PlayedMs    int    // how much was played, an estimate (method "estimate")
	TotalMs     int    // how long the whole message takes to speak
	// HeardText is the heard words, whitespace collapsed, when they are a word-boundary prefix of the
	// stored message text; empty when nothing usable is known. Never text that is not in the message.
	HeardText string
}

type heardKey struct{}

// Heard returns the agent messages of the turn's history that the person who wrote the message a
// turn answers did not hear in full, in history order (ADR 0038 A8). Every agent call of the turn
// sees the same list: the first Reply, a further Reply after a refused answer or re-ask, and
// Acknowledge. It is empty outside a turn, on a Resume turn, and when no marker says a message was
// cut or not played. A message heard in full is not listed. An agent that turns the list into model
// input must not mark it as more trusted than the person's own text: a person can type words that look
// like any note the agent writes.
func Heard(ctx context.Context) []HeardReply {
	h, _ := ctx.Value(heardKey{}).([]HeardReply)
	return h
}

// heardRepliesFor lists the agent messages of history that the sender of its last message (the
// listener) did not hear in full, in history order, from that listener's markers with a sequence up
// to upTo. It reads the markers once, and not at all when history holds no agent message.
//
// The rule, decided here from the stored content and never from the client's word alone:
//   - only markers whose sender is the listener and whose robotelos.annotation names an agent
//     message of history count; a later marker beyond upTo is not read, so it hides nothing;
//   - a marker whose content does not decode or breaks 0 <= played_ms <= total_ms <=
//     protocol.HeardTotalCapMs(text) is skipped, so it does not hide an earlier valid one;
//   - of the remaining markers the latest per message wins (ADR 0038 M4);
//   - heard in full (no entry): played_ms > 0 and either not interrupted, or the heard text is the
//     whole message text;
//   - otherwise one entry. Its HeardText is the heard text with whitespace collapsed when it is a
//     word-boundary prefix of the message text (protocol.HeardTextIsPrefix), else empty: a text the
//     message does not hold never reaches the agent.
func heardRepliesFor(r store.Reader, upTo uint64, history []protocol.Event) []HeardReply {
	if len(history) == 0 {
		return nil
	}
	listener := history[len(history)-1].Sender
	texts := map[string]string{}
	for _, e := range history {
		var mc protocol.MessageContent
		if e.Type == protocol.TypeMessage && json.Unmarshal(e.Content, &mc) == nil && mc.Agent != nil {
			texts[e.EventID] = protocol.MessageText(mc.Parts)
		}
	}
	if len(texts) == 0 {
		return nil
	}
	latest := map[string]protocol.HeardContent{}
	for _, m := range r.HeardMarkersUpTo(upTo) {
		if m.Event.Sender != listener {
			continue
		}
		target, ok := annotated(m.Event, texts)
		if !ok {
			continue
		}
		var hc protocol.HeardContent
		if json.Unmarshal(m.Event.Content, &hc) != nil || hc.PlayedMs < 0 || hc.PlayedMs > hc.TotalMs ||
			hc.TotalMs > protocol.HeardTotalCapMs(texts[target]) {
			continue
		}
		latest[target] = hc
	}
	var out []HeardReply
	for _, e := range history {
		hc, ok := latest[e.EventID]
		if !ok {
			continue
		}
		text := texts[e.EventID]
		whole := protocol.HeardTextIsPrefix(text, hc.HeardText) && protocol.HeardTextIsPrefix(hc.HeardText, text)
		if hc.PlayedMs > 0 && (!hc.Interrupted || whole) {
			continue // heard in full
		}
		h := HeardReply{EventID: e.EventID, Interrupted: hc.Interrupted, PlayedMs: hc.PlayedMs, TotalMs: hc.TotalMs}
		if protocol.HeardTextIsPrefix(text, hc.HeardText) {
			h.HeardText = strings.Join(strings.Fields(hc.HeardText), " ")
		}
		out = append(out, h)
	}
	return out
}

// annotated returns the message of texts that a heard event annotates, the way
// store.IsHeardMarkerOf matches it.
func annotated(e protocol.Event, texts map[string]string) (string, bool) {
	if e.Type != protocol.TypeHeard {
		return "", false
	}
	for _, rel := range e.Relations {
		if rel.RelType != protocol.RelAnnotation {
			continue
		}
		if _, ok := texts[rel.EventID]; ok {
			return rel.EventID, true
		}
	}
	return "", false
}
