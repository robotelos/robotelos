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
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/accountapi"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
)

// memberOnlySelector accepts one membership and reports every other account as not found.
type memberOnlySelector struct{ userID, accountID string }

func (m memberOnlySelector) SelectableAccount(_ context.Context, userID, accountID string) (accounts.Account, error) {
	if userID == m.userID && accountID == m.accountID {
		return accounts.Account{ID: accountID, Name: "Northwind"}, nil
	}
	return accounts.Account{}, accounts.ErrAccountNotFound
}

// recordingFleets resolves the fleet named in the request and records what it was asked.
type recordingFleets struct{ environment, fleetID string }

func (r *recordingFleets) ResolveFleet(_ context.Context, _ string, environment, fleetID string) (string, error) {
	r.environment, r.fleetID = environment, fleetID
	return fleetID, nil
}

const gatewayTestFleet = "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f"

// tokenGateway builds the generated gateway over the real Control API server and
// the real issuer, so the HTTP status mapping is the production mapping.
func tokenGateway(t *testing.T, secret []byte, fleets ...*recordingFleets) (http.Handler, string) {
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
	issuer, err := conversationaccess.New(memberOnlySelector{userID: "user-1", accountID: "account-1"}, conversationaccess.Config{Secret: secret, Fleets: firstOr(fleets)})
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
	handler, _, err := newControlGateway(ctx, ctx, 0, sessions, false, server, logger)
	if err != nil {
		t.Fatal(err)
	}
	return handler, cookie
}

func postConversationToken(handler http.Handler, accountID, cookie string) *httptest.ResponseRecorder {
	request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts/"+accountID+"/conversation-token",
		strings.NewReader(`{"environment":"dev","fleetId":"`+gatewayTestFleet+`"}`))
	request.Header.Set("Content-Type", "application/json")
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
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{Secret: secret, Issuer: "robotelos-web", Audience: "robotelos-gateway:dev:" + gatewayTestFleet})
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

func firstOr(fleets []*recordingFleets) *recordingFleets {
	if len(fleets) > 0 {
		return fleets[0]
	}
	return &recordingFleets{}
}

// The REST route binds the environment and the fleet from the JSON body, so a browser or the SDK can name them.
func TestConversationTokenRouteBindsTheEnvironmentAndTheFleetFromTheJSONBody(t *testing.T) {
	fleets := &recordingFleets{}
	handler, cookie := tokenGateway(t, []byte(strings.Repeat("g", 32)), fleets)
	request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts/account-1/conversation-token",
		strings.NewReader(`{"environment":"stg","fleetId":"`+gatewayTestFleet+`"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: "robotelos_session", Value: cookie})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", response.Code, response.Body.String())
	}
	if fleets.environment != "stg" || fleets.fleetID != gatewayTestFleet {
		t.Fatalf("issuer asked for %q/%q, want stg and the fleet of the body", fleets.environment, fleets.fleetID)
	}
	// Without a body there is no environment: refused, not issued for some default.
	request = httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts/account-1/conversation-token", http.NoBody)
	request.AddCookie(&http.Cookie{Name: "robotelos_session", Value: cookie})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("no environment: status = %d, want 400 (%s)", response.Code, response.Body.String())
	}
}
