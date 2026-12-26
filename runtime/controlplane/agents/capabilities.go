// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/internal/domain/capabilitycontract"
)

// CapabilityPin says which tool of the agent carries out a product capability (ADR 0058). The server and the tool are
// ones the spec pins. The mappings rename fields: the key is the field of the capability, the value that of the tool.
type CapabilityPin struct {
	Capability string `json:"capability"`
	ServerID   string `json:"serverId"`
	Tool       string `json:"tool"`
	// Access is what the owner declares the tool does: read or write.
	Access string            `json:"access"`
	Input  map[string]string `json:"input,omitempty"`
	Output map[string]string `json:"output,omitempty"`
}

// toolFacts is what the pinned version of a tool says about itself.
type toolFacts struct {
	versionID    string
	inputSchema  map[string]any
	outputSchema map[string]any // nil when the tool states none
	annotations  map[string]any
}

// readOnly says whether the server states that the tool only reads; a hint that is missing means it writes.
func (f toolFacts) readOnly() bool {
	hint, _ := f.annotations["readOnlyHint"].(bool)
	return hint
}

// normalCapabilities returns the entries as they are stored: sorted by capability, server ids in lower case, an empty
// mapping left out and none at all as nil.
func normalCapabilities(in []CapabilityPin) []CapabilityPin {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	for i := range out {
		out[i].ServerID = strings.ToLower(out[i].ServerID)
		if len(out[i].Input) == 0 {
			out[i].Input = nil
		}
		if len(out[i].Output) == 0 {
			out[i].Output = nil
		}
	}
	slices.SortStableFunc(out, func(a, b CapabilityPin) int { return strings.Compare(a.Capability, b.Capability) })
	return out
}

// checkCapabilities checks what the spec alone decides: the strategy, and that every entry names a known capability once
// and a tool that the spec pins.
func checkCapabilities(s Spec) error {
	if len(s.Capabilities) == 0 {
		return nil
	}
	if s.Strategy != "goal_task" {
		return core.Errorf(core.ErrInvalid, "capabilities are for agents of the goal_task strategy only: set the strategy, not the state_machine execution type")
	}
	seen := map[string]bool{}
	for _, c := range s.Capabilities {
		if _, ok := capabilitycontract.Lookup(c.Capability); !ok {
			return core.Errorf(core.ErrInvalid, "unknown capability %q", c.Capability)
		}
		if seen[c.Capability] {
			return core.Errorf(core.ErrInvalid, "the capability %q is named twice", c.Capability)
		}
		seen[c.Capability] = true
		if c.Access != string(capabilitycontract.Read) && c.Access != string(capabilitycontract.Write) {
			return core.Errorf(core.ErrInvalid, "the capability %q: access is read or write, not %q", c.Capability, c.Access)
		}
		if !slices.ContainsFunc(s.Servers, func(p ServerPin) bool {
			return strings.EqualFold(p.ServerID, c.ServerID) && slices.Contains(p.Tools, c.Tool)
		}) {
			return core.Errorf(core.ErrInvalid, "the capability %q: the tool %q of the MCP server %q is not pinned: name it in mcp_servers", c.Capability, c.Tool, c.ServerID)
		}
	}
	return nil
}

