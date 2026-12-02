// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformadmin"
)

func adminServerFor(isAdmin func(string) bool) *platformAdminServer {
	return &platformAdminServer{svc: platformadmin.New(nil, isAdmin), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func callerContext(user string) context.Context {
	ctx := context.Background()
	if user != "" {
		ctx = apiidentity.WithPrincipal(ctx, apiidentity.Principal{UserID: user})
	}
	return ctx
}

func TestTheAdminStatusAnswersOnlyForTheCaller(t *testing.T) {
	const admin, member = "00000000-0000-0000-0000-00000000ad01", "00000000-0000-0000-0000-00000000ad02"
	s := adminServerFor(func(id string) bool { return id == admin })

	got, err := s.GetAdminStatus(callerContext(admin), &controlplanev1.GetAdminStatusRequest{})
	if err != nil || !got.GetIsPlatformAdmin() {
		t.Fatalf("a platform admin: %+v, %v", got, err)
	}
	got, err = s.GetAdminStatus(callerContext(member), &controlplanev1.GetAdminStatusRequest{})
	if err != nil || got.GetIsPlatformAdmin() {
		t.Fatalf("a member who is not a platform admin: %+v, %v", got, err)
	}
	if _, err = s.GetAdminStatus(callerContext(""), &controlplanev1.GetAdminStatusRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a call without a signed-in user: %v, want unauthenticated", err)
	}
}

func TestNobodyIsAPlatformAdminWhenNoAdminsAreConfigured(t *testing.T) {
	s := adminServerFor(nil)
	got, err := s.GetAdminStatus(callerContext("00000000-0000-0000-0000-00000000ad01"), &controlplanev1.GetAdminStatusRequest{})
	if err != nil || got.GetIsPlatformAdmin() {
		t.Fatalf("no configured admins: %+v, %v", got, err)
	}
}

func TestTheAdminDashboardIsRefusedToACallerWhoIsNotAnAdmin(t *testing.T) {
	s := adminServerFor(func(string) bool { return false })
	if _, err := s.GetAdminDashboard(callerContext("00000000-0000-0000-0000-00000000ad02"), &controlplanev1.GetAdminDashboardRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a member reads the dashboard: %v, want permission denied", err)
	}
	if _, err := s.GetAdminDashboard(callerContext(""), &controlplanev1.GetAdminDashboardRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no caller: %v, want unauthenticated", err)
	}
}

func TestThePlatformAccountsAreRefusedToACallerWhoIsNotAnAdmin(t *testing.T) {
	s := adminServerFor(func(string) bool { return false })
	member := callerContext("00000000-0000-0000-0000-00000000ad02")
	if _, err := s.ListPlatformAccounts(member, &controlplanev1.ListPlatformAccountsRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a member lists the accounts: %v, want permission denied", err)
	}
	if _, err := s.GetPlatformAccount(member, &controlplanev1.GetPlatformAccountRequest{AccountId: "00000000-0000-0000-0000-00000000ad03"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a member reads an account: %v, want permission denied", err)
	}
	if _, err := s.ListPlatformAccounts(callerContext(""), &controlplanev1.ListPlatformAccountsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no caller: %v, want unauthenticated", err)
	}
}

func TestThePlatformAccountWritesAreRefusedToACallerWhoIsNotAnAdmin(t *testing.T) {
	s := adminServerFor(func(string) bool { return false })
	member := callerContext("00000000-0000-0000-0000-00000000ad02")
	if _, err := s.CreatePlatformTeamAccount(member, &controlplanev1.CreatePlatformTeamAccountRequest{Name: "Team", Slug: "team", OwnerEmail: "a@example.test"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a member creates a team account: %v, want permission denied", err)
	}
	if _, err := s.CreatePlatformAccountInvitation(member, &controlplanev1.CreatePlatformAccountInvitationRequest{AccountId: "00000000-0000-0000-0000-00000000ad03", Email: "a@example.test", Role: "developer"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a member invites through the platform: %v, want permission denied", err)
	}
	if _, err := s.CreatePlatformTeamAccount(callerContext(""), &controlplanev1.CreatePlatformTeamAccountRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no caller: %v, want unauthenticated", err)
	}
}

func TestTheMemberRoleChangeIsRefusedToACallerWhoIsNotAnAdmin(t *testing.T) {
	s := adminServerFor(func(string) bool { return false })
	req := &controlplanev1.UpdatePlatformAccountMemberRoleRequest{AccountId: "00000000-0000-0000-0000-00000000ad03", UserId: "00000000-0000-0000-0000-00000000ad04", Role: "developer"}
	if _, err := s.UpdatePlatformAccountMemberRole(callerContext("00000000-0000-0000-0000-00000000ad02"), req); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a member changes a role: %v, want permission denied", err)
	}
	if _, err := s.UpdatePlatformAccountMemberRole(callerContext(""), req); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no caller: %v, want unauthenticated", err)
	}
}

func TestTheAccountDeletionIsRefusedToACallerWhoIsNotAnAdmin(t *testing.T) {
	s := adminServerFor(func(string) bool { return false })
	req := &controlplanev1.DeletePlatformAccountRequest{AccountId: "00000000-0000-0000-0000-00000000ad03", ConfirmSlug: "team"}
	if _, err := s.DeletePlatformAccount(callerContext("00000000-0000-0000-0000-00000000ad02"), req); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a member deletes an account: %v, want permission denied", err)
	}
	if _, err := s.DeletePlatformAccount(callerContext(""), req); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no caller: %v, want unauthenticated", err)
	}
}
