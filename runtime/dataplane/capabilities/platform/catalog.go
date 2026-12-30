// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package platform turns the read operations of the hosted MCP inventory (docs/architecture/robotelos-agent/MCP-CAPABILITY-INVENTORY.md) that have a
// Control API method into capabilities of the planner: the goal manager, the task planner and the behavior tree use them like any other
// capability of the catalog. Each capability is built from the method it calls, so that its input and its outputs cannot drift from the
// API; the account is the account of the run and is never an input of the model; the outputs are listed one by one and never the whole
// response, so that a configuration or a secret reference of the API does not reach the model.
//
// Only reads are here. A write needs an approval, an idempotent command and its own proof, and comes later.
package platform

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/robotelos/robotelos/api/robotelos/controlplane/v1" // registers the services this package reads the descriptors of
	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

const servicePackage = "robotelos.controlplane.v1."

// Operation is one read of the Control API as a capability.
type Operation struct {
	ID          string   // the id of the capability: platform.<thing>.<verb>
	Version     string   // the version of the capability; empty means "1". It moves when what a plan can name of it changes
	Service     string   // the Control API service, for example Models
	Method      string   // the method of the service, for example GetModel
	Scope       string   // the scope the engine signs for the call; it must be delegable and open the method
	Description string   // what it does, for the model
	Required    []string // the inputs the person has to give (JSON names); every other scalar of the request is optional
	Outputs     []string // the fields of the response that are returned, in JSON names; the first one is the outcome
	// Hosted is the key of the hosted MCP tool this operation stands for, or empty where the Go API has no tool of that name.
	Hosted string
	// Write says that the operation changes something. It is an ACTION that waits for the yes of the person and is not repeated blindly.
	Write bool
	// Type and About give the operation its place in the typed contracts the planner derives steps from (taskplanner.PortType): Type is the
	// kind of fact ("agent.version"), About the input that says which thing it is about ("agentId"). A read that Gives an output makes that fact
	// true for the thing; a write whose Fence input has the type needs that fact first, and the planner derives the read.
	Type  string
	About string
	Gives string // the output of a read that carries the fact
	// Fence is the input that carries the version the person saw (expectedVersion, expectedRevision). The Control API refuses a write
	// whose version is not the current one, so a change made in between is never overwritten.
	Fence string
}

func (o Operation) method() string { return "/" + servicePackage + o.Service + "/" + o.Method }

var (
	listOut  = []string{"nextPageToken", "totalSize"}
	idByList = func(first string) []string { return append([]string{first}, listOut...) }
)

