// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	gollama "github.com/firebase/genkit/go/plugins/ollama"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// ToolSpec describes a tool that the model may request. The model adapter never executes it.
type ToolSpec struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// ToolCall is a validated tool request emitted by the model.
type ToolCall struct {
	CallID string          `json:"call_id"`
	ToolID string          `json:"tool_id"`
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input"`
	// Refused marks a request that the engine recorded without sending it. It is replayed as the model
	// asked, whatever the name and the input: the tool may not exist and the input may be anything.
	Refused bool `json:"refused,omitempty"`
}

// ToolResult is a previously recorded result supplied by the engine on a later model step.
type ToolResult struct {
	CallID string          `json:"call_id"`
	ToolID string          `json:"tool_id"`
	Name   string          `json:"name"`
	Output json.RawMessage `json:"output"`
	// Refused marks the result of a request that was never sent. It needs no tool id.
	Refused bool `json:"refused,omitempty"`
}

// ToolExchange is one batch of requests and the matching results already recorded by the engine.
type ToolExchange struct {
	Requests []ToolCall   `json:"requests"`
	Results  []ToolResult `json:"results"`
}

// ToolModelRequest is a single ReAct model step, including prior recorded tool exchanges.
type ToolModelRequest struct {
	System string `json:"system"`
	Prompt string `json:"prompt"`
	// Messages are the earlier turns of the conversation, between the system message and the prompt.
	Messages []Message      `json:"messages,omitempty"`
	Tools    []ToolSpec     `json:"tools"`
	History  []ToolExchange `json:"history,omitempty"`
	// NoTools asks for an answer: no tool is offered. The specs of Tools still check and replay History.
	NoTools bool `json:"no_tools,omitempty"`
}

// ToolModelResponse holds the model text, the tool requests, or both: a model may say something and ask
// for a tool in one answer.
type ToolModelResponse struct {
	Text     string     `json:"text,omitempty"`
	Requests []ToolCall `json:"requests,omitempty"`
}

// RequestTools performs one Genkit generation step and returns tool requests for the caller
// to authorize and dispatch. Genkit's auto-execution loop is explicitly disabled.
func (m *Models) RequestTools(ctx context.Context, req ToolModelRequest) (ToolModelResponse, error) {
	step, err := m.prepareTools(req)
	if err != nil {
		return ToolModelResponse{}, err
	}
	return m.sendTools(ctx, step)
}

// toolStep is a ReAct step that is built and not yet sent.
type toolStep struct {
	toolByName map[string]ToolSpec
	toolRefs   []ai.ToolRef
	messages   []*ai.Message
	digest     string
	round      int
	noTools    bool
}

// prepareTools builds the request of a step. An error means that nothing was sent.
func (m *Models) prepareTools(req ToolModelRequest) (toolStep, error) {
	if err := configured(m.cfg.ReAct, "ReAct"); err != nil {
		return toolStep{}, err
	}
	toolByName := make(map[string]ToolSpec, len(req.Tools))
	var toolRefs []ai.ToolRef
	for _, spec := range req.Tools {
		if spec.ID == "" || spec.Name == "" {
			return toolStep{}, errors.New("models: tool id and name are required")
		}
		if _, exists := toolByName[spec.Name]; exists {
			return toolStep{}, fmt.Errorf("models: duplicate tool name %q", spec.Name)
		}
		schema, err := decodeToolSchema(spec.InputSchema)
		if err != nil {
			return toolStep{}, fmt.Errorf("models: tool %q schema: %w", spec.Name, err)
		}
		if err := inputschema.Check(schema); err != nil {
			return toolStep{}, fmt.Errorf("models: tool %q schema: %w", spec.Name, err)
		}
		toolByName[spec.Name] = spec
		if req.NoTools {
			continue
		}
		// The callback is intentionally unreachable for RequestTools: the generation
		// option below returns requests instead of executing registered tool actions.
		toolRefs = append(toolRefs, ai.NewTool[any, any](spec.Name, spec.Description,
			func(*ai.ToolContext, any) (any, error) {
				return nil, errors.New("models: tool execution is owned by the engine")
			}, ai.WithInputSchema(schema)))
	}

	messages, err := buildToolMessages(req, toolByName)
	if err != nil {
		return toolStep{}, err
	}
	// The digest covers what decides the answer: the turns, the prompt with the recorded exchanges, and the tools.
	conversation, err := json.Marshal(struct {
		Messages []Message      `json:"messages,omitempty"`
		Prompt   string         `json:"prompt"`
		History  []ToolExchange `json:"history,omitempty"`
		NoTools  bool           `json:"no_tools,omitempty"`
	}{req.Messages, req.Prompt, req.History, req.NoTools})
	if err != nil {
		return toolStep{}, fmt.Errorf("models: encode the ReAct conversation: %w", err)
	}
	digest := requestDigest(m.cfg.DigestKey, m.cfg.ReAct, req.System, string(conversation), req.Tools)
	return toolStep{toolByName: toolByName, toolRefs: toolRefs, messages: messages, digest: digest, round: len(req.History), noTools: req.NoTools}, nil
}

