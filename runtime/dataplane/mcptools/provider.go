// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcptools is ReAct's tool provider: it runs a pinned MCP tool through the shared runner of package
// mcpconn. It is registered under steps.ToolKindMCP and is not a capability of the catalog.
package mcptools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Provider runs the tool calls of ReAct. One Provider serves one engine environment.
//
// A failure before tools/call was sent (an unreadable input, no connection, a session that could not be opened)
// matches engine.ErrNotSent, and its text carries no part of the input. Every failure after tools/call was sent,
// including the tool's timeout, is an unknown outcome: Invoke never returns an error that matches
// engine.ErrRefused, also when the server refused the tool.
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

// Invoke calls the tool named by the input. The output is {"text":...}, or {"is_error":true,"text":...} when the
// tool answered with an error: that is a result and not an error of the call. The structured content of a result is
// dropped for now. Missing or null arguments are sent as an empty object.
func (p *Provider) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	if c.AccountID == "" {
		return nil, notSent("the call has no account")
	}
	in, err := steps.DecodeToolInput(c.Input)
	if err != nil {
		// The error of encoding/json may quote a field or a value of the input, so it is not passed on.
		return nil, notSent("the input of the call is not a tool input")
	}
	switch {
	case in.Tool.Kind != steps.ToolKindMCP:
		return nil, notSent("the tool is not of kind mcp")
	case in.Tool.Name == "":
		return nil, notSent("the tool has no name")
	case in.Tool.ServerID == "":
		return nil, notSent("the tool has no server")
	case in.AgentID == "":
		return nil, notSent("the call has no agent")
	case in.ReleaseDigest == "":
		return nil, notSent("the call has no release")
	case in.EffectiveRevision == "":
		// Written by react from the conversation's pin; a call without it may reach no server (ADR 0049).
		return nil, notSent("the call has no effective revision")
	}
	arguments, err := decodeArguments(in.Arguments)
	if err != nil {
		return nil, err
	}
	key := mcpconn.Key{AccountID: c.AccountID, AgentID: in.AgentID, Environment: p.environment, ReleaseDigest: in.ReleaseDigest, ServerID: in.Tool.ServerID, EffectiveRevision: in.EffectiveRevision}

	// The tool's timeout bounds the whole call. A deadline before tools/call is not sent; one after it is unknown.
	if in.TimeoutMS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(in.TimeoutMS)*time.Millisecond)
		defer cancel()
	}
	ctx, span := startSpan(ctx, p.providers, in.Tool.Kind, in.Tool.Name)
	result, err := p.runner.CallTool(ctx, key, in.Tool.Name, arguments, wireKey(c.AccountID, c.IdempotencyKey))
	if err != nil {
		span.end(outcomeUnknown)
		if errors.Is(err, mcpconn.ErrNotSent) {
			// Decided by position in mcpconn and mcpclient: tools/call was never sent.
			return nil, fmt.Errorf("mcptools: the call of a tool failed: %w: %w", engine.ErrNotSent, err)
		}
		return nil, fmt.Errorf("mcptools: the call of a tool failed: %w", err)
	}
	body, err := json.Marshal(steps.ToolOutput{IsError: result.IsError, Text: result.Text})
	if err != nil {
		span.end(outcomeUnknown)
		return nil, fmt.Errorf("mcptools: encode the output: %w", err)
	}
	if len(body) > MaxResultBytes {
		// The tool ran: the call succeeded. Its result is not kept, not even in part.
		span.end(outcomeOK)
		marker, err := json.Marshal(steps.ToolOutput{IsError: true, Text: resultTooLarge, Capped: true})
		if err != nil {
			return nil, fmt.Errorf("mcptools: encode the marker of a capped result: %w", err)
		}
		return marker, nil
	}
	if result.IsError {
		span.end(outcomeErrorResult)
	} else {
		span.end(outcomeOK)
	}
	return body, nil
}

// MaxResultBytes is the largest encoded output of a call that is stored and given to the model. A larger one is
// replaced by the fixed text resultTooLarge, with Capped set.
const MaxResultBytes = 64 << 10

const resultTooLarge = "the result of the tool was too large to keep; it was not stored"

// notSent is an error of a call refused before anything was sent. Its text carries no part of the input.
func notSent(text string) error {
	return fmt.Errorf("mcptools: %s: %w", text, engine.ErrNotSent)
}

// wireKeyVersion tags the framing of wireKey. Changing the framing needs a new tag, because a server that stored
// a key recognises a repeated call only if every deploy derives the same value.
const wireKeyVersion = "v1"

// wireKey is the idempotency key the server sees: the lowercase hex SHA-256 of three parts, the version tag, the
// account and the engine's idempotency key, each written as an 8-byte big-endian length followed by its bytes. The
// length prefix keeps ("a","bc") and ("ab","c") apart; the account keeps two accounts apart on a shared server; the
// hash keeps the run and operation identifiers of the engine key off the wire. Every attempt of one operation has
// the same engine key and so the same wire key. An empty engine key gives an empty wire key: nothing is sent.
func wireKey(accountID, idempotencyKey string) string {
	if idempotencyKey == "" {
		return ""
	}
	h := sha256.New()
	var n [8]byte
	for _, part := range []string{wireKeyVersion, accountID, idempotencyKey} {
		binary.BigEndian.PutUint64(n[:], uint64(len(part)))
		h.Write(n[:])
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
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
		return nil, notSent("the arguments are not a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var arguments map[string]any
	if err := dec.Decode(&arguments); err != nil {
		return nil, notSent("the arguments are not a JSON object")
	}
	if dec.More() {
		return nil, notSent("the arguments are not a JSON object")
	}
	return arguments, nil
}
