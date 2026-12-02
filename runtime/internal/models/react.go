// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"fmt"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/narrator"
	"github.com/robotelos/robotelos/runtime/internal/prompts"
)

// Message is one earlier turn of a conversation, said by RoleUser or RoleModel.
type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// The roles of a Message.
const (
	RoleUser  = "user"
	RoleModel = "model"
)

// ReAct returns the model of the steps of a ReAct run. One model of the process answers every agent:
// the model and the parameters of the release are not used.
func (m *Models) ReAct() engine.StepModel { return reactModel{m} }

type reactModel struct{ m *Models }

// Step implements engine.StepModel. No tools are offered, so a final step is asked like every other.
// A step that cannot be built wraps engine.ErrRefused: nothing was sent. A failure of the call is
// returned as it is, for the engine to repeat.
func (r reactModel) Step(ctx context.Context, req engine.StepRequest) (engine.StepResult, error) {
	step, err := r.prepare(req)
	if err != nil {
		return engine.StepResult{}, fmt.Errorf("models: build the ReAct step: %w: %w", engine.ErrRefused, err)
	}
	resp, err := r.m.sendTools(ctx, step)
	if err != nil {
		return engine.StepResult{}, err
	}
	return engine.StepResult{Text: resp.Text}, nil
}

// prepare puts the agent into the system prompt and the earlier turns before the new message. What a
// person, an agent or a release wrote is escaped, so it cannot close or open a tag of the prompt.
func (r reactModel) prepare(req engine.StepRequest) (toolStep, error) {
	turns := make([]Message, 0, len(req.History))
	for i, h := range req.History {
		var role string
		switch h.Role {
		case engine.HistoryRolePerson:
			role = RoleUser
		case engine.HistoryRoleAgent:
			role = RoleModel
		default:
			return toolStep{}, fmt.Errorf("models: history item %d has an unknown role", i)
		}
		turns = append(turns, Message{Role: role, Text: narrator.Escape(h.Text)})
	}
	system := strings.NewReplacer(
		prompts.InstructionsPlaceholder, narrator.Escape(req.Agent.Instructions),
		prompts.PersonalityPlaceholder, narrator.Escape(req.Agent.Personality),
	).Replace(prompts.React().Text)
	return r.m.prepareTools(ToolModelRequest{System: system, Messages: turns, Prompt: narrator.Escape(req.Text)})
}
