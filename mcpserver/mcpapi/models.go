// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// AuthoringToolForMethod maps every RPC of every authoring service (package authoring) to its MCP tool, keyed
// "Service/Method". The parity test fails when an RPC of an authoring service is missing here or its tool is not
// registered, so no authored resource ships without its MCP surface. No tool of these takes a credential value:
// what would enter a language model's context cannot be kept out of its logs.
var AuthoringToolForMethod = map[string]string{
	"Models/ListModels":                         "list_models",
	"Models/GetModel":                           "get_model",
	"Models/CreateModel":                        "create_model",
	"Models/UpdateModel":                        "update_model",
	"Models/ArchiveModel":                       "archive_model",
	"Models/UnarchiveModel":                     "unarchive_model",
	"Models/DeleteModel":                        "delete_model",
	"Models/CreateModelCredentialLink":          "set_model_credential",
	"Prompts/ListPrompts":                       "list_prompts",
	"Prompts/GetPrompt":                         "get_prompt",
	"Prompts/ListPromptVersions":                "list_prompt_versions",
	"Prompts/CreatePrompt":                      "create_prompt",
	"Prompts/UpdatePrompt":                      "update_prompt",
	"Prompts/DuplicatePrompt":                   "duplicate_prompt",
	"Prompts/DeletePrompt":                      "delete_prompt",
	"Skills/ListSkills":                         "list_skills",
	"Skills/GetSkill":                           "get_skill",
	"Skills/ListSkillVersions":                  "list_skill_versions",
	"Skills/CreateSkill":                        "create_skill",
	"Skills/UpdateSkill":                        "update_skill",
	"Skills/DuplicateSkill":                     "duplicate_skill",
	"Skills/DeleteSkill":                        "delete_skill",
	"McpServers/ListMcpServers":                 "list_mcp_servers",
	"McpServers/GetMcpServer":                   "get_mcp_server",
	"McpServers/CreateMcpServer":                "create_mcp_server",
	"McpServers/UpdateMcpServer":                "update_mcp_server",
	"McpServers/ArchiveMcpServer":               "archive_mcp_server",
	"McpServers/UnarchiveMcpServer":             "unarchive_mcp_server",
	"McpServers/DeleteMcpServer":                "delete_mcp_server",
	"McpServers/SyncMcpServerTools":             "sync_mcp_server_tools",
	"McpServers/CheckMcpServerHealth":           "check_mcp_server_health",
	"McpServers/ListMcpTools":                   "list_mcp_tools",
	"McpServers/GetMcpTool":                     "get_mcp_tool",
	"McpServers/CallMcpTool":                    "call_mcp_tool",
	"McpServers/ListMcpBindings":                "list_mcp_bindings",
	"McpServers/GetMcpBinding":                  "get_mcp_binding",
	"McpServers/CreateMcpBinding":               "create_mcp_binding",
	"McpServers/UpdateMcpBinding":               "update_mcp_binding",
	"McpServers/DeleteMcpBinding":               "delete_mcp_binding",
	"McpServers/CreateMcpBindingCredentialLink": "set_mcp_binding_credential",
	"Agents/ListAgents":                         "list_agents",
	"Agents/GetAgent":                           "get_agent",
	"Agents/GetAgentDraft":                      "get_agent_draft",
	"Agents/UpdateAgentDraft":                   "update_agent_draft",
	"Agents/CreateAgentRelease":                 "create_agent_release",
	"Agents/ListAgentReleases":                  "list_agent_releases",
	"Agents/GetAgentRelease":                    "get_agent_release",
	"Agents/CreateAgent":                        "create_agent",
	"Agents/UpdateAgent":                        "update_agent",
	"Agents/DuplicateAgent":                     "duplicate_agent",
	"Personas/ListPersonas":                     "list_personas",
	"Personas/GetPersona":                       "get_persona",
	"Personas/CreatePersona":                    "create_persona",
	"Personas/UpdatePersona":                    "update_persona",
	"Personas/DuplicatePersona":                 "duplicate_persona",
	"Personas/DeletePersona":                    "delete_persona",
	"MockUsers/ListMockUsers":                   "list_mock_users",
	"MockUsers/GetMockUser":                     "get_mock_user",
	"MockUsers/CreateMockUser":                  "create_mock_user",
	"MockUsers/UpdateMockUser":                  "update_mock_user",
	"MockUsers/DuplicateMockUser":               "duplicate_mock_user",
	"MockUsers/DeleteMockUser":                  "delete_mock_user",
	"Channels/ListChannels":                     "list_channels",
	"Channels/GetChannel":                       "get_channel",
	"Channels/CreateChannel":                    "create_channel",
	"Channels/UpdateChannel":                    "update_channel",
	"Channels/DeleteChannel":                    "delete_channel",
	"Agents/DeleteAgent":                        "delete_agent",
	"VoiceCatalog/ListSelectableVoices":         "list_voices",
	"VoiceCatalog/ListVoiceCatalog":             "list_voice_catalog",
	"VoiceCatalog/SetVoiceCuration":             "curate_voices",
	"VoiceCatalog/SyncVoiceCatalog":             "sync_voice_catalog",
	"Usage/GetUsage":                            "get_usage",
	"Usage/ListMemberBudgets":                   "list_member_budgets",
	"Usage/SetMemberBudget":                     "set_member_budget",
	"Usage/ClearMemberBudget":                   "clear_member_budget",
	"UsageAdmin/GetUsageAllowance":              "get_usage_allowance",
	"UsageAdmin/SetUsageAllowance":              "set_usage_allowance",
	"UsageAdmin/SuspendUsageAllowance":          "suspend_usage_allowance",
	"PlanAdmin/ListPlans":                       "list_plans",
	"PlanAdmin/GetPlan":                         "get_plan",
	"PlanAdmin/CreatePlan":                      "create_plan",
	"PlanAdmin/UpdatePlan":                      "update_plan",
	"PlanAdmin/PublishPlan":                     "publish_plan",
	"PlanAdmin/ArchivePlan":                     "archive_plan",
	"PlanAdmin/CreatePlanVersion":               "create_plan_version",
	"Billing/GetPlanPage":                       "get_plan_page",
	"Billing/ListInvoices":                      "list_invoices",
	"Billing/ExportFocus":                       "export_focus",
	"Billing/Subscribe":                         "subscribe_plan",
	"Billing/ChangePlan":                        "change_plan",
	"Billing/CancelSubscription":                "cancel_subscription",
}

type modelRefInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	ModelID   string `json:"model_id" jsonschema:"the model ID"`
}

// modelChangeInput names a model and, for a change of it, the version the caller saw or force. Without either, the tool
// reads the model first and builds the change on that version.
type modelChangeInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	ModelID         string `json:"model_id" jsonschema:"the model ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"the version of the model the change was decided on (its version field); a model that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool   `json:"force,omitempty" jsonschema:"store the change on top of the model as it is now, whatever its version; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
}

type listModelsInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"also list archived models"`
	Query           string `json:"query,omitempty" jsonschema:"matches the name, the provider or the provider's model id, ignoring case"`
	PageSize        int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken       string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy         string `json:"order_by,omitempty" jsonschema:"fields name, provider, updated_at, created_at; each with asc or desc, comma separated; name when empty"`
}

// modelSpecInput carries the fields of the ModelSpec message; there is no credential among them.
type modelSpecInput struct {
	Name            string            `json:"name" jsonschema:"the model name, unique within the account, up to 64 characters"`
	ModelType       string            `json:"model_type,omitempty" jsonschema:"chat, embedding or image; chat when empty"`
	Provider        string            `json:"provider" jsonschema:"openai, azure, anthropic, google, aws, huggingface, cohere or ollama; ollama goes with auth_strategy none"`
	ProviderModelID string            `json:"provider_model_id" jsonschema:"the provider model identifier, for example gpt-4.1"`
	AuthStrategy    string            `json:"auth_strategy" jsonschema:"api_key, iam, service_account, oauth or none; none goes with provider ollama only and takes no credential"`
	AuthConfig      map[string]any    `json:"auth_config,omitempty" jsonschema:"non-secret settings such as a base URL or a deployment name"`
	Labels          map[string]string `json:"labels,omitempty" jsonschema:"free labels"`
	ContextWindow   *int32            `json:"context_window,omitempty" jsonschema:"the context window in tokens"`
	MaxOutputTokens *int32            `json:"max_output_tokens,omitempty" jsonschema:"the largest output in tokens"`
	Capabilities    []string          `json:"capabilities,omitempty" jsonschema:"vision, image_generation, function_calling, streaming, reasoning, caching, structured_output, schema, tool_choice, computer_use, assistant_prefill or pdf"`
}

type createModelInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	modelSpecInput
}

// updateModelInput names only what changes. A field that is left out keeps its stored value; the REST body is a full
// spec, so the tool reads the model first and sends the merged result.
type updateModelInput struct {
	AccountID       string            `json:"account_id" jsonschema:"the account ID"`
	ModelID         string            `json:"model_id" jsonschema:"the model ID"`
	ExpectedVersion *int32            `json:"expected_version,omitempty" jsonschema:"the version of the model the change was decided on (its version field); a model that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool              `json:"force,omitempty" jsonschema:"store the change on top of the model as it is now, whatever its version; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
	Name            *string           `json:"name,omitempty" jsonschema:"a new name, unique within the account"`
	ModelType       *string           `json:"model_type,omitempty" jsonschema:"chat, embedding or image"`
	Provider        *string           `json:"provider,omitempty" jsonschema:"openai, azure, anthropic, google, aws, huggingface, cohere or ollama; ollama goes with auth_strategy none"`
	ProviderModelID *string           `json:"provider_model_id,omitempty" jsonschema:"the provider model identifier"`
	AuthStrategy    *string           `json:"auth_strategy,omitempty" jsonschema:"api_key, iam, service_account, oauth or none; none goes with provider ollama only and takes no credential"`
	AuthConfig      map[string]any    `json:"auth_config,omitempty" jsonschema:"replaces the non-secret settings"`
	Labels          map[string]string `json:"labels,omitempty" jsonschema:"replaces the labels; an empty object clears them"`
	ContextWindow   *int32            `json:"context_window,omitempty" jsonschema:"the context window in tokens; 0 clears the limit"`
	MaxOutputTokens *int32            `json:"max_output_tokens,omitempty" jsonschema:"the largest output in tokens; 0 clears the limit"`
	Capabilities    []string          `json:"capabilities,omitempty" jsonschema:"replaces the capabilities; an empty list clears them"`
}

