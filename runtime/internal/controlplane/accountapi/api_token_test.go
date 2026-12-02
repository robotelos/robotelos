// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accountapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiaccess"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

type fakeAPITokens struct {
	token     apiaccess.Token
	err       error
	principal apiidentity.Principal
	accountID string
	scopes    []string
	calls     int
}

func (f *fakeAPITokens) Issue(_ context.Context, principal apiidentity.Principal, accountID string, scopes []string) (apiaccess.Token, error) {
	f.calls++
	f.principal, f.accountID, f.scopes = principal, accountID, scopes
	return f.token, f.err
}

func newAPITokenServer(t *testing.T, tokens apiTokens) *Server {
	t.Helper()
	server, err := New(&fakeAccountOperations{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithAPIAccess(tokens))
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func TestIssueAPITokenNeedsAnIdentityAndMapsTheToken(t *testing.T) {
	expires := time.Date(2026, 11, 22, 12, 5, 0, 0, time.UTC)
	tokens := &fakeAPITokens{token: apiaccess.Token{AccessToken: "jwt", TokenType: "Bearer", ExpiresAt: expires, AccountID: "acct-1", Role: "developer", Scopes: []string{"agents:read"}}}
	server := newAPITokenServer(t, tokens)
	request := &controlplanev1.IssueApiTokenRequest{AccountId: "acct-1", Scopes: []string{"agents:read"}}

	if _, err := server.IssueApiToken(context.Background(), request); status.Code(err) != codes.Unauthenticated || tokens.calls != 0 {
		t.Fatalf("without a principal = %v, calls %d; want Unauthenticated and no issuer call", err, tokens.calls)
	}
	principal := apiidentity.Principal{UserID: "user-1", Email: "ada@example.test"}
	response, err := server.IssueApiToken(apiidentity.WithPrincipal(context.Background(), principal), request)
	if err != nil {
		t.Fatal(err)
	}
	if tokens.principal != principal || tokens.accountID != "acct-1" || len(tokens.scopes) != 1 || tokens.scopes[0] != "agents:read" {
		t.Fatalf("issuer got %+v for %q %v", tokens.principal, tokens.accountID, tokens.scopes)
	}
	if response.GetAccessToken() != "jwt" || response.GetTokenType() != "Bearer" || response.GetAccountId() != "acct-1" || response.GetRole() != "developer" ||
		len(response.GetScopes()) != 1 || !response.GetExpiresAt().AsTime().Equal(expires) {
		t.Fatalf("response = %v", response)
	}
}

// A token the control plane issued for the API cannot be used to issue another: it would let a stolen token renew itself, and
// raise its own scopes, for as long as the thief liked.
func TestATokenOfTheAPICannotIssueAnotherToken(t *testing.T) {
	tokens := &fakeAPITokens{}
	server := newAPITokenServer(t, tokens)
	claimed := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "u", Account: "acct-1", Role: "owner", Scope: "agents:read"})
	if _, err := server.IssueApiToken(claimed, &controlplanev1.IssueApiTokenRequest{AccountId: "acct-1", Scopes: []string{"agents:delete"}}); status.Code(err) != codes.PermissionDenied || tokens.calls != 0 {
		t.Fatalf("a claimed caller = %v, calls %d; want PermissionDenied and no issuer call", err, tokens.calls)
	}
}

func TestIssueAPITokenMapsFailuresToStatusCodes(t *testing.T) {
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	request := &controlplanev1.IssueApiTokenRequest{AccountId: "acct-1", Scopes: []string{"agents:read"}}
	for name, tc := range map[string]struct {
		err  error
		want codes.Code
	}{
		"not a member":        {accounts.ErrAccountNotFound, codes.NotFound},
		"an unregistered one": {fmt.Errorf("issue: %w", apiaccess.ErrInvalidRequest), codes.InvalidArgument},
		"anything else":       {errors.New("database down: password=hunter2"), codes.Internal},
	} {
		server := newAPITokenServer(t, &fakeAPITokens{err: tc.err})
		_, err := server.IssueApiToken(ctx, request)
		if status.Code(err) != tc.want {
			t.Errorf("%s: code = %v, want %v", name, status.Code(err), tc.want)
		}
		if tc.want == codes.Internal && err != nil && containsAny(err.Error(), "hunter2", "database") {
			t.Errorf("%s: the status leaks the cause: %v", name, err)
		}
	}
}

func TestWithoutAnIssuerTheAPITokenIsNotConfigured(t *testing.T) {
	server, err := New(&fakeAccountOperations{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	if _, err := server.IssueApiToken(ctx, &controlplanev1.IssueApiTokenRequest{AccountId: "a", Scopes: []string{"agents:read"}}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("not configured = %v, want FailedPrecondition", err)
	}
}

func containsAny(s string, parts ...string) bool {
	for _, p := range parts {
		for i := 0; i+len(p) <= len(s); i++ {
			if s[i:i+len(p)] == p {
				return true
			}
		}
	}
	return false
}
