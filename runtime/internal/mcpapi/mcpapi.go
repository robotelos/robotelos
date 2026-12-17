// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpapi serves the Control API to MCP clients over streamable HTTP.
//
// It is an adapter, not a second implementation: every tool forwards the
// caller's own bearer token to the native gRPC API, which authenticates and
// authorizes the request exactly as it does for any other client. The HTTP
// layer only verifies the token early (go-oidc, through bearerauth) so that
// unauthenticated clients get the RFC 9728 challenge MCP clients rely on to
// find the authorization server.
package mcpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/internal/platform/oidcverify"
	"github.com/robotelos/robotelos/internal/version"
)

// ToolForMethod maps every RPC of the Accounts service to its MCP tool. The
// parity test fails when an RPC is missing here or a tool is not registered, so
// an operation cannot ship without its MCP surface.
var ToolForMethod = map[string]string{
	"GetCurrentUser":          "get_current_user",
	"SetActiveAccount":        "set_active_account",
	"ListAccounts":            "list_accounts",
	"CreateAccount":           "create_account",
	"GetAccountMembers":       "get_account_members",
	"CreateAccountInvitation": "create_account_invitation",
	"RevokeAccountInvitation": "revoke_account_invitation",
	"GetInvitation":           "get_invitation",
	"AcceptInvitation":        "accept_invitation",
	"IssueConversationToken":  "issue_conversation_token",
	"IssueApiToken":           "issue_api_token",
	"UpdatePersonalAccount":   "update_personal_account",
	"DeletePersonalAccount":   "delete_personal_account",
}

// ModelToolForMethod maps every RPC of the Models service to its MCP tool, under
// the same parity rule as ToolForMethod.
var ModelToolForMethod = map[string]string{
	"ListModels":     "list_models",
	"GetModel":       "get_model",
	"CreateModel":    "create_model",
	"UpdateModel":    "update_model",
	"ArchiveModel":   "archive_model",
	"UnarchiveModel": "unarchive_model",
	"DeleteModel":    "delete_model",
}

// TokenVerifier checks an access token without touching the database.
type TokenVerifier interface {
	Verify(ctx context.Context, raw string) (oidcverify.Identity, error)
}

// Config wires the MCP endpoint to the Control API and the authorization server.
type Config struct {
	Client controlplanev1.AccountsClient
	// Models is optional. Without it no model tools are offered. Every authoring service gets a client here and its
	// tools in newServer; the parity test fails for one that does not.
	Models  controlplanev1.ModelsClient
	Prompts controlplanev1.PromptsClient
	Skills  controlplanev1.SkillsClient
	// McpServers is offered like the others.
	McpServers controlplanev1.McpServersClient
	Personas   controlplanev1.PersonasClient
	MockUsers  controlplanev1.MockUsersClient
	Channels   controlplanev1.ChannelsClient
	// Voices is optional. Without it no voice catalog tools are offered.
	Voices controlplanev1.VoiceCatalogClient
	// Usage is optional. Without it the get_usage tool is not offered.
	Usage controlplanev1.UsageClient
	// UsageAdmin is optional. Without it the allowance tools for platform administrators are not offered.
	UsageAdmin controlplanev1.UsageAdminClient
	// Plans is optional. Without it the plan catalog tools for platform administrators are not offered.
	Plans controlplanev1.PlanAdminClient
	// Billing is optional. Without it the plan page and plan change tools are not offered.
	Billing controlplanev1.BillingClient
	// Agents is the agents service of the Control API: the same one the pages and the CLI use.
	Agents controlplanev1.AgentsClient
	// Rollouts is optional. Without it no rollout tool (revoke_agent_rollout) is offered.
	Rollouts controlplanev1.AgentRolloutsClient
	// Secrets is optional. Without it no secret tools (get_secret, revoke_secret) are offered. No tool hands out an intake
	// grant: a value is never entered over MCP.
	Secrets  controlplanev1.SecretsClient
	Verifier TokenVerifier
	// PublicURL is the externally visible origin of this server, for example
	// https://mcp.example.com. The MCP endpoint is PublicURL + "/mcp".
	PublicURL string
	// AuthorizationServer is the issuer URL clients are told to authenticate with.
	AuthorizationServer string
	Logger              *slog.Logger
}

const (
	endpointPath = "/mcp"
	metadataPath = "/.well-known/oauth-protected-resource"
)