// operations is the catalog of reads. A read that is not here is not offered.
var operations = []Operation{
	{
		ID: "platform.agents.list", Service: "Agents", Method: "ListAgents", Scope: "agents:read", Hosted: "list-agents",
		Description: "Lists the agents of the workspace, optionally filtered by a text, a scope or a category.",
		Outputs:     idByList("agents"),
	},
	{
		ID: "platform.agents.get", Version: "2", Service: "Agents", Method: "GetAgent", Scope: "agents:read", Type: "agent.version", About: "agentId", Gives: "version", Hosted: "get-agent",
		Description: "Shows one agent: its name, description, category, scope, owner and current release.",
		Required:    []string{"agentId"},
		Outputs:     []string{"id", "name", "description", "currentReleaseId", "version", "category", "scope", "ownerUserId", "createTime", "updateTime"},
	},
	{
		ID: "platform.agents.versions.list", Version: "2", Service: "Agents", Method: "ListAgentReleases", Scope: "agents:read", Hosted: "list-agent-versions",
		Description: "Lists the published releases of one agent.",
		Required:    []string{"agentId"}, Outputs: idByList("releases"),
	},
	{
		ID: "platform.agents.draft.get", Service: "Agents", Method: "GetAgentDraft", Scope: "agents:draft:read", Type: "agent.revision", About: "agentId", Gives: "revision", Hosted: "get-agent",
		Description: "Shows the draft of one agent, which has not been published yet.",
		Required:    []string{"agentId"}, Outputs: []string{"agentId", "revision", "changedSinceVersion", "spec"},
	},

	{
		ID: "platform.models.list", Service: "Models", Method: "ListModels", Scope: "models:read", Hosted: "list-ai-models",
		Description: "Lists the AI models of the workspace that an agent can use, optionally with the archived ones.",
		Outputs:     idByList("models"),
	},
	{
		ID: "platform.models.get", Service: "Models", Method: "GetModel", Scope: "models:read", Type: "model.version", About: "modelId", Gives: "version",
		Description: "Shows one AI model: its name, type, provider, limits and whether it is active. Credentials are never shown.",
		Required:    []string{"modelId"},
		Outputs:     []string{"id", "name", "modelType", "provider", "providerModelId", "isActive", "contextWindow", "maxOutputTokens", "capabilities", "hasCredential", "labels", "version", "versionId"},
	},

	{
		ID: "platform.prompts.list", Service: "Prompts", Method: "ListPrompts", Scope: "prompts:read", Hosted: "list-prompts",
		Description: "Lists the prompts of the workspace, optionally filtered by a text, a scope or a type.",
		Outputs:     idByList("prompts"),
	},
	{
		ID: "platform.prompts.get", Service: "Prompts", Method: "GetPrompt", Scope: "prompts:read", Hosted: "get-prompt",
		Description: "Shows one prompt with its content, arguments and messages, in its latest version or in the one asked for.",
		Required:    []string{"promptId"},
		Outputs:     []string{"id", "name", "description", "promptType", "scope", "version", "versionCount", "content", "args", "messages"},
	},
	{
		ID: "platform.prompts.versions.list", Service: "Prompts", Method: "ListPromptVersions", Scope: "prompts:read",
		Description: "Lists the versions of one prompt.", Required: []string{"promptId"}, Outputs: idByList("versions"),
	},

	{
		ID: "platform.skills.list", Service: "Skills", Method: "ListSkills", Scope: "skills:read", Hosted: "list-skills",
		Description: "Lists the skills of the workspace, optionally filtered by a text or a scope.", Outputs: idByList("skills"),
	},
	{
		ID: "platform.skills.get", Service: "Skills", Method: "GetSkill", Scope: "skills:read", Hosted: "get-skill",
		Description: "Shows one skill with its instructions, in its latest version or in the one asked for.",
		Required:    []string{"skillId"},
		Outputs:     []string{"id", "name", "description", "scope", "version", "versionCount", "instructions", "modality", "channels", "examples", "features", "toolIds"},
	},
	{
		ID: "platform.skills.versions.list", Service: "Skills", Method: "ListSkillVersions", Scope: "skills:read", Hosted: "list-skill-versions",
		Description: "Lists the versions of one skill.", Required: []string{"skillId"}, Outputs: idByList("versions"),
	},

	{
		ID: "platform.mcp_servers.list", Service: "McpServers", Method: "ListMcpServers", Scope: "mcpservers:read", Hosted: "list-mcp-servers",
		Description: "Lists the MCP servers that agents of the workspace can use, optionally with the archived ones.", Outputs: idByList("servers"),
	},
	{
		ID: "platform.mcp_servers.get", Service: "McpServers", Method: "GetMcpServer", Scope: "mcpservers:read", Type: "mcp_server.version", About: "serverId", Gives: "version",
		Description: "Shows one MCP server: its name, transport, kind of authentication and number of tools. Its configuration is never shown.",
		Required:    []string{"serverId"},
		Outputs:     []string{"id", "name", "title", "description", "transport", "authType", "forwardUserToken", "version", "toolCount", "archivedAt", "lastSyncedAt", "environments"},
	},
	{
		ID: "platform.mcp_tools.list", Service: "McpServers", Method: "ListMcpTools", Scope: "mcpservers:read",
		Description: "Lists the tools of the MCP servers of the workspace, optionally of one server or filtered by a text.", Outputs: idByList("tools"),
	},
	{
		ID: "platform.mcp_tools.get", Service: "McpServers", Method: "GetMcpTool", Scope: "mcpservers:read",
		Description: "Shows one MCP tool with its description, schemas and whether it needs an approval.",
		Required:    []string{"toolId"},
		Outputs:     []string{"id", "serverId", "name", "title", "description", "inputSchema", "outputSchema", "needsApproval", "needsAuth", "version", "serverName"},
	},
	{
		ID: "platform.mcp_bindings.list", Service: "McpServers", Method: "ListMcpBindings", Scope: "mcpservers:read",
		Description: "Lists where one MCP server is bound to an environment.", Required: []string{"serverId"}, Outputs: []string{"bindings", "resolutions"},
	},
	{
		ID: "platform.mcp_bindings.get", Service: "McpServers", Method: "GetMcpBinding", Scope: "mcpservers:read",
		Description: "Shows how one MCP server is bound to one environment: its address and health. The secret reference is never shown.",
		Required:    []string{"serverId", "environment"},
		Outputs:     []string{"id", "serverId", "environment", "url", "hasCredential", "status", "healthPercentage", "version"},
	},

	{
		ID: "platform.deployments.status", Service: "Deployments", Method: "GetDeploymentStatus", Scope: "deployments:read",
		Description: "Shows the state of one agent in one environment: its version, phase and message.",
		Required:    []string{"agentId", "environment"},
		Outputs:     []string{"agentId", "environment", "version", "digest", "desiredState", "phase", "message"},
	},
	{
		ID: "platform.deployments.list", Service: "Deployments", Method: "ListDeployments", Scope: "deployments:read",
		Description: "Lists the deployments of the workspace, optionally of one agent or one environment.", Outputs: []string{"deployments"},
	},
	{
		ID: "platform.environments.list", Service: "Deployments", Method: "ListEnvironments", Scope: "deployments:read",
		Description: "Lists the environments agents can be deployed to.", Outputs: []string{"environments"},
	},

	// Writes: flat, fenced by the version the person saw, and reversible. Creating with a specification, deleting, deploying, credentials and
	// running a tool are not here.
	{
		ID: "platform.agents.update", Service: "Agents", Method: "UpdateAgent", Scope: "agents:metadata:write", Type: "agent.version", About: "agentId", Hosted: "update-agent", Write: true, Fence: "expectedVersion",
		Description: "Changes the description, category or visibility of one agent (its name never changes). Needs the version of the agent that was read, and the yes of the person.",
		Required:    []string{"agentId"}, Outputs: []string{"id", "name", "description", "category", "version"},
	},
	{
		ID: "platform.agents.duplicate", Service: "Agents", Method: "DuplicateAgent", Scope: "agents:create", Hosted: "create-agent", Write: true,
		Description: "Makes a copy of one agent as a new draft, optionally as a personal agent. Needs the yes of the person.",
		Required:    []string{"agentId"}, Outputs: []string{"agent", "draft"},
	},
	{
		ID: "platform.agents.publish", Version: "2", Service: "Agents", Method: "CreateAgentRelease", Scope: "agents:publish", Type: "agent.revision", About: "agentId", Hosted: "create-agent-version", Write: true, Fence: "expectedRevision",
		Description: "Publishes the draft of one agent as a new release. Needs the revision of the draft that was read, and the yes of the person.",
		Required:    []string{"agentId"}, Outputs: []string{"id", "agentId", "number", "status", "publishTime"},
	},
	{
		ID: "platform.models.archive", Service: "Models", Method: "ArchiveModel", Scope: "models:archive", Type: "model.version", About: "modelId", Write: true, Fence: "expectedVersion",
		Description: "Archives one AI model so that agents no longer pick it. Needs the version of the model that was read, and the yes of the person.",
		Required:    []string{"modelId"}, Outputs: []string{"id", "name", "isActive", "version"},
	},
	{
		ID: "platform.models.unarchive", Service: "Models", Method: "UnarchiveModel", Scope: "models:archive", Type: "model.version", About: "modelId", Write: true, Fence: "expectedVersion",
		Description: "Brings one archived AI model back. Needs the version of the model that was read, and the yes of the person.",
		Required:    []string{"modelId"}, Outputs: []string{"id", "name", "isActive", "version"},
	},
	{
		ID: "platform.mcp_servers.archive", Service: "McpServers", Method: "ArchiveMcpServer", Scope: "mcpservers:archive", Type: "mcp_server.version", About: "serverId", Write: true, Fence: "expectedVersion",
		Description: "Archives one MCP server. Needs the version of the server that was read, and the yes of the person.",
		Required:    []string{"serverId"}, Outputs: []string{"id", "name", "version", "archivedAt"},
	},
	{
		ID: "platform.mcp_servers.unarchive", Service: "McpServers", Method: "UnarchiveMcpServer", Scope: "mcpservers:archive", Type: "mcp_server.version", About: "serverId", Write: true, Fence: "expectedVersion",
		Description: "Brings one archived MCP server back. Needs the version of the server that was read, and the yes of the person.",
		Required:    []string{"serverId"}, Outputs: []string{"id", "name", "version", "archivedAt"},
	},
}

