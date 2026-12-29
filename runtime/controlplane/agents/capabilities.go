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
	if err := contract.CheckMapping(c.Input, c.Output); err != nil {
		return bad("%s", err.Error())
	}
	properties, _ := tool.inputSchema["properties"].(map[string]any)
	mapped := map[string]bool{}
	for _, ours := range slices.Sorted(maps.Keys(c.Input)) {
		theirs := c.Input[ours]
		field, ok := properties[theirs].(map[string]any)
		if !ok {
			return bad("the tool %q has no input field %q", c.Tool, theirs)
		}
		// The call sends an instant in RFC3339, so the field is a string that takes more than a calendar date.
		if kind, _ := field["type"].(string); kind != "string" {
			return bad("the input field %q of the tool %q must be a string", theirs, c.Tool)
		}
		if format, _ := field["format"].(string); format == "date" {
			return bad("the input field %q of the tool %q has the format \"date\", but the call sends a date and time", theirs, c.Tool)
		}
		mapped[theirs] = true
	}
	required, _ := tool.inputSchema["required"].([]any)
	for _, v := range required {
		if name, _ := v.(string); name != "" && !mapped[name] {
			return bad("the tool %q requires the input field %q, which no input is mapped to", c.Tool, name)
		}
	}
	if tool.outputSchema == nil {
		return nil
	}
	for _, ours := range slices.Sorted(maps.Keys(c.Output)) {
		if strings.Contains(ours, ".") {
			continue
		}
		theirs := c.Output[ours]
		field, ok := fieldSchema(tool.outputSchema, theirs)
		if !ok {
			return bad("the tool %q has no output field %q", c.Tool, theirs)
		}
		var children []string
		for _, other := range slices.Sorted(maps.Keys(c.Output)) {
			if strings.HasPrefix(other, ours+".") {
				children = append(children, other)
			}
		}
		if len(children) == 0 {
			continue
		}
		// The output has a field for each element, so it is a list; the fields of the elements are relative to its items.
		if kind, _ := field["type"].(string); kind != "" && kind != "array" {
			return bad("the output %q is a list, but the field %q of the tool %q is not one", ours, theirs, c.Tool)
		}
		items, _ := field["items"].(map[string]any)
		for _, child := range children {
			if _, ok := fieldSchema(items, strings.TrimPrefix(c.Output[child], theirs+".")); !ok {
				return bad("the tool %q has no output field %q", c.Tool, c.Output[child])
			}
		}
	}
	return nil
}

// fieldSchema follows a dotted path through the properties of the objects of a schema and returns the schema of the field. A
// list on the way is not passed: the path of a list ends at it, and the fields of its elements are a path of their own.
func fieldSchema(schema map[string]any, path string) (map[string]any, bool) {
	if schema == nil {
		return nil, false
	}
	for name := range strings.SplitSeq(path, ".") {
		if kind, _ := schema["type"].(string); kind == "array" || schema["items"] != nil {
			return nil, false
		}
		properties, _ := schema["properties"].(map[string]any)
		next, ok := properties[name].(map[string]any)
		if !ok {
			return nil, false
		}
		schema = next
	}
	return schema, true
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
