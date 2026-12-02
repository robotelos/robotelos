// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcptools is ReAct's tool provider: it runs a pinned MCP tool through the shared runner of package
// mcpconn. It is registered under steps.ToolKindMCP and is not a capability of the catalog.
package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/mcpconn"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/steps"
)

// Provider runs the tool calls of ReAct. One Provider serves one engine environment.
//
// Until the error mapping of a later task, every failure of a call is an unknown outcome: Invoke never returns an
// error that matches engine.ErrRefused, also when the server refused the tool. A call that is refused here, before
// anything is sent, returns a plain error whose text carries no part of the input.
type Provider struct {
	runner      *mcpconn.Runner
	environment string
	providers   obs.Providers
}

var _ engine.Provider = (*Provider)(nil)

// NewProvider constructs a Provider. The zero value of providers selects the process-wide ones.
func NewProvider(runner *mcpconn.Runner, environment string, providers obs.Providers) (*Provider, error) {
	if runner == nil {
		return nil, errors.New("mcptools: a runner is required")
	}
	if environment == "" {
		return nil, errors.New("mcptools: an environment is required")
	}
	return &Provider{runner: runner, environment: environment, providers: providers}, nil
}

type output struct {
	IsError bool   `json:"is_error,omitempty"`
	Text    string `json:"text"`
}

// Invoke calls the tool named by the input. The output is {"text":...}, or {"is_error":true,"text":...} when the
// tool answered with an error: that is a result and not an error of the call. The structured content of a result is
// dropped for now. Missing or null arguments are sent as an empty object.
func (p *Provider) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	if c.AccountID == "" {
		return nil, errors.New("mcptools: the call has no account")
	}
	in, err := steps.DecodeToolInput(c.Input)
	if err != nil {
		// The error of encoding/json may quote a field or a value of the input, so it is not passed on.
		return nil, errors.New("mcptools: the input of the call is not a tool input")
	}
	switch {
	case in.Tool.Kind != steps.ToolKindMCP:
		return nil, errors.New("mcptools: the tool is not of kind mcp")
	case in.Tool.Name == "":
		return nil, errors.New("mcptools: the tool has no name")
	case in.Tool.ServerID == "":
		return nil, errors.New("mcptools: the tool has no server")
	case in.AgentID == "":
		return nil, errors.New("mcptools: the call has no agent")
	case in.ReleaseDigest == "":
		return nil, errors.New("mcptools: the call has no release")
	}
	arguments, err := decodeArguments(in.Arguments)
	if err != nil {
		return nil, err
	}
	key := mcpconn.Key{AccountID: c.AccountID, AgentID: in.AgentID, Environment: p.environment, ReleaseDigest: in.ReleaseDigest, ServerID: in.Tool.ServerID}

	ctx, span := startSpan(ctx, p.providers, in.Tool.Kind, in.Tool.Name)
	result, err := p.runner.CallTool(ctx, key, in.Tool.Name, arguments)
	if err != nil {
		span.end(outcomeUnknown)
		return nil, fmt.Errorf("mcptools: the call of a tool failed: %w", err)
	}
	body, err := json.Marshal(output{IsError: result.IsError, Text: result.Text})
	if err != nil {
		span.end(outcomeUnknown)
		return nil, fmt.Errorf("mcptools: encode the output: %w", err)
	}
	if result.IsError {
		span.end(outcomeErrorResult)
	} else {
		span.end(outcomeOK)
	}
	return body, nil
}

// Lookup reports that there is no evidence of an earlier attempt.
func (p *Provider) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// decodeArguments reads the arguments as a JSON object. Numbers stay exact (json.Number), so a large integer
// reaches the server as it was written. The errors carry none of the input.
func decodeArguments(raw json.RawMessage) (map[string]any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return map[string]any{}, nil
	}
	if raw[0] != '{' {
		return nil, errors.New("mcptools: the arguments are not a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var arguments map[string]any
	if err := dec.Decode(&arguments); err != nil {
		return nil, errors.New("mcptools: the arguments are not a JSON object")
	}
	if dec.More() {
		return nil, errors.New("mcptools: the arguments are not a JSON object")
	}
	return arguments, nil
}
