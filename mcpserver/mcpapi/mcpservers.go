// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

type listMcpServersInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"also list archived servers"`
	Query           string `json:"query,omitempty" jsonschema:"matches the name or the description, ignoring case"`
	PageSize        int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken       string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy         string `json:"order_by,omitempty" jsonschema:"fields name, updated_at, created_at; each with asc or desc, comma separated; name when empty"`
}

type listMcpToolsInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	ServerID  string `json:"server_id" jsonschema:"the MCP server ID"`
	Query     string `json:"query,omitempty" jsonschema:"matches the name, the title or the description, ignoring case"`
	PageSize  int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy   string `json:"order_by,omitempty" jsonschema:"the field name with asc or desc; name when empty"`
}

type mcpServerRefInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	ServerID  string `json:"server_id" jsonschema:"the MCP server ID"`
}

// mcpServerChangeInput names a server and, for a change of it, the version the caller saw or force. Without either, the
// tool reads the server first and builds the change on that version.
type mcpServerChangeInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	ServerID        string `json:"server_id" jsonschema:"the MCP server ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"the version of the server the change was decided on (its version field); a server that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool   `json:"force,omitempty" jsonschema:"store the change on top of the server as it is now, whatever its version; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
}

type mcpToolRefInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	ToolID    string `json:"tool_id" jsonschema:"the MCP tool ID"`
}

// createMcpServerInput carries the fields of the McpServerSpec message and the optional first binding; there is no
// credential among them.
type createMcpServerInput struct {
	AccountID        string            `json:"account_id" jsonschema:"the account ID"`
	Name             string            `json:"name" jsonschema:"letters, digits, dots, underscores and hyphens, 1 to 64 characters, unique within the account"`
	URL              string            `json:"url" jsonschema:"the address of the MCP server in the first binding; https unless the operator allows http"`
	Environment      string            `json:"environment" jsonschema:"where the first binding applies: dev, stg or prod, or all for the default binding, which applies to every environment without a binding of its own and has one credential for all of them"`
	Title            string            `json:"title,omitempty" jsonschema:"a display title"`
	Description      string            `json:"description,omitempty" jsonschema:"what the server is for"`
	Transport        string            `json:"transport,omitempty" jsonschema:"streamable_http or sse; sse when empty"`
	AuthType         string            `json:"auth_type,omitempty" jsonschema:"none, api_key or basic_auth; none when empty"`
	AuthConfig       map[string]string `json:"auth_config,omitempty" jsonschema:"the part of the authentication that is not secret: header (api_key) or username (basic_auth)"`
	ForwardUserToken bool              `json:"forward_user_token,omitempty" jsonschema:"forward the token of the calling user to the server"`
}

// updateMcpServerInput names only what changes. A field that is left out keeps its stored value; the REST body is a
// full spec, so the tool reads the server first and sends the merged result.
type updateMcpServerInput struct {
	AccountID        string            `json:"account_id" jsonschema:"the account ID"`
	ServerID         string            `json:"server_id" jsonschema:"the MCP server ID"`
	ExpectedVersion  *int32            `json:"expected_version,omitempty" jsonschema:"the version of the server the change was decided on (its version field); a server that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force            bool              `json:"force,omitempty" jsonschema:"store the change on top of the server as it is now, whatever its version; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
	Name             *string           `json:"name,omitempty" jsonschema:"a new name"`
	Title            *string           `json:"title,omitempty" jsonschema:"a new title; an empty string clears it"`
	Description      *string           `json:"description,omitempty" jsonschema:"a new description; an empty string clears it"`
	Transport        *string           `json:"transport,omitempty" jsonschema:"streamable_http or sse"`
	AuthType         *string           `json:"auth_type,omitempty" jsonschema:"none, api_key or basic_auth"`
	AuthConfig       map[string]string `json:"auth_config,omitempty" jsonschema:"replaces the non secret part of the authentication"`
	ForwardUserToken *bool             `json:"forward_user_token,omitempty" jsonschema:"forward the token of the calling user to the server"`
}

func (in createMcpServerInput) initialBinding() *controlplanev1.McpBindingSpec {
	return &controlplanev1.McpBindingSpec{Environment: in.Environment, Url: in.URL}
}

func (in createMcpServerInput) spec() *controlplanev1.McpServerSpec {
	return &controlplanev1.McpServerSpec{
		Name: in.Name, Title: in.Title, Description: in.Description, Transport: in.Transport, AuthType: in.AuthType,
		AuthConfig: in.AuthConfig, ForwardUserToken: in.ForwardUserToken,
	}
}

