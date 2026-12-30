// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
)

// environmentUnknown is the environment of an event whose row did not state one: a row reported before the environment was.
const environmentUnknown = "unknown"

// The provider and the model of the row of a voice call (see usagestore.ProviderVoice and ModelVoice).
const (
	voiceProvider = "robotelos"
	voiceModel    = "voice-call"
)

// rated is what rating makes of the claimed rows: an event per row that can be sent, and the reason for each row that cannot.
type rated struct {
	events []usage.Event
	held   map[string]string // source key -> why it cannot be rated
}

// rate turns rows into events with the catalog. It reads and writes nothing else.
func rate(rows []inboxRow, catalog *usage.Catalog) rated {
	out := rated{held: map[string]string{}}
	for _, r := range rows {
		if r.voiceSeconds > 0 {
			// A voice call is not rated: its minutes are the quantity a plan prices.
			out.events = append(out.events, voiceEvent(r))
			continue
		}
		if r.provider == voiceProvider && r.model == voiceModel {
			// A voice call that arrives without its seconds (a control plane or an agent older than the voice rows dropped them) must not
			// be rated as a model call of zero credits and marked forwarded: it waits, and an operator sees it.
			out.held[r.key] = "a voice call without its seconds"
			continue
		}
		credits, err := catalog.Credits(r.provider, r.model, r.status, r.input, r.output, r.reasoning)
		if err != nil {
			out.held[r.key] = err.Error()
			continue
		}
		out.events = append(out.events, usage.Event{ID: r.key, Subject: usage.SubjectKey(r.account), Time: r.at.UTC(), Data: map[string]any{
			"credits": credits, "input_tokens": r.input, "output_tokens": r.output, "cached_input_tokens": r.cached, "reasoning_tokens": r.reasoning,
			"provider": r.provider, "model": r.model, "traffic_class": r.class, "status": r.status, "member": r.member, "agent": r.agent,
			"conversation": r.conversation, "turn": r.turn, "environment": environmentOf(r), "fleet": r.fleet,
		}})
	}
	return out
}

// voiceEvent is the event of a finished voice call: its length in minutes, and the seconds it was counted from.
func voiceEvent(r inboxRow) usage.Event {
	return usage.Event{ID: r.key, Type: usage.EventTypeVoice, Subject: usage.SubjectKey(r.account), Time: r.at.UTC(), Data: map[string]any{
		"minutes": float64(r.voiceSeconds) / 60, "seconds": r.voiceSeconds, "member": r.member, "agent": r.agent,
		"environment": environmentOf(r), "fleet": r.fleet,
	}}
}

func environmentOf(r inboxRow) string {
	if r.environment == "" {
		return environmentUnknown
	}
	return r.environment
}
