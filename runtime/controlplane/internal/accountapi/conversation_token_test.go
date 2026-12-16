// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accountapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

type fakeConversationTokens struct {
	token     conversationaccess.Token
	err       error
	principal apiidentity.Principal
	request   conversationaccess.Request
	calls     int
}

func (f *fakeConversationTokens) Issue(_ context.Context, principal apiidentity.Principal, request conversationaccess.Request) (conversationaccess.Token, error) {
	f.calls++
	f.principal, f.request = principal, request
	return f.token, f.err
}

func newTokenServer(t *testing.T, tokens conversationTokens) *Server {
	t.Helper()
	server, err := New(&fakeAccountOperations{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithConversationAccess(tokens))
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func TestIssueConversationTokenRequiresPrincipalAndMapsTheToken(t *testing.T) {
	expires := time.Date(2026, 11, 16, 12, 5, 0, 0, time.UTC)
	tokens := &fakeConversationTokens{token: conversationaccess.Token{
		AccessToken: "jwt", TokenType: "Bearer", ExpiresAt: expires, ParticipantID: "par_user-1", AccountID: "account-1",
	}}
	server := newTokenServer(t, tokens)
	request := &controlplanev1.IssueConversationTokenRequest{AccountId: "account-1", Environment: "stg", FleetId: "fleet-1"}

	if _, err := server.IssueConversationToken(context.Background(), request); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}
	if tokens.calls != 0 {
		t.Fatal("the issuer must not run without an authenticated principal")
	}
	principal := apiidentity.Principal{UserID: "user-1", Email: "ada@example.test", DisplayName: "Ada"}
	response, err := server.IssueConversationToken(apiidentity.WithPrincipal(context.Background(), principal), request)
	if err != nil {
		t.Fatal(err)
	}
	if want := (conversationaccess.Request{AccountID: "account-1", Environment: "stg", FleetID: "fleet-1"}); tokens.principal != principal || tokens.request != want {
		t.Fatalf("issuer got %+v for %+v", tokens.principal, tokens.request)
	}
	if response.GetAccessToken() != "jwt" || response.GetTokenType() != "Bearer" || response.GetParticipantId() != "par_user-1" ||
		response.GetAccountId() != "account-1" || !response.GetExpiresAt().AsTime().Equal(expires) {
		t.Fatalf("response = %v", response)
	}
}

func TestIssueConversationTokenMapsFailuresToStatusCodes(t *testing.T) {
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	request := &controlplanev1.IssueConversationTokenRequest{AccountId: "account-1"}
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{"not a member", fmt.Errorf("authorize: %w", accounts.ErrAccountNotFound), codes.NotFound},
		{"signing not configured", conversationaccess.ErrNotConfigured, codes.FailedPrecondition},
		{"malformed request", fmt.Errorf("%w: environment", conversationaccess.ErrInvalidRequest), codes.InvalidArgument},
		{"environment not enabled", fmt.Errorf("resolve: %w", conversationaccess.ErrEnvironmentUnavailable), codes.InvalidArgument},
		{"fleet not usable", fmt.Errorf("resolve: %w", conversationaccess.ErrFleetNotFound), codes.NotFound},
		{"fleet ambiguous", fmt.Errorf("resolve: %w", conversationaccess.ErrFleetAmbiguous), codes.InvalidArgument},
		{"production without a signer", conversationaccess.ErrProductionNeedsSigner, codes.FailedPrecondition},
		{"unexpected", errors.New("database password=hunter2 unreachable"), codes.Internal},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := newTokenServer(t, &fakeConversationTokens{err: test.err}).IssueConversationToken(ctx, request)
			if status.Code(err) != test.code {
				t.Fatalf("code = %v, want %v (%v)", status.Code(err), test.code, err)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("internal detail leaked to the caller: %v", err)
			}
		})
	}
}

func TestIssueConversationTokenIsUnavailableWithoutAnIssuer(t *testing.T) {
	server, err := New(&fakeAccountOperations{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	if _, err := server.IssueConversationToken(ctx, &controlplanev1.IssueConversationTokenRequest{AccountId: "a"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("code = %v, want %v", status.Code(err), codes.FailedPrecondition)
	}
}