// merge lays the named fields over the stored server.
func (in updateMcpServerInput) merge(stored *controlplanev1.McpServer) *controlplanev1.McpServerSpec {
	spec := &controlplanev1.McpServerSpec{
		Name: stored.GetName(), Title: stored.GetTitle(), Description: stored.GetDescription(), Transport: stored.GetTransport(),
		AuthType: stored.GetAuthType(), AuthConfig: stored.GetAuthConfig(), ForwardUserToken: stored.GetForwardUserToken(),
	}
	for _, f := range []struct {
		in  *string
		dst *string
	}{
		{in.Name, &spec.Name},
		{in.Title, &spec.Title},
		{in.Description, &spec.Description},
		{in.Transport, &spec.Transport},
		{in.AuthType, &spec.AuthType},
	} {
		if f.in != nil {
			*f.dst = *f.in
		}
	}
	if in.AuthConfig != nil {
		spec.AuthConfig = in.AuthConfig
	}
	if in.ForwardUserToken != nil {
		spec.ForwardUserToken = *in.ForwardUserToken
	}
	return spec
}

// mcpServerEnvInput names a server and the environment whose binding a call goes through.
type mcpServerEnvInput struct {
	AccountID   string `json:"account_id" jsonschema:"the account ID"`
	ServerID    string `json:"server_id" jsonschema:"the MCP server ID"`
	Environment string `json:"environment,omitempty" jsonschema:"dev, stg or prod; dev when empty"`
}

type createMcpBindingInput struct {
	AccountID   string `json:"account_id" jsonschema:"the account ID"`
	ServerID    string `json:"server_id" jsonschema:"the MCP server ID"`
	Environment string `json:"environment" jsonschema:"dev, stg or prod, or all for the default binding, which applies to every environment without a binding of its own and has one credential for all of them"`
	URL         string `json:"url" jsonschema:"the address of the server in this environment; https unless the operator allows http"`
}

// mcpBindingChangeInput names a binding and, for a change of it, the version the caller saw or force. Without either,
// the tool reads the binding first and builds the change on that version.
type mcpBindingChangeInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	ServerID        string `json:"server_id" jsonschema:"the MCP server ID"`
	Environment     string `json:"environment" jsonschema:"dev, stg or prod, or all for the default binding"`
	URL             string `json:"url,omitempty" jsonschema:"the new address; only for update_mcp_binding"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"the version of the binding the change was decided on (its version field); a binding that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool   `json:"force,omitempty" jsonschema:"store the change on top of the binding as it is now, whatever its version; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
}

type callMcpToolInput struct {
	AccountID   string         `json:"account_id" jsonschema:"the account ID"`
	ToolID      string         `json:"tool_id" jsonschema:"the MCP tool ID"`
	Environment string         `json:"environment,omitempty" jsonschema:"the environment whose binding the call goes through: dev, stg or prod; dev when empty"`
	Arguments   map[string]any `json:"arguments,omitempty" jsonschema:"the arguments of the tool, as its input schema describes"`
	Confirm     bool           `json:"confirm,omitempty" jsonschema:"confirm a tool that needs approval; without it such a tool is not run"`
}

// mcpBindingVersionOf is the version a change of a binding names: the one given, or the one the binding has right now.
func mcpBindingVersionOf(ctx context.Context, c controlplanev1.McpServersClient, in mcpBindingChangeInput) (*int32, error) {
	if in.ExpectedVersion != nil || in.Force {
		return in.ExpectedVersion, nil
	}
	stored, err := c.GetMcpBinding(ctx, &controlplanev1.GetMcpBindingRequest{AccountId: in.AccountID, ServerId: in.ServerID, Environment: in.Environment})
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller reads the status of the Control API as it is
	}
	version := stored.GetVersion()
	return &version, nil
}

// mcpServerVersionOf is the version a change names: the one given, or when neither it nor force is given the one the
// server has right now, read here, so that the change is built on what the tool saw.
func mcpServerVersionOf(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerChangeInput) (*int32, error) {
	if in.ExpectedVersion != nil || in.Force {
		return in.ExpectedVersion, nil
	}
	stored, err := c.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: in.AccountID, ServerId: in.ServerID})
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller reads the status of the Control API as it is
	}
	version := stored.GetVersion()
	return &version, nil
}