// notOffered are the fields of a request that the model may never give: the way around the fence, and the preview that publishes nothing.
var notOffered = map[string]bool{"force": true, "preview": true}

// accountField is the field of every request that names the account. It is set from the run and is never part of an input.
const accountField = "accountId"

// Defs builds the capabilities of the catalog from the descriptors of the methods they call.
func Defs() ([]taskplanner.CapabilityDef, error) {
	defs := make([]taskplanner.CapabilityDef, 0, len(operations))
	for _, op := range operations {
		md, err := op.descriptor()
		if err != nil {
			return nil, err
		}
		def, err := op.def(md)
		if err != nil {
			return nil, err
		}
		defs = append(defs, def)
	}
	return defs, nil
}

func (o Operation) descriptor() (protoreflect.MethodDescriptor, error) {
	d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(servicePackage + o.Service))
	if err != nil {
		return nil, fmt.Errorf("platform capability %s: the service %s: %w", o.ID, o.Service, err)
	}
	svc, ok := d.(protoreflect.ServiceDescriptor)
	if !ok {
		return nil, fmt.Errorf("platform capability %s: %s is not a service", o.ID, o.Service)
	}
	md := svc.Methods().ByName(protoreflect.Name(o.Method))
	if md == nil {
		return nil, fmt.Errorf("platform capability %s: the method %s.%s does not exist", o.ID, o.Service, o.Method)
	}
	return md, nil
}

