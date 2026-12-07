// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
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

// Step implements engine.StepModel. The tools of the release are offered unless the step is final, which
// asks for an answer and offers none. The settled tool calls before the step are replayed as earlier
// exchanges. A step that cannot be built wraps engine.ErrRefused: nothing was sent. A failure of the
// call is returned as it is, for the engine to repeat.
func (r reactModel) Step(ctx context.Context, req engine.StepRequest) (engine.StepResult, error) {
	step, err := r.prepare(req)
	if err != nil {
		return engine.StepResult{}, fmt.Errorf("models: build the ReAct step: %w: %w", engine.ErrRefused, err)
	}
	resp, err := r.m.sendTools(ctx, step)
	if err != nil {
		return engine.StepResult{}, err
	}
	result := engine.StepResult{Text: resp.Text}
	for _, call := range resp.Requests {
		result.Requests = append(result.Requests, engine.ToolRequest{CallID: call.CallID, Name: call.Name, Input: call.Input})
	}
	return result, nil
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
	specs := toolSpecsOf(req.Agent)
	return r.m.prepareTools(ToolModelRequest{
		System: system, Messages: turns, Prompt: narrator.Escape(req.Text),
		Tools: specs, History: exchangesOf(req.ToolResults, specs), NoTools: req.Final,
	})
}

// toolSpecsOf lists the tools of the release. A tool is identified by its pinned version when the
// release has one, else by server and name. Its schema is checked by prepareTools.
func toolSpecsOf(agent engine.Agent) []ToolSpec {
	if agent.React == nil {
		return nil
	}
	specs := make([]ToolSpec, 0, len(agent.React.Tools))
	for _, t := range agent.React.Tools {
		id := t.Server + "/" + t.Name
		if t.ServerID != "" && t.ToolVersionID != "" {
			id = t.ServerID + "/" + t.ToolVersionID
		}
		specs = append(specs, ToolSpec{ID: id, Name: t.Name, Description: t.Description, InputSchema: t.InputSchema})
	}
	return specs
}

// exchangesOf groups the settled tool calls by model step, in the numeric order of their keys. The text of
// a result is untrusted: it is only ever the output of a tool message, as data, and an error is marked as one.
func exchangesOf(results []engine.ToolResult, specs []ToolSpec) []ToolExchange {
	idOf := make(map[string]string, len(specs))
	for _, s := range specs {
		idOf[s.Name] = s.ID
	}
	ordered := append([]engine.ToolResult(nil), results...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Step != ordered[j].Step {
			return ordered[i].Step < ordered[j].Step
		}
		return ordered[i].Index < ordered[j].Index
	})
	var out []ToolExchange
	for i, r := range ordered {
		if i == 0 || ordered[i-1].Step != r.Step {
			out = append(out, ToolExchange{})
		}
		ex := &out[len(out)-1]
		if r.Refused {
			// Never sent: no tool id, because the name may be of no tool of the release.
			ex.Requests = append(ex.Requests, ToolCall{CallID: r.CallID, Name: r.Name, Input: r.Input, Refused: true})
			ex.Results = append(ex.Results, ToolResult{CallID: r.CallID, Name: r.Name, Output: outputOf(r), Refused: true})
			continue
		}
		ex.Requests = append(ex.Requests, ToolCall{CallID: r.CallID, ToolID: idOf[r.Name], Name: r.Name, Input: r.Input})
		ex.Results = append(ex.Results, ToolResult{CallID: r.CallID, ToolID: idOf[r.Name], Name: r.Name, Output: outputOf(r)})
	}
	return out
}

// outputOf renders a result as the JSON object of the tool message.
func outputOf(r engine.ToolResult) json.RawMessage {
	if r.IsError {
		out, _ := json.Marshal(struct {
			IsError bool   `json:"is_error"`
			Error   string `json:"error"`
		}{true, r.Text})
		return out
	}
	out, _ := json.Marshal(struct {
		Text string `json:"text"`
	}{r.Text})
	return out
}