func addMcpServerTools(server *mcp.Server, client controlplanev1.McpServersClient, logger *slog.Logger) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	name := func(rpc string) string { return AuthoringToolForMethod["McpServers/"+rpc] }
	add(server, client, logger, name("ListMcpServers"), "List the MCP servers of an account with their tool count and the environments they are bound in. Archived servers are left out unless asked for. Health, address and credential state are per binding: see list_mcp_bindings.", readOnly,
		func(ctx context.Context, c controlplanev1.McpServersClient, in listMcpServersInput) (*controlplanev1.ListMcpServersResponse, error) {
			return c.ListMcpServers(ctx, &controlplanev1.ListMcpServersRequest{AccountId: in.AccountID, IncludeArchived: in.IncludeArchived, Query: in.Query, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, name("GetMcpServer"), "Show one MCP server (its contract and catalog), with its version, which a change must name.", readOnly,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerRefInput) (*controlplanev1.McpServer, error) {
			return c.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: in.AccountID, ServerId: in.ServerID})
		})
	add(server, client, logger, name("CreateMcpServer"), "Register an MCP server. It is created with its first binding, which is required: url and environment (dev, stg, prod, or all for the default binding that applies to every environment without a binding of its own). Its tools are discovered with sync_mcp_server_tools through a binding. It takes no credential: for a server that authenticates, call set_mcp_binding_credential afterwards to get a one-time link at which a person types it.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in createMcpServerInput) (*controlplanev1.McpServer, error) {
			return c.CreateMcpServer(ctx, &controlplanev1.CreateMcpServerRequest{AccountId: in.AccountID, Spec: in.spec(), InitialBinding: in.initialBinding()})
		})
	add(server, client, logger, name("UpdateMcpServer"), "Change an MCP server. Name only the fields that change; the others keep their stored values. A change of the transport, authentication or forwarding stores a new version; the address is the binding's, see update_mcp_binding. The change names the version it was built on (the one just read unless expected_version is given); a server that has moved on is refused with VERSION_CONFLICT.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in updateMcpServerInput) (*controlplanev1.McpServer, error) {
			stored, err := c.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: in.AccountID, ServerId: in.ServerID})
			if err != nil {
				return nil, err //nolint:wrapcheck // the caller reads the status of the Control API as it is
			}
			expected := in.ExpectedVersion
			if expected == nil && !in.Force {
				version := stored.GetVersion()
				expected = &version
			}
			return c.UpdateMcpServer(ctx, &controlplanev1.UpdateMcpServerRequest{
				AccountId: in.AccountID, ServerId: in.ServerID, Spec: in.merge(stored), ExpectedVersion: expected, Force: in.Force,
			})
		})
	add(server, client, logger, name("ArchiveMcpServer"), "Retire an MCP server: it is hidden and not called, but skills and agent releases that use its tools keep working.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerChangeInput) (*controlplanev1.McpServer, error) {
			expected, err := mcpServerVersionOf(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return c.ArchiveMcpServer(ctx, &controlplanev1.ArchiveMcpServerRequest{AccountId: in.AccountID, ServerId: in.ServerID, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, name("UnarchiveMcpServer"), "Bring an archived MCP server back.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerChangeInput) (*controlplanev1.McpServer, error) {
			expected, err := mcpServerVersionOf(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return c.UnarchiveMcpServer(ctx, &controlplanev1.UnarchiveMcpServerRequest{AccountId: in.AccountID, ServerId: in.ServerID, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, name("DeleteMcpServer"), "Delete an MCP server with its bindings, tools, records and credentials. This cannot be undone, and it is refused while a skill version allows or an agent release pins one of its tools or a deployment pins a binding; archive it instead to keep it.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerChangeInput) (*emptypb.Empty, error) {
			expected, err := mcpServerVersionOf(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return c.DeleteMcpServer(ctx, &controlplanev1.DeleteMcpServerRequest{AccountId: in.AccountID, ServerId: in.ServerID, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, name("SyncMcpServerTools"), "Ask an MCP server for its tools through its binding in an environment (dev by default) and store them. This calls the server. A tool version is stored only when its definition changed, and the server gets a new version only when its catalog did.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerEnvInput) (*controlplanev1.ListMcpToolsResponse, error) {
			return c.SyncMcpServerTools(ctx, &controlplanev1.SyncMcpServerToolsRequest{AccountId: in.AccountID, ServerId: in.ServerID, Environment: in.Environment})
		})
	add(server, client, logger, name("CheckMcpServerHealth"), "Check whether an MCP server answers through its binding in an environment (dev by default) and record the check. This calls the server. It returns the binding with its health.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerEnvInput) (*controlplanev1.McpBinding, error) {
			return c.CheckMcpServerHealth(ctx, &controlplanev1.CheckMcpServerHealthRequest{AccountId: in.AccountID, ServerId: in.ServerID, Environment: in.Environment})
		})
	add(server, client, logger, name("ListMcpTools"), "List the tools an MCP server offers, as stored by the last sync, a page at a time (next_page_token continues, total_size counts them all).", readOnly,
		func(ctx context.Context, c controlplanev1.McpServersClient, in listMcpToolsInput) (*controlplanev1.ListMcpToolsResponse, error) {
			return c.ListMcpTools(ctx, &controlplanev1.ListMcpToolsRequest{AccountId: in.AccountID, ServerId: in.ServerID, Query: in.Query, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, name("GetMcpTool"), "Show one MCP tool with its schemas and whether it needs approval. Also a tool its server no longer offers, which a skill or an agent release may still use.", readOnly,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpToolRefInput) (*controlplanev1.McpTool, error) {
			return c.GetMcpTool(ctx, &controlplanev1.GetMcpToolRequest{AccountId: in.AccountID, ToolId: in.ToolID})
		})
	add(server, client, logger, name("CallMcpTool"), "Run an MCP tool once as a test. The tool can have an effect. The attempt is stored first; a status of UNKNOWN means the outcome is not known and the tool may have run. A tool that needs approval is not run unless confirm is set.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in callMcpToolInput) (*controlplanev1.McpToolCallAttempt, error) {
			args, err := structpb.NewStruct(in.Arguments)
			if err != nil {
				return nil, err //nolint:wrapcheck // the argument is not a JSON object; the caller reads the message
			}
			return c.CallMcpTool(ctx, &controlplanev1.CallMcpToolRequest{AccountId: in.AccountID, ToolId: in.ToolID, Arguments: args, Confirm: in.Confirm, Environment: in.Environment})
		})
	add(server, client, logger, name("ListMcpBindings"), "List how an MCP server is reached: its bindings (one per environment and possibly a default one for all) with address, health, version and whether a credential is stored, never the credential, and for each environment which binding applies (its own, else the default, else none).", readOnly,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerRefInput) (*controlplanev1.ListMcpBindingsResponse, error) {
			return c.ListMcpBindings(ctx, &controlplanev1.ListMcpBindingsRequest{AccountId: in.AccountID, ServerId: in.ServerID})
		})
	add(server, client, logger, name("GetMcpBinding"), "Show the binding of an MCP server in one environment (dev by default), with its version, which a change must name.", readOnly,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerEnvInput) (*controlplanev1.McpBinding, error) {
			return c.GetMcpBinding(ctx, &controlplanev1.GetMcpBindingRequest{AccountId: in.AccountID, ServerId: in.ServerID, Environment: envOrDev(in.Environment)})
		})
	add(server, client, logger, name("CreateMcpBinding"), "Bind an MCP server in an environment it is not bound in, with the address it has there. It takes no credential: call set_mcp_binding_credential afterwards for a server that authenticates.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in createMcpBindingInput) (*controlplanev1.McpBinding, error) {
			return c.CreateMcpBinding(ctx, &controlplanev1.CreateMcpBindingRequest{
				AccountId: in.AccountID, ServerId: in.ServerID,
				Binding: &controlplanev1.McpBindingSpec{Environment: in.Environment, Url: in.URL},
			})
		})
	add(server, client, logger, name("UpdateMcpBinding"), "Change the address of an MCP server in one environment. This stores a new binding version; a deployment keeps the version it pinned until its agent is rolled out again, so the change reaches an environment through the rollout. The change names the version it was built on (the one just read unless expected_version is given); a binding that has moved on is refused with VERSION_CONFLICT.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpBindingChangeInput) (*controlplanev1.McpBinding, error) {
			expected, err := mcpBindingVersionOf(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return c.UpdateMcpBinding(ctx, &controlplanev1.UpdateMcpBindingRequest{
				AccountId: in.AccountID, ServerId: in.ServerID,
				Environment: in.Environment, Url: in.URL, ExpectedVersion: expected, Force: in.Force,
			})
		})
	add(server, client, logger, name("DeleteMcpBinding"), "Delete the binding of an MCP server in one environment with its versions and its credential. This cannot be undone, and it is refused while a deployment pins one of its versions.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpBindingChangeInput) (*emptypb.Empty, error) {
			expected, err := mcpBindingVersionOf(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return c.DeleteMcpBinding(ctx, &controlplanev1.DeleteMcpBindingRequest{
				AccountId: in.AccountID, ServerId: in.ServerID,
				Environment: in.Environment, ExpectedVersion: expected, Force: in.Force,
			})
		})
	add(server, client, logger, name("CreateMcpBindingCredentialLink"),
		"Set or rotate the credential of an MCP server in one environment (dev by default). This tool never takes the credential, and neither does any other: the value must not pass through you. It returns the binding's secret reference and a one-time link, valid for a few minutes, at which a person types the credential into a form. Give the link to the person who holds the credential and do not open it yourself. Using it stores the value in the secret store; the binding, its versions and the releases do not change.", nil,
		func(ctx context.Context, c controlplanev1.McpServersClient, in mcpServerEnvInput) (*controlplanev1.McpBindingCredentialLink, error) {
			return c.CreateMcpBindingCredentialLink(ctx, &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: in.AccountID, ServerId: in.ServerID, Environment: envOrDev(in.Environment)})
		})
}

func envOrDev(environment string) string {
	if environment == "" {
		return "dev"
	}
	return environment
}