func (o Operation) def(md protoreflect.MethodDescriptor) (taskplanner.CapabilityDef, error) {
	props := map[string]any{}
	in := md.Input().Fields()
	for i := range in.Len() {
		f := in.Get(i)
		name := f.JSONName()
		if name == accountField || notOffered[name] || f.IsList() || f.IsMap() {
			continue
		}
		if spec, ok := inputSpec(name, f); ok {
			props[name] = spec
		}
	}
	needed := append([]string(nil), o.Required...)
	if o.Fence != "" && !slices.Contains(needed, o.Fence) {
		needed = append(needed, o.Fence)
	}
	required := make([]any, 0, len(needed))
	for _, r := range needed {
		if _, has := props[r]; !has {
			return taskplanner.CapabilityDef{}, fmt.Errorf("platform capability %s: required input %q is not a scalar field of %s", o.ID, r, md.Input().FullName())
		}
		required = append(required, r)
	}
	out := md.Output().Fields()
	for _, name := range o.Outputs {
		if out.ByJSONName(name) == nil {
			return taskplanner.CapabilityDef{}, fmt.Errorf("platform capability %s: %q is not a field of %s", o.ID, name, md.Output().FullName())
		}
	}
	schema := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	def := taskplanner.CapabilityDef{
		ID: o.ID, Version: cmp.Or(o.Version, "1"), Description: o.Description,
		Kind:  taskplanner.KindQuery,
		Input: taskplanner.Input{InputSchema: schema},
		Result: taskplanner.Result{
			Outputs: append([]string(nil), o.Outputs...),
			Outcome: &taskplanner.Outcome{Field: o.Outputs[0], Op: goals.OpExists},
		},
		Rules: taskplanner.Rules{RetrySafe: true},
	}
	if o.Type != "" {
		port := taskplanner.PortType{Type: o.Type, Of: []string{o.About}}
		if _, has := props[o.About]; !has {
			return taskplanner.CapabilityDef{}, fmt.Errorf("platform capability %s: %q, the thing the fact is about, is not an input", o.ID, o.About)
		}
		if o.Gives != "" {
			if !slices.Contains(o.Outputs, o.Gives) {
				return taskplanner.CapabilityDef{}, fmt.Errorf("platform capability %s: %q is not one of its outputs", o.ID, o.Gives)
			}
			def.OutputTypes = map[string]taskplanner.PortType{o.Gives: port}
		}
		if o.Fence != "" {
			def.InputTypes = map[string]taskplanner.PortType{o.Fence: port}
		}
	}
	if o.Write {
		// The Control API has no command id for these, so a repeat after an unknown outcome could do it twice: not retry-safe. The person is
		// asked first, and the version they saw is the fence.
		def.Kind, def.RetrySafe, def.Approval = taskplanner.KindAction, false, taskplanner.AskAlways
	}
	return def, nil
}

// inputSpec is the schema of one scalar field of a request. The words that tell the model what a field is are the field's own name, in
// the form of the API; a page, a text to search for and an order are the same in every list.
func inputSpec(name string, f protoreflect.FieldDescriptor) (map[string]any, bool) {
	switch f.Kind() {
	case protoreflect.BoolKind:
		return map[string]any{"type": "boolean", "description": describe(name)}, true
	case protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Uint32Kind, protoreflect.Uint64Kind:
		spec := map[string]any{"type": "integer", "minimum": 1.0, "description": describe(name)}
		if name == "pageSize" {
			spec["maximum"] = 100.0
		}
		return spec, true
	case protoreflect.StringKind:
		return map[string]any{"type": "string", "minLength": 1.0, "maxLength": 256.0, "description": describe(name)}, true
	}
	return nil, false
}

func describe(name string) string {
	switch name {
	case "pageSize":
		return "How many results at most, 1 to 100."
	case "pageToken":
		return "The token of the next page, from an earlier result."
	case "query":
		return "A text to search for."
	case "orderBy":
		return "The order of the results."
	case "includeArchived":
		return "Whether archived entries are included."
	case "version":
		return "The version to read; the latest one when it is left out."
	}
	return "The " + strings.ToLower(splitWords(name)) + "."
}

// splitWords turns a JSON name like agentId into "agent id".
func splitWords(name string) string {
	var b strings.Builder
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}