// sendTools asks the ReAct model once. On Azure it goes through the plugin that never retries.
func (m *Models) sendTools(ctx context.Context, step toolStep) (ToolModelResponse, error) {
	temperature := m.cfg.ReAct.Temperature
	var resp *ai.ModelResponse
	err := m.tel.observe(ctx, "react", m.cfg.Provider, m.cfg.ReAct.Name, step.digest, func(ctx context.Context) (*ai.GenerationUsage, error) {
		var callErr error
		if m.cfg.Provider == ProviderAzure {
			resp, callErr = genkit.Generate(withTemperature(ctx, temperature), m.g,
				ai.WithModelName(azureReActProvider+"/"+m.cfg.ReAct.Name), ai.WithMessages(step.messages...),
				ai.WithTools(step.toolRefs...), ai.WithReturnToolRequests(true))
		} else {
			resp, callErr = genkit.Generate(ctx, m.g,
				ai.WithModelName("ollama/"+m.cfg.ReAct.Name), ai.WithMessages(step.messages...),
				ai.WithTools(step.toolRefs...), ai.WithReturnToolRequests(true),
				ai.WithConfig(&gollama.GenerateContentConfig{Think: gollama.ThinkEnabled(false), Temperature: &temperature}),
			)
		}
		if callErr != nil {
			return nil, fmt.Errorf("models: ReAct step with %s: %w", m.cfg.ReAct.Name, callErr)
		}
		if resp == nil {
			return nil, nil
		}
		return resp.Usage, nil
	})
	if err != nil {
		return ToolModelResponse{}, err
	}
	if resp == nil {
		return ToolModelResponse{}, fmt.Errorf("models: ReAct step with %s returned no response", m.cfg.ReAct.Name)
	}
	return m.normalizeToolResponse(resp, step)
}

func (m *Models) normalizeToolResponse(resp *ai.ModelResponse, step toolStep) (ToolModelResponse, error) {
	parts := resp.ToolRequests()
	if len(parts) == 0 {
		return ToolModelResponse{Text: resp.Text()}, nil
	}
	result := ToolModelResponse{Text: resp.Text(), Requests: make([]ToolCall, 0, len(parts))}
	seenCallIDs := make(map[string]struct{}, len(parts))
	for i, part := range parts {
		var call ToolCall
		var err error
		if step.noTools {
			// Nothing was offered: a request is not checked against the tools, the caller decides what it means.
			call, err = unvalidatedToolRequest(part, step.toolByName, step.round, i)
		} else {
			call, err = m.validateToolRequest(part, step.toolByName, step.round, i)
		}
		if err != nil {
			return ToolModelResponse{}, err
		}
		if _, exists := seenCallIDs[call.CallID]; exists {
			return ToolModelResponse{}, fmt.Errorf("models: Genkit returned duplicate call id %q", call.CallID)
		}
		seenCallIDs[call.CallID] = struct{}{}
		result.Requests = append(result.Requests, call)
	}
	return result, nil
}

// unvalidatedToolRequest returns a request of the model as it is, with the id of the tool when the name is known.
func unvalidatedToolRequest(part *ai.Part, toolByName map[string]ToolSpec, round, partIndex int) (ToolCall, error) {
	if part == nil || part.ToolRequest == nil {
		return ToolCall{}, errors.New("models: Genkit returned an empty tool request")
	}
	request := part.ToolRequest
	input, err := json.Marshal(request.Input)
	if err != nil {
		return ToolCall{}, fmt.Errorf("models: encode input for tool %q: %w", request.Name, err)
	}
	return ToolCall{CallID: callIDOf(request, round, partIndex), ToolID: toolByName[request.Name].ID, Name: request.Name, Input: input}, nil
}

// callIDOf is the id the provider gave the call. Ollama omits provider call ids, so the id is relative to
// the round and the position: it is stable when a model step is reconstructed, and durable operation
// identity remains owned by the engine.
func callIDOf(request *ai.ToolRequest, round, partIndex int) string {
	if request.Ref != "" {
		return request.Ref
	}
	return fmt.Sprintf("tool-call-%d-%d", round, partIndex)
}

func decodeToolSchema(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, errors.New("input schema is required")
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, fmt.Errorf("decode JSON: %w", err)
	}
	if schema == nil {
		return nil, errors.New("input schema must be an object")
	}
	return schema, nil
}