// merge overlays what the caller named on the stored model.
func (in updateModelInput) merge(stored *controlplanev1.Model) (*controlplanev1.ModelSpec, error) {
	spec := &controlplanev1.ModelSpec{
		Name: stored.GetName(), ModelType: stored.GetModelType(), Provider: stored.GetProvider(), ProviderModelId: stored.GetProviderModelId(),
		AuthStrategy: stored.GetAuthStrategy(), AuthConfig: stored.GetAuthConfig(), Labels: stored.GetLabels(),
		ContextWindow: stored.ContextWindow, MaxOutputTokens: stored.MaxOutputTokens, Capabilities: stored.GetCapabilities(),
	}
	for _, field := range []struct {
		given *string
		into  *string
	}{
		{in.Name, &spec.Name},
		{in.ModelType, &spec.ModelType},
		{in.Provider, &spec.Provider},
		{in.ProviderModelID, &spec.ProviderModelId},
		{in.AuthStrategy, &spec.AuthStrategy},
	} {
		if field.given != nil {
			*field.into = *field.given
		}
	}
	if in.AuthConfig != nil {
		cfg, err := structpb.NewStruct(in.AuthConfig)
		if err != nil {
			return nil, fmt.Errorf("auth_config is not a JSON object: %w", err)
		}
		spec.AuthConfig = cfg
	}
	if in.Labels != nil {
		spec.Labels = in.Labels
	}
	if in.Capabilities != nil {
		spec.Capabilities = in.Capabilities
	}
	// 0 is not a limit: it clears it.
	for _, limit := range []struct {
		given *int32
		into  **int32
	}{{in.ContextWindow, &spec.ContextWindow}, {in.MaxOutputTokens, &spec.MaxOutputTokens}} {
		switch {
		case limit.given == nil:
		case *limit.given == 0:
			*limit.into = nil
		default:
			*limit.into = limit.given
		}
	}
	return spec, nil
}

func (in modelSpecInput) proto() (*controlplanev1.ModelSpec, error) {
	cfg, err := structpb.NewStruct(in.AuthConfig)
	if err != nil {
		return nil, fmt.Errorf("auth_config is not a JSON object: %w", err)
	}
	return &controlplanev1.ModelSpec{
		Name: in.Name, ModelType: in.ModelType, Provider: in.Provider, ProviderModelId: in.ProviderModelID,
		AuthStrategy: in.AuthStrategy, AuthConfig: cfg, Labels: in.Labels, ContextWindow: in.ContextWindow,
		MaxOutputTokens: in.MaxOutputTokens, Capabilities: in.Capabilities,
	}, nil
}

// versionOf is the version a change names: the one given, or when neither it nor force is given the one the model has
// right now, read here, so that the change is built on what the tool saw.
func versionOf(ctx context.Context, c controlplanev1.ModelsClient, in modelChangeInput) (expected *int32, err error) {
	if in.ExpectedVersion != nil || in.Force {
		return in.ExpectedVersion, nil
	}
	stored, err := c.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: in.AccountID, ModelId: in.ModelID})
	if err != nil {
		return nil, err
	}
	version := stored.GetVersion()
	return &version, nil
}

