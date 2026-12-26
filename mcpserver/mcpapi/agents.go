// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

type agentRefInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	AgentID   string `json:"agent_id" jsonschema:"the agent ID"`
}

type listAgentsInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	Query     string `json:"query,omitempty" jsonschema:"matches the name or the description, ignoring case"`
	Scope     string `json:"scope,omitempty" jsonschema:"team or personal"`
	Category  string `json:"category,omitempty" jsonschema:"only agents of this category"`
	PageSize  int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy   string `json:"order_by,omitempty" jsonschema:"fields name, updated_at, created_at, category, scope; each with asc or desc, comma separated; name when empty"`
}

type listAgentReleasesInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	AgentID   string `json:"agent_id" jsonschema:"the agent ID"`
	PageSize  int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy   string `json:"order_by,omitempty" jsonschema:"the field number with asc or desc; number, the oldest first, when empty"`
}

type agentReleaseInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	AgentID   string `json:"agent_id" jsonschema:"the agent ID"`
	Version   int32  `json:"version" jsonschema:"the number of the release"`
}

// agentServerPin is the MCP server pin of an agent spec, as the tools name it.
type agentServerPin struct {
	ServerID        string   `json:"server_id" jsonschema:"the ID of the MCP server"`
	ServerVersionID string   `json:"server_version_id,omitempty" jsonschema:"a version of the server; the one the draft pins, else the current version, when empty"`
	Tools           []string `json:"tools,omitempty" jsonschema:"the names of the tools used, from the catalog of that version"`
}

// agentCapability says which tool of the agent carries out a product capability, as the tools name it.
type agentCapability struct {
	Capability string            `json:"capability" jsonschema:"the product capability, such as calendar.busy"`
	ServerID   string            `json:"server_id" jsonschema:"the ID of one of the MCP servers in mcp_servers"`
	Tool       string            `json:"tool" jsonschema:"one of the tools pinned for that server"`
	Access     string            `json:"access" jsonschema:"read or write: what you declare the tool does. A capability that reads needs read and a tool whose server says readOnlyHint"`
	Input      map[string]string `json:"input,omitempty" jsonschema:"field of the capability to field of the tool"`
	Output     map[string]string `json:"output,omitempty" jsonschema:"field of the capability to field of the tool's result, with dots for the fields of list elements (busy.start)"`
}

// agentSpecFields are the fields of an agent spec, as the tools name them.
type agentSpecFields struct {
	ModelVersionID       string            `json:"model_version_id,omitempty" jsonschema:"the model version to pin"`
	PromptVersionID      string            `json:"prompt_version_id,omitempty" jsonschema:"the prompt version to pin"`
	PersonalityVersionID string            `json:"personality_version_id,omitempty" jsonschema:"a prompt version of the type personality, or empty for none"`
	Temperature          *float64          `json:"temperature,omitempty" jsonschema:"0 to 2; 0.7 when empty"`
	MaxSteps             *int32            `json:"max_steps,omitempty" jsonschema:"1 to 50; 20 when empty"`
	MaxOutputTokens      *int32            `json:"max_output_tokens,omitempty" jsonschema:"at most this many tokens per answer"`
	ExecutionType        string            `json:"execution_type,omitempty" jsonschema:"standard or state_machine"`
	Strategy             string            `json:"strategy,omitempty" jsonschema:"goal_task or react. Left out, a new agent is goal_task and a changed draft keeps its strategy; a state_machine agent takes none"`
	InterruptOn          map[string]any    `json:"interrupt_on,omitempty" jsonschema:"human approval per tool"`
	RuntimeBehavior      map[string]any    `json:"runtime_behavior,omitempty" jsonschema:"runtime behavior, stored as it is given"`
	VoiceSettings        map[string]any    `json:"voice_settings,omitempty" jsonschema:"voice settings, stored as they are given"`
	GuardrailsInput      []any             `json:"guardrails_input,omitempty" jsonschema:"guardrails applied to the input"`
	GuardrailsOutput     []any             `json:"guardrails_output,omitempty" jsonschema:"guardrails applied to the output"`
	SkillVersionIDs      []string          `json:"skill_version_ids,omitempty" jsonschema:"the skill versions to pin"`
	McpServers           []agentServerPin  `json:"mcp_servers,omitempty" jsonschema:"the MCP servers the agent uses: one server version each and the tools used from its catalog. A server that a pinned skill allows tools of is pinned too"`
	SubAgentReleaseIDs   []string          `json:"sub_agent_release_ids,omitempty" jsonschema:"created releases of other agents to use as sub-agents"`
	Capabilities         []agentCapability `json:"capabilities,omitempty" jsonschema:"the product capabilities that tools in mcp_servers carry out, goal_task agents only. A release with them is frozen but no runtime runs it yet"`
}

