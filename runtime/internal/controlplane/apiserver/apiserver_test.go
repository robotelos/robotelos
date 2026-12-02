// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"context"
	"io"
	"log/slog"
	"net"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

type testAccounts struct {
	controlplanev1.UnimplementedAccountsServer
	panicOnList bool
}

func (s testAccounts) ListAccounts(ctx context.Context, _ *controlplanev1.ListAccountsRequest) (*controlplanev1.ListAccountsResponse, error) {
	if s.panicOnList {
		panic("boom: secret-detail")
	}
	principal, _ := apiidentity.FromContext(ctx)
	return &controlplanev1.ListAccountsResponse{Accounts: []*controlplanev1.Account{{Id: principal.UserID}}}, nil
}

func (testAccounts) GetInvitation(context.Context, *controlplanev1.GetInvitationRequest) (*controlplanev1.AccountInvitation, error) {
	return &controlplanev1.AccountInvitation{Id: "invite-1"}, nil
}

func dial(t *testing.T, authenticate func(context.Context) (context.Context, error), accounts controlplanev1.AccountsServer) controlplanev1.AccountsClient {
	t.Helper()
	server := New(authenticate, accounts, slog.New(slog.NewTextHandler(io.Discard, nil)))
	listener := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///test", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
		return listener.Dial()
	}), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return controlplanev1.NewAccountsClient(conn)
}

// testUserID is the user every test of this package signs in as.
const testUserID = "user-1"

func authenticateAsTestUser() func(context.Context) (context.Context, error) {
	return func(ctx context.Context) (context.Context, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		if len(md.Get("x-test-user")) == 0 || md.Get("x-test-user")[0] != testUserID {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		return apiidentity.WithPrincipal(ctx, apiidentity.Principal{UserID: testUserID}), nil
	}
}

func TestProtectedMethodsRequireAuthenticationAndCarryThePrincipal(t *testing.T) {
	client := dial(t, authenticateAsTestUser(), testAccounts{})
	if _, err := client.ListAccounts(context.Background(), &controlplanev1.ListAccountsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}
	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-test-user", "user-1")
	response, err := client.ListAccounts(ctx, &controlplanev1.ListAccountsRequest{})
	if err != nil || response.GetAccounts()[0].GetId() != "user-1" {
		t.Fatalf("authenticated response = %v, %v", response, err)
	}
}

func TestInvitationPreviewIsPublic(t *testing.T) {
	client := dial(t, authenticateAsTestUser(), testAccounts{})
	invitation, err := client.GetInvitation(context.Background(), &controlplanev1.GetInvitationRequest{Token: "t"})
	if err != nil || invitation.GetId() != "invite-1" {
		t.Fatalf("public preview = %v, %v", invitation, err)
	}
}

func TestPanicsInHandlersAndAuthenticationBecomeGenericInternalErrors(t *testing.T) {
	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-test-user", "user-1")
	handlerPanic := dial(t, authenticateAsTestUser(), testAccounts{panicOnList: true})
	_, err := handlerPanic.ListAccounts(ctx, &controlplanev1.ListAccountsRequest{})
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal server error" {
		t.Fatalf("handler panic = %v, want a generic Internal error", err)
	}
	authPanic := dial(t, func(context.Context) (context.Context, error) { panic("auth boom") }, testAccounts{})
	_, err = authPanic.ListAccounts(ctx, &controlplanev1.ListAccountsRequest{})
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal server error" {
		t.Fatalf("authentication panic = %v, want a generic Internal error", err)
	}
}