func buildToolMessages(req ToolModelRequest, toolByName map[string]ToolSpec) ([]*ai.Message, error) {
	messages := []*ai.Message{{Role: ai.RoleSystem, Content: []*ai.Part{ai.NewTextPart(req.System)}}}
	for i, turn := range req.Messages {
		role := ai.Role(turn.Role)
		if role != ai.RoleUser && role != ai.RoleModel {
			return nil, fmt.Errorf("models: message %d has an unknown role", i)
		}
		messages = append(messages, &ai.Message{Role: role, Content: []*ai.Part{ai.NewTextPart(turn.Text)}})
	}
	messages = append(messages, &ai.Message{Role: ai.RoleUser, Content: []*ai.Part{ai.NewTextPart(req.Prompt)}})
	for i, exchange := range req.History {
		if len(exchange.Requests) == 0 || len(exchange.Requests) != len(exchange.Results) {
			return nil, fmt.Errorf("models: tool history exchange %d has unmatched requests and results", i)
		}
		results := make(map[string]ToolResult, len(exchange.Results))
		for _, result := range exchange.Results {
			// A refused result needs no tool: the call was never sent, and the model may have named anything.
			if result.CallID == "" || (!result.Refused && (result.ToolID == "" || result.Name == "")) || !json.Valid(result.Output) {
				return nil, fmt.Errorf("models: tool history exchange %d has an invalid result", i)
			}
			if _, exists := results[result.CallID]; exists {
				return nil, fmt.Errorf("models: tool history exchange %d repeats result %q", i, result.CallID)
			}
			results[result.CallID] = result
		}
		parts := make([]*ai.Part, 0, len(exchange.Requests))
		for _, call := range exchange.Requests {
			if call.Refused {
				// Shown as asked: the name is not checked and the input is replayed only as far as it is an object.
				result, matched := results[call.CallID]
				if !matched || call.CallID == "" || !result.Refused || result.Name != call.Name {
					return nil, fmt.Errorf("models: tool history exchange %d contains an unmatched result", i)
				}
				input := map[string]any{}
				if err := json.Unmarshal(call.Input, &input); err != nil || input == nil {
					input = map[string]any{}
				}
				parts = append(parts, ai.NewToolRequestPart(&ai.ToolRequest{Name: call.Name, Ref: call.CallID, Input: input}))
				delete(results, call.CallID)
				continue
			}
			spec, ok := toolByName[call.Name]
			result, matched := results[call.CallID]
			if !ok || !matched || call.CallID == "" || call.ToolID != spec.ID || result.ToolID != call.ToolID || result.Name != call.Name {
				return nil, fmt.Errorf("models: tool history exchange %d contains an unmatched result", i)
			}
			schema, err := decodeToolSchema(spec.InputSchema)
			if err != nil {
				return nil, fmt.Errorf("models: tool history exchange %d has an invalid schema", i)
			}
			input := map[string]any{}
			if err := json.Unmarshal(call.Input, &input); err != nil || len(inputschema.Validate(schema, call.Input)) != 0 {
				return nil, fmt.Errorf("models: tool history exchange %d contains invalid input", i)
			}
			parts = append(parts, ai.NewToolRequestPart(&ai.ToolRequest{Name: call.Name, Ref: call.CallID, Input: input}))
			delete(results, call.CallID)
		}
		if len(results) != 0 {
			return nil, fmt.Errorf("models: tool history exchange %d contains an extra result", i)
		}
		messages = append(messages, &ai.Message{Role: ai.RoleModel, Content: parts})
		for _, call := range exchange.Requests {
			result := findResult(exchange.Results, call.CallID)
			var output any
			if err := json.Unmarshal(result.Output, &output); err != nil {
				return nil, fmt.Errorf("models: decode recorded result %q: %w", call.CallID, err)
			}
			messages = append(messages, &ai.Message{Role: ai.RoleTool, Content: []*ai.Part{
				ai.NewToolResponsePart(&ai.ToolResponse{Name: call.Name, Ref: call.CallID, Output: output}),
			}})
		}
	}
	return messages, nil
}

func findResult(results []ToolResult, callID string) ToolResult {
	for _, result := range results {
		if result.CallID == callID {
			return result
		}
	}
	return ToolResult{}
}

func (m *Models) validateToolRequest(part *ai.Part, toolByName map[string]ToolSpec, round, partIndex int) (ToolCall, error) {
	if part == nil || part.ToolRequest == nil {
		return ToolCall{}, errors.New("models: Genkit returned an empty tool request")
	}
	request := part.ToolRequest
	spec, ok := toolByName[request.Name]
	if !ok {
		return ToolCall{}, fmt.Errorf("models: Genkit requested unregistered tool %q", request.Name)
	}
	input, err := json.Marshal(request.Input)
	if err != nil {
		return ToolCall{}, fmt.Errorf("models: encode input for tool %q: %w", request.Name, err)
	}
	schema, err := decodeToolSchema(spec.InputSchema)
	if err != nil {
		return ToolCall{}, fmt.Errorf("models: tool %q schema: %w", spec.Name, err)
	}
	if issues := inputschema.Validate(schema, input); len(issues) != 0 {
		return ToolCall{}, fmt.Errorf("models: Genkit returned invalid input for tool %q: %v", request.Name, issues)
	}
	return ToolCall{CallID: callIDOf(request, round, partIndex), ToolID: spec.ID, Name: spec.Name, Input: input}, nil
}
