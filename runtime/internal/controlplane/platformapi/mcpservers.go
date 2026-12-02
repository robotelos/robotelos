// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"errors"
	"log/slog"
	"strconv"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/mcpservers"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

type mcpServersServer struct {
	controlplanev1.UnimplementedMcpServersServer
	svc   *mcpservers.Service
	links CredentialLinks
	pages *page.Codec
	log   *slog.Logger
}

// mcpStatus maps what the client of MCP servers reports to a status before the general mapping: the messages of the
// mcpclient package are written for the caller and keep secrets out, so they are passed on as they are.
func mcpStatus(ctx context.Context, log *slog.Logger, op string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mcpclient.ErrBlockedAddress), errors.Is(err, mcpclient.ErrInvalidURL), errors.Is(err, mcpclient.ErrUnauthorized),
		errors.Is(err, mcpclient.ErrRefused), errors.Is(err, mcpclient.ErrResponseTooLarge), errors.Is(err, mcpclient.ErrTooManyTools):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, mcpclient.ErrTimeout):
		return status.Error(codes.DeadlineExceeded, mcpclient.ErrTimeout.Error())
	case errors.Is(err, mcpclient.ErrUnreachable):
		return status.Error(codes.Unavailable, mcpclient.ErrUnreachable.Error())
	}
	return toStatus(ctx, log, op, err)
}

func mcpSpecFromProto(s *controlplanev1.McpServerSpec) mcpservers.Spec {
	if s == nil {
		return mcpservers.Spec{}
	}
	return mcpservers.Spec{
		Name: s.GetName(), Title: s.GetTitle(), Description: s.GetDescription(), Transport: s.GetTransport(),
		AuthType: s.GetAuthType(), AuthConfig: s.GetAuthConfig(), ForwardUserToken: s.GetForwardUserToken(),
	}
}

func mcpBindingSpecFromProto(b *controlplanev1.McpBindingSpec) mcpservers.BindingSpec {
	return mcpservers.BindingSpec{Environment: b.GetEnvironment(), URL: b.GetUrl()}
}

func mcpServerToProto(s mcpservers.Server) *controlplanev1.McpServer {
	return &controlplanev1.McpServer{
		Id: s.ID, Name: s.Name, Title: s.Title, Description: s.Description, Transport: s.Transport, AuthType: s.AuthType,
		AuthConfig: s.AuthConfig, ForwardUserToken: s.ForwardUserToken, Version: s.Version, ToolCount: s.ToolCount,
		ArchivedAt: tpbPtr(s.ArchivedAt), LastSyncedAt: tpbPtr(s.LastSyncedAt), CreatedAt: tpb(s.CreatedAt), UpdatedAt: tpb(s.UpdatedAt),
		VersionId: s.VersionID, Environments: s.Environments,
	}
}

func mcpBindingToProto(b mcpservers.Binding) *controlplanev1.McpBinding {
	return &controlplanev1.McpBinding{
		Id: b.ID, ServerId: b.ServerID, Environment: b.Environment, Url: b.URL, SecretRef: b.SecretRef, HasCredential: b.HasCredential,
		Status: b.Status, HealthPercentage: b.HealthPercentage, Version: b.Version, VersionId: b.VersionID,
		CreatedAt: tpb(b.CreatedAt), UpdatedAt: tpb(b.UpdatedAt),
	}
}

func mcpToolToProto(t mcpservers.Tool) *controlplanev1.McpTool {
	return &controlplanev1.McpTool{
		Id: t.ID, ServerId: t.ServerID, Name: t.Name, Title: t.Title, Description: t.Description,
		InputSchema: structOf(t.InputSchema), OutputSchema: structOf(t.OutputSchema), Annotations: structOf(t.Annotations),
		NeedsApproval: t.NeedsApproval, NeedsAuth: t.NeedsAuth, Version: t.Version, VersionId: t.VersionID,
		ServerName: t.ServerName, RemovedAt: tpbPtr(t.RemovedAt),
	}
}

func mcpToolsToProto(tools []mcpservers.Tool) *controlplanev1.ListMcpToolsResponse {
	out := &controlplanev1.ListMcpToolsResponse{Tools: make([]*controlplanev1.McpTool, 0, len(tools))}
	for _, t := range tools {
		out.Tools = append(out.Tools, mcpToolToProto(t))
	}
	return out
}

// mcpOptions turns the lock of a request into the options of the service. The request rules guarantee that one of the
// two is given; a caller inside the service may give neither.
func mcpOptions(expected *int32, force bool) []mcpservers.Option {
	var opts []mcpservers.Option
	if expected != nil {
		opts = append(opts, mcpservers.ExpectVersion(*expected))
	}
	if force {
		opts = append(opts, mcpservers.Force())
	}
	return opts
}

