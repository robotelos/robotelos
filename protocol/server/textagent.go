// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/robotelos/robotelos/protocol"
)

// TextAgent adapts a plain function to an Agent. fn gets the text of the last
// message and returns the reply text; a returned error ends the turn as a failed
// outcome. It never asks for approval, so it is the smallest agent you can write:
//
//	server.AgentSpec{ID: "echo", Version: "1", Display: "Echo",
//		Agent: server.TextAgent(func(ctx context.Context, text string) (string, error) {
//			return "You said: " + text, nil
//		})}
//
// To ask a human for approval, implement Agent yourself.
func TextAgent(fn func(ctx context.Context, text string) (string, error)) Agent {
	return textAgent(fn)
}

type textAgent func(ctx context.Context, text string) (string, error)

func (f textAgent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	out, err := f(ctx, LastText(history))
	if err != nil {
		return protocol.AgentTurn{}, err
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(out)}}, nil
}

func (textAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, errors.New("server: a TextAgent never asks for approval")
}

// LastText is the text of the last event of a history, which is the message an
// agent is answering. It is empty if there is none.
func LastText(history []protocol.Event) string {
	if len(history) == 0 {
		return ""
	}
	var mc protocol.MessageContent
	if err := json.Unmarshal(history[len(history)-1].Content, &mc); err != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range mc.Parts {
		if p.Text != nil {
			b.WriteString(*p.Text)
		}
	}
	return b.String()
}