type createAgentInput struct {
	AccountID   string `json:"account_id" jsonschema:"the account ID"`
	Name        string `json:"name" jsonschema:"lower case letters, digits and single hyphens, 1 to 64 characters; not shaped like an id (8-4-4-4-12 hex digits)"`
	Description string `json:"description,omitempty" jsonschema:"what the agent is for"`
	Category    string `json:"category,omitempty" jsonschema:"a label to group agents by"`
	Scope       string `json:"scope,omitempty" jsonschema:"team or personal; a personal agent is seen by its owner only and is never deployed"`
	CommandID   string `json:"command_id,omitempty" jsonschema:"a UUID chosen by the caller; reusing it makes a retried create idempotent: the same call again answers the agent it made"`
	agentSpecFields
}

// updateAgentDraftInput names only what changes. A field that is left out keeps its stored value; the API takes a full
// spec, so the tool reads the draft first and sends the merged result.
type updateAgentDraftInput struct {
	AccountID        string `json:"account_id" jsonschema:"the account ID"`
	AgentID          string `json:"agent_id" jsonschema:"the agent ID"`
	ExpectedRevision *int64 `json:"expected_revision,omitempty" jsonschema:"the revision of the draft the change was built on; a draft that has moved on is refused with VERSION_CONFLICT. Leave out to use the revision just read."`
	Force            bool   `json:"force,omitempty" jsonschema:"store on top of the draft as it is now although it has moved on; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
	// A list that is given replaces the stored one; an empty list clears it.
	agentSpecFields
}

type createAgentReleaseInput struct {
	AccountID        string `json:"account_id" jsonschema:"the account ID"`
	AgentID          string `json:"agent_id" jsonschema:"the agent ID"`
	ExpectedRevision *int64 `json:"expected_revision,omitempty" jsonschema:"the revision of the draft the release is made from; leave out to use the revision just read"`
	Preview          bool   `json:"preview,omitempty" jsonschema:"build a test release that runs in dev only, is never promoted and never becomes the current release"`
}

type updateAgentInput struct {
	AccountID       string  `json:"account_id" jsonschema:"the account ID"`
	AgentID         string  `json:"agent_id" jsonschema:"the agent ID"`
	ExpectedVersion *int32  `json:"expected_version,omitempty" jsonschema:"the version of the agent the change was built on (its version field); an agent that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool    `json:"force,omitempty" jsonschema:"store on top of the agent as it is now although it has moved on; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
	Description     *string `json:"description,omitempty" jsonschema:"a new description; an empty string clears it"`
	Category        *string `json:"category,omitempty" jsonschema:"a new category; an empty string clears it"`
	Visibility      *string `json:"visibility,omitempty" jsonschema:"internal or public. A public team agent is offered to other systems through A2A from its next release; a personal agent cannot be public. Leave out to keep it."`
}

type duplicateAgentInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	AgentID   string `json:"agent_id" jsonschema:"the agent ID"`
	Personal  bool   `json:"personal,omitempty" jsonschema:"make the copy a personal agent of the signed-in user"`
}

type deleteAgentInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	AgentID         string `json:"agent_id" jsonschema:"the agent ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"the version of the agent the delete was decided on (its version field); an agent that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool   `json:"force,omitempty" jsonschema:"delete although the agent has moved on; only after a VERSION_CONFLICT was seen and the user chose to"`
}

// spec is the spec the fields state, as the API takes it.
func (f agentSpecFields) spec() (*controlplanev1.AgentSpec, error) {
	out := &controlplanev1.AgentSpec{
		ModelVersionId: f.ModelVersionID, PromptVersionId: f.PromptVersionID, PersonalityVersionId: f.PersonalityVersionID,
		Temperature: f.Temperature, MaxSteps: f.MaxSteps, MaxOutputTokens: f.MaxOutputTokens, ExecutionType: f.ExecutionType,
		SkillVersionIds: f.SkillVersionIDs, SubAgentReleaseIds: f.SubAgentReleaseIDs,
	}
	switch f.Strategy {
	case "":
	case "goal_task":
		out.Strategy = new(controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK)
	case "react":
		out.Strategy = new(controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT)
	default:
		return nil, status.Error(codes.InvalidArgument, fmt.Sprintf("strategy must be goal_task or react, got %q", f.Strategy))
	}
	for _, p := range f.McpServers {
		out.McpServers = append(out.McpServers, &controlplanev1.McpServerPin{ServerId: p.ServerID, ServerVersionId: p.ServerVersionID, Tools: p.Tools})
	}
	for _, c := range f.Capabilities {
		out.Capabilities = append(out.Capabilities, &controlplanev1.AgentCapability{
			Capability: c.Capability, ServerId: c.ServerID, Tool: c.Tool, Access: c.Access, Input: c.Input, Output: c.Output,
		})
	}
	var err error
	for _, s := range []struct {
		in  map[string]any
		out **structpb.Struct
	}{{f.InterruptOn, &out.InterruptOn}, {f.RuntimeBehavior, &out.RuntimeBehavior}, {f.VoiceSettings, &out.VoiceSettings}} {
		if s.in == nil {
			continue
		}
		if *s.out, err = structpb.NewStruct(s.in); err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
	}
	for _, g := range []struct {
		in  []any
		out *[]*structpb.Value
	}{{f.GuardrailsInput, &out.GuardrailsInput}, {f.GuardrailsOutput, &out.GuardrailsOutput}} {
		for _, v := range g.in {
			value, err := structpb.NewValue(v)
			if err != nil {
				return nil, status.Error(codes.InvalidArgument, err.Error())
			}
			*g.out = append(*g.out, value)
		}
	}
	return out, nil
}

// merge lays the fields that were given over a stored spec: a scalar that is named replaces the stored one, a list that
// is named replaces the stored list (an empty one clears it), and what is not named stays.
func (f agentSpecFields) merge(stored *controlplanev1.AgentSpec) (*controlplanev1.AgentSpec, error) {
	given, err := f.spec()
	if err != nil {
		return nil, err
	}
	out := stored
	for _, s := range []struct {
		value string
		into  *string
	}{
		{given.ModelVersionId, &out.ModelVersionId},
		{given.PromptVersionId, &out.PromptVersionId},
		{given.PersonalityVersionId, &out.PersonalityVersionId},
		{given.ExecutionType, &out.ExecutionType},
	} {
		if s.value != "" {
			*s.into = s.value
		}
	}
	// The API reads an omitted strategy as goal_task, so the stored one is sent again, except to a state_machine agent,
	// which takes none.
	switch {
	case given.Strategy != nil:
		out.Strategy = given.Strategy
	case given.ExecutionType == "state_machine":
		out.Strategy = nil
	}
	if given.Temperature != nil {
		out.Temperature = given.Temperature
	}
	if given.MaxSteps != nil {
		out.MaxSteps = given.MaxSteps
	}
	if given.MaxOutputTokens != nil {
		out.MaxOutputTokens = given.MaxOutputTokens
	}
	if f.InterruptOn != nil {
		out.InterruptOn = given.InterruptOn
	}
	if f.RuntimeBehavior != nil {
		out.RuntimeBehavior = given.RuntimeBehavior
	}
	if f.VoiceSettings != nil {
		out.VoiceSettings = given.VoiceSettings
	}
	if f.GuardrailsInput != nil {
		out.GuardrailsInput = given.GuardrailsInput
	}
	if f.GuardrailsOutput != nil {
		out.GuardrailsOutput = given.GuardrailsOutput
	}
	if f.SkillVersionIDs != nil {
		out.SkillVersionIds = given.SkillVersionIds
	}
	if f.McpServers != nil {
		out.McpServers = given.McpServers
	}
	if f.Capabilities != nil {
		out.Capabilities = given.Capabilities
	}
	if f.SubAgentReleaseIDs != nil {
		out.SubAgentReleaseIds = given.SubAgentReleaseIds
	}
	return out, nil
}

func addAgentTools(server *mcp.Server, client controlplanev1.AgentsClient, logger *slog.Logger) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	add(server, client, logger, AuthoringToolForMethod["Agents/ListAgents"], "List the agents of an account that the signed-in user can see, by name, a page at a time. A personal agent is listed for its owner only.", readOnly,
		func(ctx context.Context, c controlplanev1.AgentsClient, in listAgentsInput) (*controlplanev1.ListAgentsResponse, error) {
			return c.ListAgents(ctx, &controlplanev1.ListAgentsRequest{AccountId: in.AccountID, Query: in.Query, Scope: in.Scope, Category: in.Category, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/GetAgent"], "Show one agent: its name, description, category, scope, its version (the number a change is built on) and its current release.", readOnly,
		func(ctx context.Context, c controlplanev1.AgentsClient, in agentRefInput) (*controlplanev1.Agent, error) {
			return c.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: in.AccountID, AgentId: in.AgentID})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/GetAgentDraft"], "Show the working draft of an agent: the spec that is being edited, with its revision.", readOnly,
		func(ctx context.Context, c controlplanev1.AgentsClient, in agentRefInput) (*controlplanev1.AgentDraft, error) {
			return c.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: in.AccountID, AgentId: in.AgentID})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/ListAgentReleases"], "List the releases of an agent that were created from its draft, with their status and digest.", readOnly,
		func(ctx context.Context, c controlplanev1.AgentsClient, in listAgentReleasesInput) (*controlplanev1.ListAgentReleasesResponse, error) {
			return c.ListAgentReleases(ctx, &controlplanev1.ListAgentReleasesRequest{AccountId: in.AccountID, AgentId: in.AgentID, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/GetAgentRelease"], "Show one release of an agent by its number, with the compiled artifact the digest covers. It holds secret references only, never a value.", readOnly,
		func(ctx context.Context, c controlplanev1.AgentsClient, in agentReleaseInput) (*controlplanev1.AgentRelease, error) {
			return c.GetAgentRelease(ctx, &controlplanev1.GetAgentReleaseRequest{AccountId: in.AccountID, AgentId: in.AgentID, Version: in.Version})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/CreateAgent"], "Create an agent with its working draft. Pin a model version and, if wanted, a prompt version, skill versions and MCP servers (one server version each, with the tools used from its catalog). capabilities maps a product capability to a pinned tool. A team agent pins team prompts and skills only.", nil,
		func(ctx context.Context, c controlplanev1.AgentsClient, in createAgentInput) (*controlplanev1.CreateAgentResponse, error) {
			spec, err := in.spec()
			if err != nil {
				return nil, err
			}
			return c.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: in.AccountID, Name: in.Name, Description: in.Description, Category: in.Category, Scope: in.Scope, Spec: spec, CommandId: in.CommandID})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/UpdateAgentDraft"], "Change the draft of an agent. Name only the fields that change; the others keep their stored values, and a list that is given replaces the stored one. A MCP server pin without a version keeps the version the draft pins, or takes the current version of a server it did not use before. capabilities left out are kept; a given list replaces them, so a change of mcp_servers must keep the tools they name. Sending what the draft holds changes nothing.", nil,
		func(ctx context.Context, c controlplanev1.AgentsClient, in updateAgentDraftInput) (*controlplanev1.AgentDraft, error) {
			stored, err := c.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: in.AccountID, AgentId: in.AgentID})
			if err != nil {
				return nil, err
			}
			spec, err := in.merge(stored.GetSpec())
			if err != nil {
				return nil, err
			}
			expected := stored.GetRevision()
			if in.ExpectedRevision != nil {
				expected = *in.ExpectedRevision
			}
			return c.UpdateAgentDraft(ctx, &controlplanev1.UpdateAgentDraftRequest{AccountId: in.AccountID, AgentId: in.AgentID, ExpectedRevision: expected, Spec: spec, Force: in.Force})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/CreateAgentRelease"], "Freeze the draft of an agent into the next numbered release and compile it. While the draft is unchanged since the latest release, the answer is that release and nothing is stored.", nil,
		func(ctx context.Context, c controlplanev1.AgentsClient, in createAgentReleaseInput) (*controlplanev1.AgentRelease, error) {
			expected := int64(0)
			if in.ExpectedRevision != nil {
				expected = *in.ExpectedRevision
			} else {
				draft, err := c.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: in.AccountID, AgentId: in.AgentID})
				if err != nil {
					return nil, err
				}
				expected = draft.GetRevision()
			}
			return c.CreateAgentRelease(ctx, &controlplanev1.CreateAgentReleaseRequest{AccountId: in.AccountID, AgentId: in.AgentID, ExpectedRevision: expected, Preview: in.Preview})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/UpdateAgent"], "Change the name, the description, the category or the visibility of an agent. Name only the fields that change. A change is not a new release and does not move the version a change is built on.", nil,
		func(ctx context.Context, c controlplanev1.AgentsClient, in updateAgentInput) (*controlplanev1.Agent, error) {
			stored, err := c.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: in.AccountID, AgentId: in.AgentID})
			if err != nil {
				return nil, err
			}
			req := &controlplanev1.UpdateAgentRequest{
				AccountId: in.AccountID, AgentId: in.AgentID, Name: stored.GetName(), Description: stored.GetDescription(), Category: stored.GetCategory(),
				Force: in.Force,
			}
			expected := in.ExpectedVersion
			if expected == nil && !in.Force {
				version := stored.GetVersion()
				expected = &version
			}
			req.ExpectedVersion = expected
			if in.Description != nil {
				req.Description = *in.Description
			}
			if in.Category != nil {
				req.Category = *in.Category
			}
			if in.Visibility != nil {
				req.Visibility = *in.Visibility
			}
			return c.UpdateAgent(ctx, req)
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/DuplicateAgent"], "Copy the working draft of an agent, whole, with its pins, under the next free name. The copy has a draft and no release.", nil,
		func(ctx context.Context, c controlplanev1.AgentsClient, in duplicateAgentInput) (*controlplanev1.CreateAgentResponse, error) {
			return c.DuplicateAgent(ctx, &controlplanev1.DuplicateAgentRequest{AccountId: in.AccountID, AgentId: in.AgentID, Personal: in.Personal})
		})
	add(server, client, logger, AuthoringToolForMethod["Agents/DeleteAgent"], "Delete an agent with its draft and its releases. This cannot be undone, and it is refused while a rollout, a deployment or a promotion refers to one of its releases. The delete names the version it was decided on (the one just read unless expected_version is given); an agent that has moved on is refused with VERSION_CONFLICT.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.AgentsClient, in deleteAgentInput) (*emptypb.Empty, error) {
			expected := in.ExpectedVersion
			if expected == nil && !in.Force {
				stored, err := c.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: in.AccountID, AgentId: in.AgentID})
				if err != nil {
					return nil, err
				}
				version := stored.GetVersion()
				expected = &version
			}
			return c.DeleteAgent(ctx, &controlplanev1.DeleteAgentRequest{AccountId: in.AccountID, AgentId: in.AgentID, ExpectedVersion: expected, Force: in.Force})
		})
}
