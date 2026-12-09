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
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformadmin"
)

type fakeDirectory struct{ calls []string }

func (f *fakeDirectory) ListMCPClients(context.Context) ([]platformadmin.MCPClient, error) {
	f.calls = append(f.calls, "list")
	return []platformadmin.MCPClient{{ID: "u1", ClientID: "c1", Name: "Codex", RedirectURIs: []string{"http://127.0.0.1:1/cb"}, Status: "pending", Sessions: 2}}, nil
}

func (f *fakeDirectory) SetMCPClientStatus(_ context.Context, id, st string) error {
	f.calls = append(f.calls, "set "+id+" "+st)
	return nil
}

func (f *fakeDirectory) DeleteMCPClient(_ context.Context, id string) error {
	f.calls = append(f.calls, "delete "+id)
	return nil
}

func mcpClientServer(admin string, d platformadmin.MCPClientDirectory) *platformAdminServer {
	svc := platformadmin.New(nil, func(id string) bool { return id == admin })
	if d != nil {
		svc.WithMCPClients(d)
	}
	return &platformAdminServer{svc: svc, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestAnAdminListsSetsAndDeletesMCPClients(t *testing.T) {
	const admin = "00000000-0000-0000-0000-00000000ad01"
	d := &fakeDirectory{}
	s := mcpClientServer(admin, d)
	ctx := callerContext(admin)

	got, err := s.ListMcpOAuthClients(ctx, &controlplanev1.ListMcpOAuthClientsRequest{})
	if err != nil || len(got.GetClients()) != 1 {
		t.Fatalf("list: %+v, %v", got, err)
	}
	if c := got.GetClients()[0]; c.GetId() != "u1" || c.GetClientId() != "c1" || c.GetName() != "Codex" || c.GetStatus() != "pending" || c.GetSessions() != 2 || c.GetRedirectUris()[0] != "http://127.0.0.1:1/cb" {
		t.Fatalf("client lost fields: %+v", c)
	}
	if _, err := s.SetMcpOAuthClientStatus(ctx, &controlplanev1.SetMcpOAuthClientStatusRequest{Id: "u1", Status: "trusted"}); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, err := s.DeleteMcpOAuthClient(ctx, &controlplanev1.DeleteMcpOAuthClientRequest{Id: "u1"}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if want := []string{"list", "set u1 trusted", "delete u1"}; len(d.calls) != 3 || d.calls[1] != want[1] || d.calls[2] != want[2] {
		t.Fatalf("calls = %v, want %v", d.calls, want)
	}
}

func TestMCPClientAdministrationIsRefusedToACallerWhoIsNotAnAdmin(t *testing.T) {
	d := &fakeDirectory{}
	s := mcpClientServer("00000000-0000-0000-0000-00000000ad01", d)
	member := callerContext("00000000-0000-0000-0000-00000000ad02")
	if _, err := s.ListMcpOAuthClients(member, &controlplanev1.ListMcpOAuthClientsRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("list: %v, want permission denied", err)
	}
	if _, err := s.SetMcpOAuthClientStatus(member, &controlplanev1.SetMcpOAuthClientStatusRequest{Id: "u1", Status: "trusted"}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("set: %v, want permission denied", err)
	}
	if _, err := s.DeleteMcpOAuthClient(member, &controlplanev1.DeleteMcpOAuthClientRequest{Id: "u1"}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("delete: %v, want permission denied", err)
	}
	if _, err := s.ListMcpOAuthClients(callerContext(""), &controlplanev1.ListMcpOAuthClientsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no caller: %v, want unauthenticated", err)
	}
	if len(d.calls) != 0 {
		t.Fatalf("the directory was reached by a non-admin: %v", d.calls)
	}
}

func TestMCPClientAdministrationSaysWhenNoAuthorizationServerIsConfigured(t *testing.T) {
	const admin = "00000000-0000-0000-0000-00000000ad01"
	s := mcpClientServer(admin, nil)
	if _, err := s.ListMcpOAuthClients(callerContext(admin), &controlplanev1.ListMcpOAuthClientsRequest{}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("not configured: %v, want failed precondition", err)
	}
}