// checkCapability checks one entry against its contract and the pinned version of its tool.
func checkCapability(c CapabilityPin, tool toolFacts) error {
	contract, ok := capabilitycontract.Lookup(c.Capability)
	if !ok {
		return core.Errorf(core.ErrInvalid, "unknown capability %q", c.Capability)
	}
	bad := func(format string, args ...any) error {
		return core.Errorf(core.ErrInvalid, "the capability %q: "+format, append([]any{c.Capability}, args...)...)
	}
	if contract.Kind == capabilitycontract.Read {
		if c.Access != string(capabilitycontract.Read) {
			return bad("it reads, so the access of its tool is declared read, not %q", c.Access)
		}
		if !tool.readOnly() {
			return bad("it reads, but the server of the tool %q does not say readOnlyHint, so the tool counts as one that writes", c.Tool)
		}
	}
	for _, f := range contract.Inputs {
		if f.Required && c.Input[f.Name] == "" {
			return bad("the input %q is required and has no tool field", f.Name)
		}
	}
	properties, _ := tool.inputSchema["properties"].(map[string]any)
	mapped := map[string]bool{}
	for _, ours := range slices.Sorted(maps.Keys(c.Input)) {
		theirs := c.Input[ours]
		if !contract.HasInput(ours) {
			return bad("it has no input %q", ours)
		}
		if _, ok := properties[theirs]; !ok {
			return bad("the tool %q has no input field %q", c.Tool, theirs)
		}
		mapped[theirs] = true
	}
	required, _ := tool.inputSchema["required"].([]any)
	for _, v := range required {
		if name, _ := v.(string); name != "" && !mapped[name] {
			return bad("the tool %q requires the input field %q, which no input is mapped to", c.Tool, name)
		}
	}
	for _, ours := range slices.Sorted(maps.Keys(c.Output)) {
		theirs := c.Output[ours]
		if !contract.HasOutput(ours) {
			return bad("it has no output %q", ours)
		}
		if tool.outputSchema != nil && !hasField(tool.outputSchema, theirs) {
			return bad("the tool %q has no output field %q", c.Tool, theirs)
		}
	}
	return nil
}

// hasField follows a dotted path through the properties of a schema; a list is passed through to its elements.
func hasField(schema map[string]any, path string) bool {
	for name := range strings.SplitSeq(path, ".") {
		for items, ok := schema["items"].(map[string]any); ok; items, ok = schema["items"].(map[string]any) {
			schema = items
		}
		properties, _ := schema["properties"].(map[string]any)
		next, ok := properties[name]
		if !ok {
			return false
		}
		schema, _ = next.(map[string]any)
	}
	return true
}

// resolveCapabilities checks every entry against the tool version that the pins hold, and returns what a release freezes.
func resolveCapabilities(ctx context.Context, tx pgx.Tx, capabilities []CapabilityPin, pins []ServerPin) ([]releases.CapabilityRef, error) {
	var out []releases.CapabilityRef
	for _, c := range capabilities {
		at := slices.IndexFunc(pins, func(p ServerPin) bool { return strings.EqualFold(p.ServerID, c.ServerID) })
		if at < 0 {
			return nil, core.Errorf(core.ErrInvalid, "the capability %q: the MCP server %q is not pinned", c.Capability, c.ServerID)
		}
		tool, err := readToolFacts(ctx, tx, pins[at].ServerVersionID, c.Tool)
		if err != nil {
			return nil, err
		}
		if err := checkCapability(c, tool); err != nil {
			return nil, err
		}
		contract, _ := capabilitycontract.Lookup(c.Capability)
		out = append(out, releases.CapabilityRef{
			Capability: c.Capability, ContractVersion: contract.Version, ServerID: pins[at].ServerID, Tool: c.Tool,
			ToolVersionID: tool.versionID, Access: c.Access, ReadOnlyHint: tool.readOnly(), Input: c.Input, Output: c.Output,
		})
	}
	return out, nil
}

// readToolFacts reads the version of a tool that the catalog of a server version holds.
func readToolFacts(ctx context.Context, tx pgx.Tx, serverVersionID, name string) (toolFacts, error) {
	var f toolFacts
	var input, output, annotations []byte
	err := tx.QueryRow(ctx, `SELECT tv.id::text, tv.input_schema, tv.output_schema, tv.annotations FROM mcp_server_version_tools c
		JOIN mcp_tools t ON t.id = c.tool_id AND t.account_id = c.account_id
		JOIN mcp_tool_versions tv ON tv.id = c.tool_version_id AND tv.account_id = c.account_id
		WHERE c.server_version_id = $1 AND t.name = $2`, serverVersionID, name).Scan(&f.versionID, &input, &output, &annotations)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, core.Errorf(core.ErrInvalid, "the tool %q is not in the catalog of the pinned server version", name)
	}
	if err != nil {
		return f, fmt.Errorf("read a tool version: %w", err)
	}
	for _, d := range []struct {
		raw  []byte
		into *map[string]any
	}{{input, &f.inputSchema}, {output, &f.outputSchema}, {annotations, &f.annotations}} {
		if d.raw == nil {
			continue
		}
		if err := json.Unmarshal(d.raw, d.into); err != nil {
			return f, fmt.Errorf("decode a tool version: %w", err)
		}
	}
	return f, nil
}
