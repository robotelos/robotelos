// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformadmin"
)

type platformAdminServer struct {
	controlplanev1.UnimplementedPlatformAdminServer
	svc *platformadmin.Service
	log *slog.Logger
}

func (s *platformAdminServer) GetAdminStatus(ctx context.Context, _ *controlplanev1.GetAdminStatusRequest) (*controlplanev1.AdminStatus, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	return &controlplanev1.AdminStatus{IsPlatformAdmin: s.svc.IsAdmin(p.UserID)}, nil
}

func (s *platformAdminServer) GetAdminDashboard(ctx context.Context, _ *controlplanev1.GetAdminDashboardRequest) (*controlplanev1.AdminDashboard, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	counts, err := s.svc.Dashboard(ctx, p.UserID)
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetAdminDashboard", err)
	}
	return &controlplanev1.AdminDashboard{Accounts: int32(counts.Accounts), TeamAccounts: int32(counts.TeamAccounts)}, nil
}

const defaultAccountPageSize = 10

func (s *platformAdminServer) ListPlatformAccounts(ctx context.Context, r *controlplanev1.ListPlatformAccountsRequest) (*controlplanev1.ListPlatformAccountsResponse, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	q := platformadmin.AccountQuery{Query: r.GetQuery(), Type: r.GetAccountType(), Page: int(r.GetPage()), PageSize: int(r.GetPageSize())}
	if q.Type == "" {
		q.Type = "all"
	}
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = defaultAccountPageSize
	}
	got, err := s.svc.ListAccounts(ctx, p.UserID, q)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListPlatformAccounts", err)
	}
	out := &controlplanev1.ListPlatformAccountsResponse{Accounts: make([]*controlplanev1.PlatformAccount, 0, len(got.Accounts)), TotalSize: int32(got.Total), Page: int32(q.Page), PageSize: int32(q.PageSize)}
	for _, a := range got.Accounts {
		out.Accounts = append(out.Accounts, platformAccountProto(a))
	}
	return out, nil
}

func (s *platformAdminServer) GetPlatformAccount(ctx context.Context, r *controlplanev1.GetPlatformAccountRequest) (*controlplanev1.PlatformAccountDetail, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	d, err := s.svc.Account(ctx, p.UserID, r.GetAccountId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetPlatformAccount", err)
	}
	out := &controlplanev1.PlatformAccountDetail{Account: platformAccountProto(d.Account), Members: make([]*controlplanev1.PlatformAccountMember, 0, len(d.Members))}
	for _, m := range d.Members {
		out.Members = append(out.Members, &controlplanev1.PlatformAccountMember{
			UserId: m.UserID, Email: m.Email, DisplayName: m.DisplayName, Role: m.Role, CreatedAt: timestamppb.New(m.CreatedAt), IsPrimaryOwner: m.IsPrimaryOwner,
		})
	}
	return out, nil
}

func platformAccountProto(a platformadmin.AccountSummary) *controlplanev1.PlatformAccount {
	return &controlplanev1.PlatformAccount{
		Id: a.ID, Name: a.Name, Slug: a.Slug, IsPersonalAccount: a.Personal, PrimaryOwnerUserId: a.OwnerUserID, OwnerEmail: a.OwnerEmail,
		CreatedAt: timestamppb.New(a.CreatedAt), Members: int32(a.Members),
	}
}

func (s *platformAdminServer) CreatePlatformTeamAccount(ctx context.Context, r *controlplanev1.CreatePlatformTeamAccountRequest) (*controlplanev1.PlatformAccount, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	a, err := s.svc.CreateTeamAccount(ctx, p.UserID, platformadmin.NewTeamAccount{Name: r.GetName(), Slug: r.GetSlug(), OwnerEmail: r.GetOwnerEmail(), Kind: r.GetKind()})
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreatePlatformTeamAccount", err)
	}
	return platformAccountProto(a), nil
}

func (s *platformAdminServer) CreatePlatformAccountInvitation(ctx context.Context, r *controlplanev1.CreatePlatformAccountInvitationRequest) (*controlplanev1.CreatePlatformAccountInvitationResponse, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	in, token, err := s.svc.Invite(ctx, p.UserID, r.GetAccountId(), r.GetEmail(), r.GetRole())
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreatePlatformAccountInvitation", err)
	}
	return &controlplanev1.CreatePlatformAccountInvitationResponse{Invitation: &controlplanev1.AccountInvitation{
		Id: in.ID, Email: in.Email, AccountRole: in.Role, AccountId: in.AccountID, Token: token, ExpiresAt: timestamppb.New(in.ExpiresAt),
	}}, nil
}

func (s *platformAdminServer) UpdatePlatformAccountMemberRole(ctx context.Context, r *controlplanev1.UpdatePlatformAccountMemberRoleRequest) (*emptypb.Empty, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if err := s.svc.UpdateMemberRole(ctx, p.UserID, r.GetAccountId(), r.GetUserId(), r.GetRole()); err != nil {
		return nil, toStatus(ctx, s.log, "UpdatePlatformAccountMemberRole", err)
	}
	return &emptypb.Empty{}, nil
}

func (s *platformAdminServer) DeletePlatformAccount(ctx context.Context, r *controlplanev1.DeletePlatformAccountRequest) (*emptypb.Empty, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if err := s.svc.DeleteAccount(ctx, p.UserID, r.GetAccountId(), r.GetConfirmSlug()); err != nil {
		return nil, toStatus(ctx, s.log, "DeletePlatformAccount", err)
	}
	return &emptypb.Empty{}, nil
}