func addModelTools(server *mcp.Server, client controlplanev1.ModelsClient, logger *slog.Logger) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	add(server, client, logger, AuthoringToolForMethod["Models/ListModels"], "List the AI models of an account, a page at a time (next_page_token continues, total_size counts them all). A model reports its secret_ref and whether a credential is stored, never the credential.", readOnly,
		func(ctx context.Context, c controlplanev1.ModelsClient, in listModelsInput) (*controlplanev1.ListModelsResponse, error) {
			return c.ListModels(ctx, &controlplanev1.ListModelsRequest{AccountId: in.AccountID, IncludeArchived: in.IncludeArchived, Query: in.Query, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, AuthoringToolForMethod["Models/GetModel"], "Show one AI model of an account, with its version, which a change must name.", readOnly,
		func(ctx context.Context, c controlplanev1.ModelsClient, in modelRefInput) (*controlplanev1.Model, error) {
			return c.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: in.AccountID, ModelId: in.ModelID})
		})
	add(server, client, logger, AuthoringToolForMethod["Models/CreateModel"], "Create an AI model in an account. It takes no credential: afterwards call set_model_credential to get a one-time link at which a person types it.", nil,
		func(ctx context.Context, c controlplanev1.ModelsClient, in createModelInput) (*controlplanev1.Model, error) {
			spec, err := in.proto()
			if err != nil {
				return nil, err
			}
			return c.CreateModel(ctx, &controlplanev1.CreateModelRequest{AccountId: in.AccountID, Spec: spec})
		})
	add(server, client, logger, AuthoringToolForMethod["Models/UpdateModel"], "Change an AI model. Name only the fields that change; the others keep their stored values. A change of the provider, model, auth, limits or capabilities stores a new version. The change names the version it was built on (the one just read unless expected_version is given); a model that has moved on is refused with VERSION_CONFLICT.", nil,
		func(ctx context.Context, c controlplanev1.ModelsClient, in updateModelInput) (*controlplanev1.Model, error) {
			stored, err := c.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: in.AccountID, ModelId: in.ModelID})
			if err != nil {
				return nil, err
			}
			spec, err := in.merge(stored)
			if err != nil {
				return nil, err
			}
			expected := in.ExpectedVersion
			if expected == nil && !in.Force {
				version := stored.GetVersion()
				expected = &version
			}
			return c.UpdateModel(ctx, &controlplanev1.UpdateModelRequest{AccountId: in.AccountID, ModelId: in.ModelID, Spec: spec, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, AuthoringToolForMethod["Models/ArchiveModel"], "Archive an AI model so that it is no longer offered. Nothing is deleted.", nil,
		func(ctx context.Context, c controlplanev1.ModelsClient, in modelChangeInput) (*controlplanev1.Model, error) {
			expected, err := versionOf(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return c.ArchiveModel(ctx, &controlplanev1.ArchiveModelRequest{AccountId: in.AccountID, ModelId: in.ModelID, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, AuthoringToolForMethod["Models/UnarchiveModel"], "Make an archived AI model available again.", nil,
		func(ctx context.Context, c controlplanev1.ModelsClient, in modelChangeInput) (*controlplanev1.Model, error) {
			expected, err := versionOf(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return c.UnarchiveModel(ctx, &controlplanev1.UnarchiveModelRequest{AccountId: in.AccountID, ModelId: in.ModelID, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, AuthoringToolForMethod["Models/DeleteModel"], "Delete an AI model, all its versions and its credential. This cannot be undone, and it is refused while an agent release uses the model; archive it instead to keep it.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.ModelsClient, in modelChangeInput) (*emptypb.Empty, error) {
			expected, err := versionOf(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return c.DeleteModel(ctx, &controlplanev1.DeleteModelRequest{AccountId: in.AccountID, ModelId: in.ModelID, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, AuthoringToolForMethod["Models/CreateModelCredentialLink"],
		"Set or rotate a model's credential. This tool never takes the credential, and neither does any other: the value must not pass through you. It returns the model's secret reference and a one-time link, valid for a few minutes, at which a person types the credential into a form. Give the link to the person who holds the credential and do not open it yourself. Using it stores the value in the secret store; the model, its versions and its releases do not change. A model with auth_strategy none (provider ollama) takes no credential and the call is refused for it.", nil,
		func(ctx context.Context, c controlplanev1.ModelsClient, in modelRefInput) (*controlplanev1.ModelCredentialLink, error) {
			return c.CreateModelCredentialLink(ctx, &controlplanev1.CreateModelCredentialLinkRequest{AccountId: in.AccountID, ModelId: in.ModelID})
		})
}
