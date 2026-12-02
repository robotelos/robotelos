// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package scopes is the registry of what a token of the control plane may call (ADR-MA-009). A scope has the form
// resource:action and opens exactly the Control API methods listed here; nothing is open by default, so a new method is closed
// to every token until someone adds it to a scope on purpose. The same registry serves the API token a person or a tool gets
// for the Control API and the delegation the engine signs to act for a person; delegation may use only the scopes marked
// delegable. Methods that move credentials, run tools, deploy or undo a deployment, promote, roll out, manage fleets or manage
// the account's people are in no scope: they stay with the identity provider's token and the database lookup, where a person
// is asked. A test checks that every method named exists in the generated services and that none of those is named.
package scopes

import (
	"slices"
	"sort"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// Scope is one entry of the registry.
type Scope struct {
	Name    string
	Methods []string
	// Delegable scopes may be signed by the engine to act for a person. Keep this to what the engine's capabilities need: creating an agent draft, and the read scopes of the platform capabilities. Nothing that deletes, deploys or moves credentials.
	Delegable bool
}

func def(name string, delegable bool, methods ...string) Scope {
	return Scope{Name: name, Methods: methods, Delegable: delegable}
}

var registry = []Scope{
	def("agents:read", true,
		controlplanev1.Agents_GetAgent_FullMethodName, controlplanev1.Agents_GetAgentDraft_FullMethodName,
		controlplanev1.Agents_GetAgentRelease_FullMethodName, controlplanev1.Agents_ListAgents_FullMethodName,
		controlplanev1.Agents_ListAgentReleases_FullMethodName),
	def("agents:draft:read", true, controlplanev1.Agents_GetAgentDraft_FullMethodName),
	def("agents:create", true, controlplanev1.Agents_CreateAgent_FullMethodName, controlplanev1.Agents_DuplicateAgent_FullMethodName),
	def("agents:update", false, controlplanev1.Agents_UpdateAgent_FullMethodName, controlplanev1.Agents_UpdateAgentDraft_FullMethodName),
	def("agents:publish", true, controlplanev1.Agents_CreateAgentRelease_FullMethodName),
	def("agents:delete", false, controlplanev1.Agents_DeleteAgent_FullMethodName),
	// Narrow scopes for what the engine may change for a person after the person said yes: the metadata of an agent, and archiving and
	// restoring a model or an MCP server. Each opens the operation and its inverse and nothing else.
	def("agents:metadata:write", true, controlplanev1.Agents_UpdateAgent_FullMethodName),
	def("models:archive", true, controlplanev1.Models_ArchiveModel_FullMethodName, controlplanev1.Models_UnarchiveModel_FullMethodName),
	def("mcpservers:archive", true, controlplanev1.McpServers_ArchiveMcpServer_FullMethodName, controlplanev1.McpServers_UnarchiveMcpServer_FullMethodName),

	def("models:read", true, controlplanev1.Models_GetModel_FullMethodName, controlplanev1.Models_ListModels_FullMethodName),
	def("models:write", false, controlplanev1.Models_CreateModel_FullMethodName, controlplanev1.Models_UpdateModel_FullMethodName,
		controlplanev1.Models_ArchiveModel_FullMethodName, controlplanev1.Models_UnarchiveModel_FullMethodName),
	def("models:delete", false, controlplanev1.Models_DeleteModel_FullMethodName),

	def("prompts:read", true, controlplanev1.Prompts_GetPrompt_FullMethodName, controlplanev1.Prompts_ListPrompts_FullMethodName,
		controlplanev1.Prompts_ListPromptVersions_FullMethodName),
	def("prompts:write", false, controlplanev1.Prompts_CreatePrompt_FullMethodName, controlplanev1.Prompts_UpdatePrompt_FullMethodName,
		controlplanev1.Prompts_DuplicatePrompt_FullMethodName),
	def("prompts:delete", false, controlplanev1.Prompts_DeletePrompt_FullMethodName),

	def("skills:read", true, controlplanev1.Skills_GetSkill_FullMethodName, controlplanev1.Skills_ListSkills_FullMethodName,
		controlplanev1.Skills_ListSkillVersions_FullMethodName),
	def("skills:write", false, controlplanev1.Skills_CreateSkill_FullMethodName, controlplanev1.Skills_UpdateSkill_FullMethodName,
		controlplanev1.Skills_DuplicateSkill_FullMethodName),
	def("skills:delete", false, controlplanev1.Skills_DeleteSkill_FullMethodName),

	def("mcpservers:read", true, controlplanev1.McpServers_GetMcpServer_FullMethodName, controlplanev1.McpServers_ListMcpServers_FullMethodName,
		controlplanev1.McpServers_GetMcpTool_FullMethodName, controlplanev1.McpServers_ListMcpTools_FullMethodName,
		controlplanev1.McpServers_GetMcpBinding_FullMethodName, controlplanev1.McpServers_ListMcpBindings_FullMethodName),
	def("mcpservers:write", false, controlplanev1.McpServers_CreateMcpServer_FullMethodName, controlplanev1.McpServers_UpdateMcpServer_FullMethodName,
		controlplanev1.McpServers_ArchiveMcpServer_FullMethodName, controlplanev1.McpServers_UnarchiveMcpServer_FullMethodName,
		controlplanev1.McpServers_SyncMcpServerTools_FullMethodName, controlplanev1.McpServers_CheckMcpServerHealth_FullMethodName,
		controlplanev1.McpServers_CreateMcpBinding_FullMethodName, controlplanev1.McpServers_UpdateMcpBinding_FullMethodName),
	def("mcpservers:delete", false, controlplanev1.McpServers_DeleteMcpServer_FullMethodName, controlplanev1.McpServers_DeleteMcpBinding_FullMethodName),

	def("deployments:read", true, controlplanev1.Deployments_GetDeploymentStatus_FullMethodName,
		controlplanev1.Deployments_ListDeployments_FullMethodName, controlplanev1.Deployments_ListEnvironments_FullMethodName),
	def("audit:read", false, controlplanev1.Audit_ListAuditEvents_FullMethodName),
	def("permissions:read", false, controlplanev1.Permissions_ListPermissions_FullMethodName),
}

func find(name string) (Scope, bool) {
	for _, s := range registry {
		if s.Name == name {
			return s, true
		}
	}
	return Scope{}, false
}

// All returns a copy of the registry, in a stable order.
func All() []Scope {
	out := make([]Scope, len(registry))
	for i, s := range registry {
		out[i] = Scope{Name: s.Name, Methods: slices.Clone(s.Methods), Delegable: s.Delegable}
	}
	return out
}

// Names lists the registered scope names, sorted.
func Names() []string {
	out := make([]string, 0, len(registry))
	for _, s := range registry {
		out = append(out, s.Name)
	}
	sort.Strings(out)
	return out
}

// Known reports whether a scope is registered. There is no wildcard.
func Known(name string) bool { _, ok := find(name); return ok }

// Delegable reports whether the engine may sign the scope to act for a person.
func Delegable(name string) bool {
	s, ok := find(name)
	return ok && s.Delegable
}

// Methods returns a copy of the methods a scope opens, nil for an unknown scope.
func Methods(name string) []string {
	s, ok := find(name)
	if !ok {
		return nil
	}
	return slices.Clone(s.Methods)
}

// Opens reports whether any of the scopes is registered for the method. Nothing is open by default.
func Opens(granted []string, method string) bool {
	for _, name := range granted {
		if s, ok := find(name); ok && slices.Contains(s.Methods, method) {
			return true
		}
	}
	return false
}

// ForMethod returns the narrowest scope that opens the method (the one that opens the fewest methods), and false when no
// scope names it. A client uses it to ask for exactly the scope a call needs.
func ForMethod(method string) (string, bool) {
	best, size := "", 0
	for _, s := range registry {
		if !slices.Contains(s.Methods, method) {
			continue
		}
		if best == "" || len(s.Methods) < size {
			best, size = s.Name, len(s.Methods)
		}
	}
	return best, best != ""
}