func (s *mcpServersServer) ListMcpServers(ctx context.Context, r *controlplanev1.ListMcpServersRequest) (*controlplanev1.ListMcpServersResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, mcpservers.PageSpec, pageRequest("mcp-servers", actor,
		[]string{"archived=" + strconv.FormatBool(r.GetIncludeArchived()), "query=" + r.GetQuery()}, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListMcpServers", err)
	}
	list, err := s.svc.List(ctx, actor, mcpservers.ListParams{IncludeArchived: r.GetIncludeArchived(), Query: r.GetQuery(), Page: q})
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "ListMcpServers", err)
	}
	resp := &controlplanev1.ListMcpServersResponse{
		Servers:       make([]*controlplanev1.McpServer, 0, len(list.Servers)),
		NextPageToken: list.NextPageToken, TotalSize: int32(list.Total), //nolint:gosec // a count of rows
	}
	for _, sv := range list.Servers {
		resp.Servers = append(resp.Servers, mcpServerToProto(sv))
	}
	return resp, nil
}

func (s *mcpServersServer) GetMcpServer(ctx context.Context, r *controlplanev1.GetMcpServerRequest) (*controlplanev1.McpServer, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sv, err := s.svc.Get(ctx, actor, r.GetServerId())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "GetMcpServer", err)
	}
	return mcpServerToProto(sv), nil
}

func (s *mcpServersServer) CreateMcpServer(ctx context.Context, r *controlplanev1.CreateMcpServerRequest) (*controlplanev1.McpServer, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	var initial *mcpservers.BindingSpec
	if r.GetInitialBinding() != nil {
		b := mcpBindingSpecFromProto(r.GetInitialBinding())
		initial = &b
	}
	sv, err := s.svc.Create(ctx, actor, mcpSpecFromProto(r.GetSpec()), initial)
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "CreateMcpServer", err)
	}
	return mcpServerToProto(sv), nil
}

func (s *mcpServersServer) UpdateMcpServer(ctx context.Context, r *controlplanev1.UpdateMcpServerRequest) (*controlplanev1.McpServer, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sv, err := s.svc.Update(ctx, actor, r.GetServerId(), mcpSpecFromProto(r.GetSpec()), mcpOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "UpdateMcpServer", err)
	}
	return mcpServerToProto(sv), nil
}

func (s *mcpServersServer) ArchiveMcpServer(ctx context.Context, r *controlplanev1.ArchiveMcpServerRequest) (*controlplanev1.McpServer, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sv, err := s.svc.Archive(ctx, actor, r.GetServerId(), mcpOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "ArchiveMcpServer", err)
	}
	return mcpServerToProto(sv), nil
}

func (s *mcpServersServer) UnarchiveMcpServer(ctx context.Context, r *controlplanev1.UnarchiveMcpServerRequest) (*controlplanev1.McpServer, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sv, err := s.svc.Unarchive(ctx, actor, r.GetServerId(), mcpOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "UnarchiveMcpServer", err)
	}
	return mcpServerToProto(sv), nil
}

func (s *mcpServersServer) DeleteMcpServer(ctx context.Context, r *controlplanev1.DeleteMcpServerRequest) (*emptypb.Empty, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := s.svc.Delete(ctx, actor, r.GetServerId(), mcpOptions(r.ExpectedVersion, r.GetForce())...); err != nil {
		return nil, mcpStatus(ctx, s.log, "DeleteMcpServer", err)
	}
	return &emptypb.Empty{}, nil
}

func (s *mcpServersServer) SyncMcpServerTools(ctx context.Context, r *controlplanev1.SyncMcpServerToolsRequest) (*controlplanev1.ListMcpToolsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	tools, err := s.svc.SyncTools(ctx, actor, r.GetServerId(), r.GetEnvironment())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "SyncMcpServerTools", err)
	}
	return mcpToolsToProto(tools), nil
}

func (s *mcpServersServer) CheckMcpServerHealth(ctx context.Context, r *controlplanev1.CheckMcpServerHealthRequest) (*controlplanev1.McpBinding, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	b, err := s.svc.CheckHealth(ctx, actor, r.GetServerId(), r.GetEnvironment())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "CheckMcpServerHealth", err)
	}
	return mcpBindingToProto(b), nil
}

func (s *mcpServersServer) ListMcpTools(ctx context.Context, r *controlplanev1.ListMcpToolsRequest) (*controlplanev1.ListMcpToolsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, mcpservers.ToolPageSpec, pageRequest("mcp-tools:"+r.GetServerId(), actor,
		[]string{"query=" + r.GetQuery()}, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListMcpTools", err)
	}
	tools, err := s.svc.ListTools(ctx, actor, mcpservers.ToolsParams{ServerID: r.GetServerId(), Query: r.GetQuery(), Page: q})
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "ListMcpTools", err)
	}
	resp := mcpToolsToProto(tools.Tools)
	resp.NextPageToken, resp.TotalSize = tools.NextPageToken, int32(tools.Total) //nolint:gosec // a count of rows
	return resp, nil
}

func (s *mcpServersServer) GetMcpTool(ctx context.Context, r *controlplanev1.GetMcpToolRequest) (*controlplanev1.McpTool, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	tool, err := s.svc.GetTool(ctx, actor, r.GetToolId())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "GetMcpTool", err)
	}
	return mcpToolToProto(tool), nil
}

