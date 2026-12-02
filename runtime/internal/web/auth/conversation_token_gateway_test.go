// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"

	protocolauth "github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/accountapi"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/conversationaccess"
)

// memberOnlySelector accepts one membership and reports every other account as not found.
type memberOnlySelector struct{ userID, accountID string }

func (m memberOnlySelector) SelectableAccount(_ context.Context, userID, accountID string) (accounts.Account, error) {
	if userID == m.userID && accountID == m.accountID {
		return accounts.Account{ID: accountID, Name: "Northwind"}, nil
	}
	return accounts.Account{}, accounts.ErrAccountNotFound
}

// tokenGateway builds the generated gateway over the real Control API server and
// the real issuer, so the HTTP status mapping is the production mapping.
func tokenGateway(t *testing.T, secret []byte) (http.Handler, string) {
	t.Helper()
	sessions := scs.New()
	sessionCtx, err := sessions.Load(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	sessions.Put(sessionCtx, userIDKey, "user-1")
	sessions.Put(sessionCtx, displayNameKey, "Alex Example")
	cookie, _, err := sessions.Commit(sessionCtx)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := conversationaccess.New(memberOnlySelector{userID: "user-1", accountID: "account-1"}, conversationaccess.Config{Secret: secret})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server, err := accountapi.New(&accounts.Service{}, logger, accountapi.WithConversationAccess(issuer))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	handler, err := newControlGateway(ctx, sessions, false, server, logger)
	if err != nil {
		t.Fatal(err)
	}
	return handler, cookie
}

func postConversationToken(handler http.Handler, accountID, cookie string) *httptest.ResponseRecorder {
	request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts/"+accountID+"/conversation-token", http.NoBody)
	if cookie != "" {
		request.AddCookie(&http.Cookie{Name: "robotelos_session", Value: cookie})
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestConversationTokenRouteIssuesAGatewayVerifiableTokenToMembers(t *testing.T) {
	secret := []byte(strings.Repeat("g", 32))
	handler, cookie := tokenGateway(t, secret)
	response := postConversationToken(handler, "account-1", cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", response.Code, response.Body.String())
	}
	var body struct {
		AccessToken   string `json:"accessToken"`
		TokenType     string `json:"tokenType"`
		ExpiresAt     string `json:"expiresAt"`
		ParticipantID string `json:"participantId"`
		AccountID     string `json:"accountId"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %s: %v", response.Body.String(), err)
	}
	if body.TokenType != "Bearer" || body.ParticipantID != "par_user-1" || body.AccountID != "account-1" || body.ExpiresAt == "" {
		t.Fatalf("body = %+v", body)
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{Secret: secret, Issuer: "robotelos-web", Audience: "robotelos-gateway"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := verifier.Authenticate(context.Background(), body.AccessToken)
	if err != nil {
		t.Fatalf("gateway verifier rejected the issued token: %v", err)
	}
	if principal.ID != "par_user-1" || principal.Account != "account-1" || principal.Display != "Alex Example" {
		t.Fatalf("principal = %+v", principal)
	}
}

func TestConversationTokenRouteMapsAuthorizationAndConfigurationFailures(t *testing.T) {
	handler, cookie := tokenGateway(t, []byte(strings.Repeat("g", 32)))
	if got := postConversationToken(handler, "account-1", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("no session status = %d, want 401", got)
	}
	if got := postConversationToken(handler, "account-1", "forged-cookie").Code; got != http.StatusUnauthorized {
		t.Fatalf("forged session status = %d, want 401", got)
	}
	if got := postConversationToken(handler, "someone-elses", cookie).Code; got != http.StatusNotFound {
		t.Fatalf("non-member status = %d, want 404", got)
	}
	unconfigured, cookie := tokenGateway(t, nil)
	response := postConversationToken(unconfigured, "account-1", cookie)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "not configured") {
		t.Fatalf("unconfigured response = %d %s, want 400 precondition failure", response.Code, response.Body.String())
	}
}
