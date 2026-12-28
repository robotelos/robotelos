// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"math"
	"strings"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// defaultSkillScope is the scope a new skill gets when the file names none.
const defaultSkillScope = "team"

// skillTool names one MCP tool a skill may use, by the name of its server and its own name, so that the file reads the
// same in every account.
type skillTool struct {
	Server string `yaml:"server"`
	Tool   string `yaml:"tool"`
}

func (t skillTool) String() string { return fmt.Sprintf("{server: %s, tool: %s}", t.Server, t.Tool) }

// ---- Skill ---------------------------------------------------------------------------------------------

func buildApplySkill(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string     `yaml:"apiVersion"`
		Kind       string     `yaml:"kind"`
		Metadata   promptMeta `yaml:"metadata"` // a skill has the same metadata as a prompt: name, scope, generation
		Status     any        `yaml:"status"`   // written by get, ignored by apply
		Spec       struct {
			Description  string         `yaml:"description"`
			Instructions string         `yaml:"instructions"`
			Modality     string         `yaml:"modality"`
			Channels     []string       `yaml:"channels"`
			Examples     []string       `yaml:"examples"`
			Features     map[string]any `yaml:"features"`
			Tools        []skillTool    `yaml:"tools"`
		} `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	meta, s := doc.Metadata, doc.Spec
	if meta.Name == "" {
		return nil, fmt.Errorf("%s: metadata.name is required", label)
	}
	if meta.Scope != "" && meta.Scope != "team" && meta.Scope != "personal" {
		return nil, fmt.Errorf("%s: metadata.scope must be team or personal, got %q", label, meta.Scope)
	}
	if g := meta.Generation; g != nil && (*g < 1 || *g > math.MaxInt32) {
		return nil, fmt.Errorf("%s: metadata.generation must be a skill version between 1 and %d, got %d", label, math.MaxInt32, *g)
	}
	if strings.TrimSpace(s.Instructions) == "" {
		return nil, fmt.Errorf("%s: spec.instructions is required", label)
	}
	seen := map[skillTool]bool{}
	for i, t := range s.Tools {
		if t.Server == "" || t.Tool == "" {
			return nil, fmt.Errorf("%s: spec.tools[%d] needs both server and tool", label, i)
		}
		if seen[t] {
			return nil, fmt.Errorf("%s: spec.tools lists %s twice", label, t)
		}
		seen[t] = true
	}
	// The file states the whole skill: what it leaves out is sent empty, so the server clears it. The server gives an
	// omitted modality and omitted channels their defaults (text, web) itself.
	spec := &controlplanev1.SkillSpec{
		Name: meta.Name, Description: s.Description, Instructions: s.Instructions, Modality: s.Modality,
		Channels: s.Channels, Examples: s.Examples,
	}
	if s.Features != nil {
		features, err := structpb.NewStruct(s.Features)
		if err != nil {
			return nil, fmt.Errorf("%s: spec.features: %w", label, err)
		}
		spec.Features = features
	}
	tools := s.Tools
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		return applyStoredSkill(ctx, c, acct, meta, spec, tools)
	}, nil
}

func applyStoredSkill(ctx context.Context, c platformClients, acct string, meta promptMeta, spec *controlplanev1.SkillSpec, tools []skillTool) (applyResult, error) {
	stored, err := findSkill(ctx, c, acct, meta)
	if err != nil {
		return applyResult{}, err
	}
	if stored == nil {
		if meta.Generation != nil {
			return applyResult{}, fmt.Errorf("metadata.generation is %d, but no skill %q exists to be at that version; remove the generation to create it", *meta.Generation, meta.Name)
		}
		ids, err := resolveSkillTools(ctx, c, acct, tools, nil)
		if err != nil {
			return applyResult{}, err
		}
		spec.ToolIds = ids
		spec.Scope = meta.Scope
		if spec.Scope == "" {
			spec.Scope = defaultSkillScope
		}
		saved, err := c.Skills.CreateSkill(ctx, &controlplanev1.CreateSkillRequest{AccountId: acct, Spec: spec})
		if err != nil {
			return applyResult{}, fmt.Errorf("create skill %q: %w", meta.Name, err)
		}
		return applyResult{line: fmt.Sprintf("skill/%s created version %d", meta.Name, saved.GetVersion()), message: saved}, nil
	}

	// The version and updated_at are read once; the update is built on that version, and the server decides whether
	// anything changed.
	current, err := c.Skills.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: acct, SkillId: stored.GetId()})
	if err != nil {
		return applyResult{}, fmt.Errorf("read skill %q: %w", meta.Name, err)
	}
	version := current.GetVersion()
	if g := meta.Generation; g != nil && *g != int64(version) {
		return applyResult{}, fmt.Errorf("metadata.generation is %d, but the stored skill %q (%s) is at version %d; nothing was written", *g, meta.Name, current.GetScope(), version)
	}
	ids, err := resolveSkillTools(ctx, c, acct, tools, current.GetToolIds())
	if err != nil {
		return applyResult{}, err
	}
	spec.ToolIds = ids
	spec.Scope = current.GetScope() // a stored skill is never moved between scopes
	saved, err := c.Skills.UpdateSkill(ctx, &controlplanev1.UpdateSkillRequest{AccountId: acct, SkillId: current.GetId(), Spec: spec, ExpectedVersion: &version})
	if err != nil {
		return applyResult{}, skillConflict(err, meta.Name, version)
	}
	line := fmt.Sprintf("skill/%s unchanged version %d", meta.Name, saved.GetVersion())
	if saved.GetVersion() != version || !proto.Equal(saved.GetUpdatedAt(), current.GetUpdatedAt()) {
		line = fmt.Sprintf("skill/%s changed: was version %d (updated_at %s), now version %d", meta.Name, version, formatTime(current.GetUpdatedAt()), saved.GetVersion())
	}
	return applyResult{line: line, message: saved}, nil
}

// findSkill looks the skill up by its exact name, with the scope rules of findPrompt.
func findSkill(ctx context.Context, c platformClients, acct string, meta promptMeta) (*controlplanev1.Skill, error) {
	return findSkillHinted(ctx, c, acct, meta, "metadata.scope")
}

// findSkillHinted is findSkill, with the name of what the person sets to choose a scope (see findPromptHinted).
func findSkillHinted(ctx context.Context, c platformClients, acct string, meta promptMeta, scopeSetting string) (*controlplanev1.Skill, error) {
	return findSkillWithHint(ctx, c, acct, meta, "set "+scopeSetting+" to choose one")
}

// findSkillWithHint is findSkill with the whole hint of the message about a name that is in more than one scope.
func findSkillWithHint(ctx context.Context, c platformClients, acct string, meta promptMeta, hint string) (*controlplanev1.Skill, error) {
	rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Skill], error) {
		page, err := c.Skills.ListSkills(ctx, &controlplanev1.ListSkillsRequest{AccountId: acct, Query: meta.Name, Scope: meta.Scope, PageSize: 100, PageToken: token})
		return pageResult[*controlplanev1.Skill]{page.GetSkills(), page.GetNextPageToken(), page.GetTotalSize()}, err
	})
	if err != nil {
		return nil, fmt.Errorf("look up skill %q: %w", meta.Name, err)
	}
	var found []*controlplanev1.Skill
	for _, s := range rows {
		if s.GetName() == meta.Name && (meta.Scope == "" || s.GetScope() == meta.Scope) {
			found = append(found, s)
		}
	}
	switch len(found) {
	case 0:
		return nil, nil
	case 1:
		return found[0], nil
	}
	scopes := make([]string, len(found))
	for i, s := range found {
		scopes[i] = s.GetScope()
	}
	return nil, fmt.Errorf("a skill named %q exists in more than one scope (%s); %s", meta.Name, strings.Join(scopes, " and "), hint)
}

// resolveSkillTools turns the entries of the file into tool ids, in file order, before anything is written. An entry
// that names a tool the stored skill already allows keeps that id and is never refused: the server keeps a stored tool
// although its tool was removed or its server archived, and an unchanged apply must not start failing for that. Only
// the other entries are looked up, and those need a synced tool of a server that is not archived.
func resolveSkillTools(ctx context.Context, c platformClients, acct string, tools []skillTool, storedIDs []string) ([]string, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	known := map[skillTool]string{}
	for _, id := range storedIDs {
		t, err := c.McpServers.GetMcpTool(ctx, &controlplanev1.GetMcpToolRequest{AccountId: acct, ToolId: id})
		if err != nil {
			return nil, fmt.Errorf("read the allowed tool %s of the stored skill: %w", id, err)
		}
		known[skillTool{Server: t.GetServerName(), Tool: t.GetName()}] = id
	}
	var servers []*controlplanev1.McpServer
	serversRead := false
	toolsOf := map[string][]*controlplanev1.McpTool{}
	ids := make([]string, 0, len(tools))
	for i, want := range tools {
		if id, ok := known[want]; ok {
			ids = append(ids, id)
			continue
		}
		if !serversRead {
			var err error
			servers, err = allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.McpServer], error) {
				page, err := c.McpServers.ListMcpServers(ctx, &controlplanev1.ListMcpServersRequest{AccountId: acct, IncludeArchived: true, PageSize: 100, PageToken: token})
				return pageResult[*controlplanev1.McpServer]{page.GetServers(), page.GetNextPageToken(), page.GetTotalSize()}, err
			})
			if err != nil {
				return nil, fmt.Errorf("look up MCP servers: %w", err)
			}
			serversRead = true
		}
		var server *controlplanev1.McpServer
		for _, s := range servers {
			if s.GetName() == want.Server {
				server = s
				break
			}
		}
		if server == nil {
			return nil, fmt.Errorf("spec.tools[%d] %s: no MCP server named %q in this account; nothing was written (see \"robotelos mcp-server list\", and \"robotelos mcp-server sync-tools\" once it exists)", i, want, want.Server)
		}
		if server.GetArchivedAt() != nil {
			return nil, fmt.Errorf("spec.tools[%d] %s: MCP server %q is archived, so a tool cannot be added from it; nothing was written (unarchive the server and run \"robotelos mcp-server sync-tools\", or leave the entry out)", i, want, want.Server)
		}
		list, ok := toolsOf[server.GetId()]
		if !ok {
			var err error
			list, err = allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.McpTool], error) {
				page, err := c.McpServers.ListMcpTools(ctx, &controlplanev1.ListMcpToolsRequest{AccountId: acct, ServerId: server.GetId(), PageSize: 100, PageToken: token})
				return pageResult[*controlplanev1.McpTool]{page.GetTools(), page.GetNextPageToken(), page.GetTotalSize()}, err
			})
			if err != nil {
				return nil, fmt.Errorf("look up the tools of MCP server %q: %w", want.Server, err)
			}
			toolsOf[server.GetId()] = list
		}
		id := ""
		for _, t := range list {
			if t.GetName() == want.Tool && t.GetRemovedAt() == nil {
				id = t.GetId()
				break
			}
		}
		if id == "" {
			return nil, fmt.Errorf("spec.tools[%d] %s: MCP server %q offers no tool %q (never synced, or the server no longer offers it); nothing was written (run \"robotelos mcp-server sync-tools\")", i, want, want.Server, want.Tool)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// skillConflict names the stored version when the skill moved on between the read and the write.
func skillConflict(err error, name string, read int32) error {
	if status.Code(err) != codes.Aborted {
		return fmt.Errorf("update skill %q: %w", name, err)
	}
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetReason() == "VERSION_CONFLICT" {
			if current := info.GetMetadata()["current_version"]; current != "" {
				return fmt.Errorf("skill %q changed while it was applied (read version %d, stored version %s); nothing was written, apply again: %w", name, read, current, err)
			}
		}
	}
	return fmt.Errorf("update skill %q: %w", name, err)
}