func (s *mcpServersServer) CallMcpTool(ctx context.Context, r *controlplanev1.CallMcpToolRequest) (*controlplanev1.McpToolCallAttempt, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	att, err := s.svc.CallTool(ctx, actor, r.GetToolId(), r.GetEnvironment(), r.GetArguments().AsMap(), r.GetConfirm())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "CallMcpTool", err)
	}
	return &controlplanev1.McpToolCallAttempt{
		Id: att.ID, ToolId: att.ToolID, Status: att.Status, Approved: att.Approved, Arguments: structOf(att.Arguments),
		Result: structOf(att.Result), Error: att.Error, CreatedAt: tpb(att.CreatedAt), FinishedAt: tpbPtr(att.FinishedAt),
		Environment: att.Environment, ServerVersionId: att.ServerVersionID, BindingVersionId: att.BindingVersionID,
	}, nil
}

func (s *mcpServersServer) ListMcpBindings(ctx context.Context, r *controlplanev1.ListMcpBindingsRequest) (*controlplanev1.ListMcpBindingsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	list, resolutions, err := s.svc.ListBindings(ctx, actor, r.GetServerId())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "ListMcpBindings", err)
	}
	resp := &controlplanev1.ListMcpBindingsResponse{Bindings: make([]*controlplanev1.McpBinding, 0, len(list))}
	for _, b := range list {
		resp.Bindings = append(resp.Bindings, mcpBindingToProto(b))
	}
	for _, r := range resolutions {
		resp.Resolutions = append(resp.Resolutions, &controlplanev1.McpEnvironmentBinding{
			Environment: r.Environment, BindingId: r.BindingID, BindingVersion: r.BindingVersion, BindingVersionId: r.BindingVersionID, Via: r.Via,
		})
	}
	return resp, nil
}

func (s *mcpServersServer) GetMcpBinding(ctx context.Context, r *controlplanev1.GetMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	b, err := s.svc.GetBinding(ctx, actor, r.GetServerId(), r.GetEnvironment())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "GetMcpBinding", err)
	}
	return mcpBindingToProto(b), nil
}

func (s *mcpServersServer) CreateMcpBinding(ctx context.Context, r *controlplanev1.CreateMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	b, err := s.svc.CreateBinding(ctx, actor, r.GetServerId(), mcpBindingSpecFromProto(r.GetBinding()))
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "CreateMcpBinding", err)
	}
	return mcpBindingToProto(b), nil
}

func (s *mcpServersServer) UpdateMcpBinding(ctx context.Context, r *controlplanev1.UpdateMcpBindingRequest) (*controlplanev1.McpBinding, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	b, err := s.svc.UpdateBinding(ctx, actor, r.GetServerId(), mcpservers.BindingSpec{Environment: r.GetEnvironment(), URL: r.GetUrl()},
		mcpOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "UpdateMcpBinding", err)
	}
	return mcpBindingToProto(b), nil
}

func (s *mcpServersServer) DeleteMcpBinding(ctx context.Context, r *controlplanev1.DeleteMcpBindingRequest) (*emptypb.Empty, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := s.svc.DeleteBinding(ctx, actor, r.GetServerId(), r.GetEnvironment(), mcpOptions(r.ExpectedVersion, r.GetForce())...); err != nil {
		return nil, mcpStatus(ctx, s.log, "DeleteMcpBinding", err)
	}
	return &emptypb.Empty{}, nil
}

func (s *mcpServersServer) CreateMcpBindingCredentialLink(ctx context.Context, r *controlplanev1.CreateMcpBindingCredentialLinkRequest) (*controlplanev1.McpBindingCredentialLink, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if s.links == nil {
		return nil, status.Error(codes.FailedPrecondition, "the credential intake is not configured on this server (it needs a secret store)")
	}
	sv, err := s.svc.Get(ctx, actor, r.GetServerId())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "CreateMcpBindingCredentialLink", err)
	}
	if sv.AuthType == "none" {
		return nil, status.Error(codes.FailedPrecondition, "this MCP server does not authenticate: choose api_key or basic_auth before setting a credential")
	}
	b, err := s.svc.GetBinding(ctx, actor, r.GetServerId(), r.GetEnvironment())
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "CreateMcpBindingCredentialLink", err)
	}
	link, err := s.links.Issue(ctx, actor, b.SecretRef)
	if err != nil {
		return nil, mcpStatus(ctx, s.log, "CreateMcpBindingCredentialLink", err)
	}
	scope := "the credential of the binding of " + b.Environment + ", used for that environment only"
	if b.Environment == mcpservers.AllEnvironments {
		scope = "the credential of the default binding: ONE credential shared by every environment that has no binding of its own"
	}
	return &controlplanev1.McpBindingCredentialLink{SecretRef: b.SecretRef, Url: link.URL, ExpiresAt: tpb(link.ExpiresAt), Scope: scope}, nil
}
