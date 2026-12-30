// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// Press implements the protocol server's Presser (ADR 0054, decision 5): a press of a widget's button is work like a request, submitted
// to the engine for the person who pressed, and planned there from what the button does, without a model. Nothing is said now: the
// engine tells what came of it, beside the widget read again. A conversation that holds as much work as it can is told so. The button
// cannot be pressed again (it is pressed once per revision), so a press that cannot be submitted now is not failed: the turn goes back
// to the queue (server.ErrAgentUnavailable) and is submitted again, which the engine takes once, keyed by the press event.
func (a *Agent) Press(ctx context.Context, history []protocol.Event, press protocol.Event) (protocol.AgentTurn, error) {
	var pc protocol.SurfacePressContent
	if err := json.Unmarshal(press.Content, &pc); err != nil || pc.SurfaceID == "" || pc.ActionID == "" {
		return protocol.AgentTurn{}, fmt.Errorf("goalagent: an unreadable press %s", press.EventID)
	}
	account, origin, predecessor, err := a.origin(ctx, press.ConversationID)
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("%w: goalagent: the press's conversation: %w", server.ErrAgentUnavailable, err)
	}
	origin.Principal, origin.Via = press.Sender, press.Via // the run acts for the person who pressed, by the path they came in
	root, err := lineageRoot(ctx, a.lineageReader(), a.log(), account, press.ConversationID, predecessor)
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("%w: goalagent: the press's lineage: %w", server.ErrAgentUnavailable, err)
	}
	req := engine.Request{
		AccountID: account, ConversationID: press.ConversationID, TriggerEventID: press.EventID, AgentID: a.AgentID, Environment: a.Environment, AdmissionsPerMinute: a.AdmissionsPerMinute, Origin: origin,
		LineageRoot: root, Press: &engine.PressRef{Surface: pc.SurfaceID, Action: pc.ActionID, Anchor: pc.AnchorEventID},
	}
	switch _, _, err := engine.Submit(ctx, a.DB, req); {
	case errors.Is(err, engine.ErrAdmissionRate), errors.Is(err, engine.ErrNoOwner):
		refused := workLimit("w1")
		if errors.Is(err, engine.ErrNoOwner) {
			refused = workNoOwner("w1")
		}
		if a.Narrator == nil {
			return protocol.AgentTurn{}, errors.New("goalagent: a narrator is required")
		}
		msg, err := a.Narrator.Compose(ctx, narrator.Input{History: narratorHistory(history), Facts: []narrator.Fact{refused}})
		if err != nil {
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: write the reply: %w", err)
		}
		return say(msg.Text), nil
	case err != nil:
		return protocol.AgentTurn{}, fmt.Errorf("%w: goalagent: submit the press: %w", server.ErrAgentUnavailable, err)
	}
	return protocol.AgentTurn{Silent: true}, nil
}