// NewHandler returns the MCP endpoint and its protected-resource metadata.
func NewHandler(cfg Config) (http.Handler, error) {
	if cfg.Client == nil || cfg.Verifier == nil {
		return nil, errors.New("a Control API client and a token verifier are required")
	}
	base, err := url.Parse(strings.TrimSpace(cfg.PublicURL))
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" {
		return nil, errors.New("the public URL must be an absolute http(s) URL")
	}
	if strings.TrimSpace(cfg.AuthorizationServer) == "" {
		return nil, errors.New("the authorization server issuer is required")
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	publicURL := strings.TrimRight(base.String(), "/")

	server := newServer(cfg.Client, cfg.Models, cfg.Prompts, cfg.Skills, cfg.McpServers, cfg.Agents, cfg.Personas, cfg.MockUsers, cfg.Channels, cfg.Voices, cfg.Rollouts, cfg.Usage, cfg.UsageAdmin, cfg.Plans, cfg.Billing, cfg.Secrets, logger)
	// Stateless: every request carries its own token, so no session can be
	// replayed by someone else and no per-session state has to be stored.
	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, Logger: logger})
	verify := func(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
		identity, err := cfg.Verifier.Verify(ctx, raw)
		switch {
		case errors.Is(err, oidcverify.ErrInvalidToken), errors.Is(err, oidcverify.ErrEmailNotVerified):
			return nil, auth.ErrInvalidToken
		case err != nil:
			logger.Error("verify MCP bearer token", "error", err)
			return nil, errors.New("token verification failed")
		}
		return &auth.TokenInfo{Expiration: identity.ExpiresAt, UserID: identity.Subject, Scopes: identity.Scopes}, nil
	}
	protected := auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: publicURL + metadataPath + endpointPath,
	})(streamable)
	metadata := auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               publicURL + endpointPath,
		AuthorizationServers:   []string{cfg.AuthorizationServer},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "Robotelos Control API",
	})
	mux := http.NewServeMux()
	mux.Handle(endpointPath, protected)
	mux.Handle(metadataPath, metadata)
	mux.Handle(metadataPath+endpointPath, metadata)
	return mux, nil
}

type noInput struct{}

// apiTokenInput is the request for a token of some scopes.
type apiTokenInput struct {
	AccountID string   `json:"account_id" jsonschema:"the account ID"`
	Scopes    []string `json:"scopes" jsonschema:"the scopes the token carries, each resource:action, for example agents:read"`
}

type conversationTokenInput struct {
	AccountID   string `json:"account_id" jsonschema:"the account ID"`
	Environment string `json:"environment" jsonschema:"the environment of the gateway: dev, stg or prod"`
	FleetID     string `json:"fleet_id,omitempty" jsonschema:"the id of the fleet whose gateway verifies the token; needed when more than one fleet serves the environment"`
}

type accountInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
}

type createAccountInput struct {
	Name string `json:"name" jsonschema:"the name of the new team account"`
	Kind string `json:"kind,omitempty" jsonschema:"who uses the workspace's agents: members (the default) or customers; it cannot change later"`
}

type updatePersonalAccountInput struct {
	Name       *string `json:"name,omitempty" jsonschema:"display name for the personal account"`
	PictureURL *string `json:"picture_url,omitempty" jsonschema:"avatar image URL for the personal account"`
}

type deletePersonalAccountInput struct {
	ConfirmEmail string `json:"confirm_email" jsonschema:"must match the signed-in user's email"`
}

type invitationInput struct {
	AccountID   string `json:"account_id" jsonschema:"the account ID"`
	Email       string `json:"email" jsonschema:"the email address to invite"`
	AccountRole string `json:"account_role" jsonschema:"the account role to grant, for example developer"`
}

type revokeInput struct {
	AccountID    string `json:"account_id" jsonschema:"the account ID"`
	InvitationID string `json:"invitation_id" jsonschema:"the pending invitation ID"`
}

type tokenInput struct {
	Token string `json:"token" jsonschema:"the invitation token from the invitation link"`
}

