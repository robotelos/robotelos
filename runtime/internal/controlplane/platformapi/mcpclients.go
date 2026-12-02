// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

func (s *platformAdminServer) ListMcpOAuthClients(ctx context.Context, _ *controlplanev1.ListMcpOAuthClientsRequest) (*controlplanev1.ListMcpOAuthClientsResponse, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	got, err := s.svc.ListMCPClients(ctx, p.UserID)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListMcpOAuthClients", err)
	}
	out := &controlplanev1.ListMcpOAuthClientsResponse{Clients: make([]*controlplanev1.McpOAuthClient, 0, len(got))}
	for _, c := range got {
		out.Clients = append(out.Clients, &controlplanev1.McpOAuthClient{Id: c.ID, ClientId: c.ClientID, Name: c.Name, RedirectUris: c.RedirectURIs, Status: c.Status, Sessions: int32(c.Sessions)})
	}
	return out, nil
}

func (s *platformAdminServer) SetMcpOAuthClientStatus(ctx context.Context, r *controlplanev1.SetMcpOAuthClientStatusRequest) (*emptypb.Empty, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if err := s.svc.SetMCPClientStatus(ctx, p.UserID, r.GetId(), r.GetStatus()); err != nil {
		return nil, toStatus(ctx, s.log, "SetMcpOAuthClientStatus", err)
	}
	s.log.InfoContext(ctx, "MCP OAuth client status changed", "admin", p.UserID, "client", r.GetId(), "status", r.GetStatus())
	return &emptypb.Empty{}, nil
}

func (s *platformAdminServer) DeleteMcpOAuthClient(ctx context.Context, r *controlplanev1.DeleteMcpOAuthClientRequest) (*emptypb.Empty, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if err := s.svc.DeleteMCPClient(ctx, p.UserID, r.GetId()); err != nil {
		return nil, toStatus(ctx, s.log, "DeleteMcpOAuthClient", err)
	}
	s.log.InfoContext(ctx, "MCP OAuth client deleted", "admin", p.UserID, "client", r.GetId())
	return &emptypb.Empty{}, nil
}