func newServer(client controlplanev1.AccountsClient, models controlplanev1.ModelsClient, prompts controlplanev1.PromptsClient, skills controlplanev1.SkillsClient, mcpServers controlplanev1.McpServersClient, agents controlplanev1.AgentsClient, personas controlplanev1.PersonasClient, mockUsers controlplanev1.MockUsersClient, channels controlplanev1.ChannelsClient, voices controlplanev1.VoiceCatalogClient, rollouts controlplanev1.AgentRolloutsClient, usage controlplanev1.UsageClient, usageAdmin controlplanev1.UsageAdminClient, plans controlplanev1.PlanAdminClient, billing controlplanev1.BillingClient, secrets controlplanev1.SecretsClient, logger *slog.Logger) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "robotelos", Version: version.Get().Version}, &mcp.ServerOptions{
		Instructions: "Robotelos account and project management. Every tool acts as the signed-in user.",
	})
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	add(server, client, logger, "get_current_user", "Show the signed-in user and their active account.", readOnly,
		func(ctx context.Context, c controlplanev1.AccountsClient, _ noInput) (*controlplanev1.CurrentUser, error) {
			return c.GetCurrentUser(ctx, &controlplanev1.GetCurrentUserRequest{})
		})
	add(server, client, logger, "set_active_account", "Select the signed-in user's active account. The user must be a member.", nil,
		func(ctx context.Context, c controlplanev1.AccountsClient, in accountInput) (*controlplanev1.SetActiveAccountResponse, error) {
			return c.SetActiveAccount(ctx, &controlplanev1.SetActiveAccountRequest{AccountId: in.AccountID})
		})
	add(server, client, logger, "list_accounts", "List the accounts the signed-in user belongs to.", readOnly,
		func(ctx context.Context, c controlplanev1.AccountsClient, _ noInput) (*controlplanev1.ListAccountsResponse, error) {
			return c.ListAccounts(ctx, &controlplanev1.ListAccountsRequest{})
		})
	add(server, client, logger, "create_account", "Create a team account owned by the signed-in user.", nil,
		func(ctx context.Context, c controlplanev1.AccountsClient, in createAccountInput) (*controlplanev1.Account, error) {
			return c.CreateAccount(ctx, &controlplanev1.CreateAccountRequest{Name: in.Name, Kind: in.Kind})
		})
	add(server, client, logger, "update_personal_account", "Update the signed-in user's personal account name and/or avatar URL.", nil,
		func(ctx context.Context, c controlplanev1.AccountsClient, in updatePersonalAccountInput) (*controlplanev1.Account, error) {
			if in.Name == nil && in.PictureURL == nil {
				return nil, status.Error(codes.InvalidArgument, "at least one of name or picture_url is required")
			}
			request := &controlplanev1.UpdatePersonalAccountRequest{}
			if in.Name != nil {
				request.Name = in.Name
			}
			if in.PictureURL != nil {
				request.PictureUrl = in.PictureURL
			}
			return c.UpdatePersonalAccount(ctx, request)
		})
	destructive := true
	add(server, client, logger, "delete_personal_account", "Delete the signed-in user's Robotelos identity after email confirmation.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.AccountsClient, in deletePersonalAccountInput) (*emptypb.Empty, error) {
			return c.DeletePersonalAccount(ctx, &controlplanev1.DeletePersonalAccountRequest{ConfirmEmail: in.ConfirmEmail})
		})
	add(server, client, logger, "get_account_members", "List the members of an account and, for those who may manage invitations, its pending invitations.", readOnly,
		func(ctx context.Context, c controlplanev1.AccountsClient, in accountInput) (*controlplanev1.AccountMembers, error) {
			return c.GetAccountMembers(ctx, &controlplanev1.GetAccountMembersRequest{AccountId: in.AccountID})
		})
	add(server, client, logger, "create_account_invitation", "Invite someone to an account. The result contains the one-time invitation token: treat it as a secret and hand it only to the invitee.", nil,
		func(ctx context.Context, c controlplanev1.AccountsClient, in invitationInput) (*controlplanev1.CreateAccountInvitationResponse, error) {
			return c.CreateAccountInvitation(ctx, &controlplanev1.CreateAccountInvitationRequest{AccountId: in.AccountID, Email: in.Email, AccountRole: in.AccountRole})
		})
	add(server, client, logger, "revoke_account_invitation", "Revoke a pending invitation.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.AccountsClient, in revokeInput) (*controlplanev1.RevokeAccountInvitationResponse, error) {
			return c.RevokeAccountInvitation(ctx, &controlplanev1.RevokeAccountInvitationRequest{AccountId: in.AccountID, InvitationId: in.InvitationID})
		})
	add(server, client, logger, "get_invitation", "Preview an invitation by its token without accepting it.", readOnly,
		func(ctx context.Context, c controlplanev1.AccountsClient, in tokenInput) (*controlplanev1.AccountInvitation, error) {
			return c.GetInvitation(ctx, &controlplanev1.GetInvitationRequest{Token: in.Token})
		})
	add(server, client, logger, "accept_invitation", "Accept an invitation as the signed-in user. The invitation must have been sent to the user's email address.", nil,
		func(ctx context.Context, c controlplanev1.AccountsClient, in tokenInput) (*controlplanev1.Account, error) {
			return c.AcceptInvitation(ctx, &controlplanev1.AcceptInvitationRequest{Token: in.Token})
		})
	add(server, client, logger, "issue_conversation_token", "Issue a short-lived bearer credential for the conversation gateway of one environment (dev, stg or prod) of one fleet; the fleet may be left out when only one fleet of the account serves the environment. The result is a secret: never repeat it in messages or logs.", nil,
		func(ctx context.Context, c controlplanev1.AccountsClient, in conversationTokenInput) (*controlplanev1.ConversationToken, error) {
			return c.IssueConversationToken(ctx, &controlplanev1.IssueConversationTokenRequest{AccountId: in.AccountID, Environment: in.Environment, FleetId: in.FleetID})
		})
	add(server, client, logger, "issue_api_token", "Issue a short-lived token for the Control API itself, with only the scopes asked for (resource:action, for example agents:read; no wildcard). The result is a secret: never repeat it in messages or logs.", nil,
		func(ctx context.Context, c controlplanev1.AccountsClient, in apiTokenInput) (*controlplanev1.ApiToken, error) {
			return c.IssueApiToken(ctx, &controlplanev1.IssueApiTokenRequest{AccountId: in.AccountID, Scopes: in.Scopes})
		})
	if models != nil {
		addModelTools(server, models, logger)
	}
	if prompts != nil {
		addPromptTools(server, prompts, logger)
	}
	if skills != nil {
		addSkillTools(server, skills, logger)
	}
	if mcpServers != nil {
		addMcpServerTools(server, mcpServers, logger)
	}
	if agents != nil {
		addAgentTools(server, agents, logger)
	}
	if personas != nil {
		addPersonaTools(server, personas, logger)
	}
	if mockUsers != nil {
		addMockUserTools(server, mockUsers, logger)
	}
	if channels != nil {
		addChannelTools(server, channels, logger)
	}
	if voices != nil {
		addVoiceCatalogTools(server, voices, logger)
	}
	if rollouts != nil {
		addRolloutTools(server, rollouts, logger)
	}
	if usage != nil {
		addUsageTools(server, usage, logger)
	}
	if usageAdmin != nil {
		addUsageAdminTools(server, usageAdmin, logger)
	}
	if plans != nil {
		addPlanAdminTools(server, plans, logger)
	}
	if billing != nil {
		addBillingTools(server, billing, logger)
	}
	if secrets != nil {
		addSecretTools(server, secrets, logger)
	}
	return server
}

// add registers one tool that calls one RPC as the caller.
func add[C, In any, Out proto.Message](server *mcp.Server, client C, logger *slog.Logger, name, description string, annotations *mcp.ToolAnnotations, call func(context.Context, C, In) (Out, error)) {
	mcp.AddTool(server, &mcp.Tool{Name: name, Description: description, Annotations: annotations},
		func(ctx context.Context, request *mcp.CallToolRequest, input In) (*mcp.CallToolResult, map[string]any, error) {
			if request == nil || request.Extra == nil || request.Extra.Header.Get("Authorization") == "" {
				return toolError(status.Error(codes.Unauthenticated, "authentication required"), logger), nil, nil
			}
			if err := scopeAllows(annotations, request.Extra.TokenInfo); err != nil {
				return toolError(err, logger), nil, nil
			}
			ctx = metadata.AppendToOutgoingContext(ctx, "authorization", request.Extra.Header.Get("Authorization"))
			response, err := call(ctx, client, input)
			if err != nil {
				return toolError(err, logger), nil, nil
			}
			// Same JSON shape as the REST gateway, so every surface documents one contract.
			raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(response)
			if err != nil {
				return nil, nil, fmt.Errorf("encode %s result: %w", name, err)
			}
			var output map[string]any
			if err := json.Unmarshal(raw, &output); err != nil {
				return nil, nil, fmt.Errorf("decode %s result: %w", name, err)
			}
			return nil, output, nil
		})
}

// toolError reports a Control API failure to the model. gRPC status messages
// are written for callers; anything else is logged and replaced.
func toolError(err error, logger *slog.Logger) *mcp.CallToolResult {
	st, ok := status.FromError(err)
	text := fmt.Sprintf("%s: %s", st.Code(), st.Message())
	if !ok {
		logger.Error("Control API call failed", "error", err)
		text = "Unavailable: the Control API could not be reached"
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// The scopes of an MCP client. A client that registered itself is given mcp:read only, until a platform administrator
// trusts it, which adds mcp:write; mcp:write includes reading.
const (
	scopeRead  = "mcp:read"
	scopeWrite = "mcp:write"
)

// scopeAllows says whether the client behind the token may call the tool. A tool that carries the read-only hint needs
// mcp:read or mcp:write, any other tool needs mcp:write. What the person may do is the Control API's to decide as
// before; this limits what the client may do for them.
func scopeAllows(annotations *mcp.ToolAnnotations, info *auth.TokenInfo) error {
	var scopes []string
	if info != nil {
		scopes = info.Scopes
	}
	canWrite := slices.Contains(scopes, scopeWrite)
	canRead := canWrite || slices.Contains(scopes, scopeRead)
	switch {
	case annotations != nil && annotations.ReadOnlyHint && canRead:
		return nil
	case canWrite:
		return nil
	case canRead:
		return status.Error(codes.PermissionDenied, "this client may only read: its token has the scope mcp:read and not mcp:write. A platform administrator can trust the client to let it change things.")
	default:
		return status.Error(codes.PermissionDenied, "this client's token has neither the scope mcp:read nor mcp:write")
	}
}
