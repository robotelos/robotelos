// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

type gatewayTestAccountsServer struct {
	controlplanev1.UnimplementedAccountsServer
}

func (gatewayTestAccountsServer) CreateAccount(_ context.Context, request *controlplanev1.CreateAccountRequest) (*controlplanev1.Account, error) {
	return &controlplanev1.Account{Id: "account-created", Name: request.GetName(), Slug: "created", AccountRole: "owner"}, nil
}

func (gatewayTestAccountsServer) GetAccountMembers(_ context.Context, request *controlplanev1.GetAccountMembersRequest) (*controlplanev1.AccountMembers, error) {
	if request.GetAccountId() == "missing" {
		return nil, status.Error(codes.NotFound, "account not found")
	}
	return &controlplanev1.AccountMembers{
		Account:              &controlplanev1.Account{Id: request.GetAccountId(), Name: "Northwind", Slug: "northwind", AccountRole: "owner"},
		Members:              []*controlplanev1.AccountMember{{UserId: "user-1", Email: "alex@example.test", AccountRole: "owner", IsPrimaryOwner: true}},
		CanManageInvitations: true,
	}, nil
}

func (gatewayTestAccountsServer) CreateAccountInvitation(_ context.Context, request *controlplanev1.CreateAccountInvitationRequest) (*controlplanev1.CreateAccountInvitationResponse, error) {
	return &controlplanev1.CreateAccountInvitationResponse{Invitation: &controlplanev1.AccountInvitation{
		Id: "invite-created", Email: request.GetEmail(), AccountId: request.GetAccountId(), AccountRole: request.GetAccountRole(), Token: "one-time-token",
	}}, nil
}

func (gatewayTestAccountsServer) RevokeAccountInvitation(_ context.Context, _ *controlplanev1.RevokeAccountInvitationRequest) (*controlplanev1.RevokeAccountInvitationResponse, error) {
	return &controlplanev1.RevokeAccountInvitationResponse{}, nil
}

func (gatewayTestAccountsServer) AcceptInvitation(_ context.Context, request *controlplanev1.AcceptInvitationRequest) (*controlplanev1.Account, error) {
	return &controlplanev1.Account{Id: "account-1", Name: request.GetToken(), Slug: "northwind", AccountRole: "developer"}, nil
}

func (gatewayTestAccountsServer) ListAccounts(ctx context.Context, _ *controlplanev1.ListAccountsRequest) (*controlplanev1.ListAccountsResponse, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Internal, "principal missing")
	}
	return &controlplanev1.ListAccountsResponse{Accounts: []*controlplanev1.Account{{Id: principal.UserID, Name: "Account"}}}, nil
}

func (gatewayTestAccountsServer) GetInvitation(_ context.Context, _ *controlplanev1.GetInvitationRequest) (*controlplanev1.AccountInvitation, error) {
	return &controlplanev1.AccountInvitation{Id: "invite-1", ExpiresAt: timestamppb.New(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC))}, nil
}

func (gatewayTestAccountsServer) SetActiveAccount(ctx context.Context, request *controlplanev1.SetActiveAccountRequest) (*controlplanev1.SetActiveAccountResponse, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Internal, "principal missing")
	}
	return &controlplanev1.SetActiveAccountResponse{Account: &controlplanev1.Account{
		Id: request.GetAccountId(), Name: "Selected", AccountRole: "owner", Slug: principal.UserID,
	}}, nil
}

func TestSessionAuthFuncRejectsMissingOrInvalidCookies(t *testing.T) {
	sessions := scs.New()
	authenticate := sessionAuthFunc(sessions, false)
	if _, err := authenticate(context.Background()); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("missing cookie error code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}

	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("cookie", "robotelos_session=invalid"))
	if _, err := authenticate(ctx); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("invalid cookie error code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}
}

func TestSessionAuthFuncValidatesCookieAndCreatesPrincipal(t *testing.T) {
	sessions := scs.New()
	sessions.HashTokenInStore = true
	ctx, err := sessions.Load(context.Background(), "")
	if err != nil {
		t.Fatalf("load new session: %v", err)
	}
	sessions.Put(ctx, userIDKey, "user-1")
	sessions.Put(ctx, emailKey, "alex@example.test")
	sessions.Put(ctx, displayNameKey, "Alex Example")
	token, _, err := sessions.Commit(ctx)
	if err != nil {
		t.Fatalf("commit session: %v", err)
	}

	authenticate := sessionAuthFunc(sessions, false)
	requestCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("cookie", "other=value; robotelos_session="+token))
	authenticatedCtx, err := authenticate(requestCtx)
	if err != nil {
		t.Fatalf("authenticate valid cookie: %v", err)
	}
	principal, ok := apiidentity.FromContext(authenticatedCtx)
	if !ok || principal.UserID != "user-1" || principal.Email != "alex@example.test" || principal.DisplayName != "Alex Example" {
		t.Fatalf("unexpected authenticated principal: %+v (ok=%v)", principal, ok)
	}
}

func TestSessionAuthFuncUsesSecureCookieName(t *testing.T) {
	sessions := scs.New()
	authenticate := sessionAuthFunc(sessions, true)
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("cookie", "robotelos_session=wrong-name"))
	if _, err := authenticate(ctx); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("wrong cookie name error code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}
}

func TestGeneratedGatewayUsesGRPCAuthAndAllowsPublicInvitationPreview(t *testing.T) {
	sessions := scs.New()
	ctx := t.Context()
	handler, _, err := newControlGateway(ctx, ctx, 0, sessions, false, gatewayTestAccountsServer{}, nil)
	if err != nil {
		t.Fatalf("create Control API gateway: %v", err)
	}

	listRequest := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/accounts", http.NoBody)
	listRequest.AddCookie(&http.Cookie{Name: "robotelos_session", Value: "invalid"})
	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated ListAccounts status = %d, want %d (%s)", listResponse.Code, http.StatusUnauthorized, listResponse.Body.String())
	}

	previewRequest := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/invitations/invite-token", http.NoBody)
	previewResponse := httptest.NewRecorder()
	handler.ServeHTTP(previewResponse, previewRequest)
	if previewResponse.Code != http.StatusOK || !strings.Contains(previewResponse.Body.String(), `"id":"invite-1"`) {
		t.Fatalf("public invitation preview response = %d %s", previewResponse.Code, previewResponse.Body.String())
	}

	authenticatedSessions := scs.New()
	sessionCtx, err := authenticatedSessions.Load(context.Background(), "")
	if err != nil {
		t.Fatalf("load new session: %v", err)
	}
	authenticatedSessions.Put(sessionCtx, userIDKey, "user-1")
	token, _, err := authenticatedSessions.Commit(sessionCtx)
	if err != nil {
		t.Fatalf("commit session: %v", err)
	}
	authenticatedHandler, _, err := newControlGateway(ctx, ctx, 0, authenticatedSessions, false, gatewayTestAccountsServer{}, nil)
	if err != nil {
		t.Fatalf("create authenticated Control API gateway: %v", err)
	}
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/accounts", http.NoBody)
	request.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	response := httptest.NewRecorder()
	authenticatedHandler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"user-1"`) {
		t.Fatalf("authenticated ListAccounts response = %d %s", response.Code, response.Body.String())
	}
	selectionRequest := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/users/me/active-account", strings.NewReader(`{"accountId":"account-7"}`))
	selectionRequest.Header.Set("Content-Type", "application/json")
	selectionRequest.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	selectionResponse := httptest.NewRecorder()
	authenticatedHandler.ServeHTTP(selectionResponse, selectionRequest)
	if selectionResponse.Code != http.StatusOK || !strings.Contains(selectionResponse.Body.String(), `"id":"account-7"`) {
		t.Fatalf("authenticated SetActiveAccount response = %d %s", selectionResponse.Code, selectionResponse.Body.String())
	}
	createRequest := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts", strings.NewReader(`{"name":"Northwind"}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	createResponse := httptest.NewRecorder()
	authenticatedHandler.ServeHTTP(createResponse, createRequest)
	if createResponse.Code != http.StatusOK || !strings.Contains(createResponse.Body.String(), `"name":"Northwind"`) {
		t.Fatalf("generated CreateAccount response = %d %s", createResponse.Code, createResponse.Body.String())
	}
	membersRequest := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/accounts/account-1/members", http.NoBody)
	membersRequest.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	membersResponse := httptest.NewRecorder()
	authenticatedHandler.ServeHTTP(membersResponse, membersRequest)
	if membersResponse.Code != http.StatusOK || !strings.Contains(membersResponse.Body.String(), `"isPrimaryOwner":true`) {
		t.Fatalf("generated GetAccountMembers response = %d %s", membersResponse.Code, membersResponse.Body.String())
	}
	missingMembersRequest := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/accounts/missing/members", http.NoBody)
	missingMembersRequest.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	missingMembersResponse := httptest.NewRecorder()
	authenticatedHandler.ServeHTTP(missingMembersResponse, missingMembersRequest)
	if missingMembersResponse.Code != http.StatusNotFound {
		t.Fatalf("generated missing-account status = %d, want %d (%s)", missingMembersResponse.Code, http.StatusNotFound, missingMembersResponse.Body.String())
	}
	createInvitationRequest := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/accounts/account-1/invitations", strings.NewReader(`{"email":"sam@example.test","accountRole":"developer"}`))
	createInvitationRequest.Header.Set("Content-Type", "application/json")
	createInvitationRequest.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	createInvitationResponse := httptest.NewRecorder()
	authenticatedHandler.ServeHTTP(createInvitationResponse, createInvitationRequest)
	if createInvitationResponse.Code != http.StatusOK || !strings.Contains(createInvitationResponse.Body.String(), `"token":"one-time-token"`) {
		t.Fatalf("generated CreateAccountInvitation response = %d %s", createInvitationResponse.Code, createInvitationResponse.Body.String())
	}
	revokeRequest := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/api/v1/accounts/account-1/invitations/invite-1", http.NoBody)
	revokeRequest.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	revokeResponse := httptest.NewRecorder()
	authenticatedHandler.ServeHTTP(revokeResponse, revokeRequest)
	if revokeResponse.Code != http.StatusOK {
		t.Fatalf("generated RevokeAccountInvitation status = %d, want %d (%s)", revokeResponse.Code, http.StatusOK, revokeResponse.Body.String())
	}
	acceptRequest := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/invitations/invite-token/accept", http.NoBody)
	acceptRequest.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	acceptResponse := httptest.NewRecorder()
	authenticatedHandler.ServeHTTP(acceptResponse, acceptRequest)
	if acceptResponse.Code != http.StatusOK || !strings.Contains(acceptResponse.Body.String(), `"accountRole":"developer"`) {
		t.Fatalf("generated AcceptInvitation response = %d %s", acceptResponse.Code, acceptResponse.Body.String())
	}
}

func (gatewayTestAccountsServer) GetCurrentUser(ctx context.Context, _ *controlplanev1.GetCurrentUserRequest) (*controlplanev1.CurrentUser, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	return &controlplanev1.CurrentUser{UserId: principal.UserID, Email: principal.Email, DisplayName: principal.DisplayName, ActiveAccountId: "account-7"}, nil
}

func TestGeneratedGatewayServesTheCurrentUserOnlyToASignedInSession(t *testing.T) {
	sessions := scs.New()
	sessionCtx, err := sessions.Load(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	sessions.Put(sessionCtx, userIDKey, "user-1")
	sessions.Put(sessionCtx, emailKey, "alex@example.test")
	sessions.Put(sessionCtx, displayNameKey, "Alex Example")
	token, _, err := sessions.Commit(sessionCtx)
	if err != nil {
		t.Fatal(err)
	}
	handler, _, err := newControlGateway(t.Context(), t.Context(), 0, sessions, false, gatewayTestAccountsServer{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	anonymous := httptest.NewRecorder()
	handler.ServeHTTP(anonymous, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/users/me", http.NoBody))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("without a session: status = %d, want 401", anonymous.Code)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/users/me", http.NoBody)
	request.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(body, `"userId":"user-1"`) || !strings.Contains(body, `"email":"alex@example.test"`) || !strings.Contains(body, `"activeAccountId":"account-7"`) {
		t.Fatalf("signed in: status = %d, body = %s", response.Code, body)
	}
}

// The gateway's in-process gRPC server runs until the serving context ends, not the context the gateway was built with:
// a role that drains after its stop signal still answers the REST routes, and stops the server later.
func TestGatewayServesUntilTheServingContextEnds(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	serving, stopServing := context.WithCancel(t.Context())
	defer stopServing()
	handler, _, err := newControlGateway(ctx, serving, 0, scs.New(), false, gatewayTestAccountsServer{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	code := func() int {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/users/me", http.NoBody))
		return response.Code
	}
	stop()
	time.Sleep(100 * time.Millisecond) // a stop on ctx runs in a goroutine: give it the time to act
	if got := code(); got != http.StatusUnauthorized {
		t.Fatalf("after the build context ended: status = %d, want 401 from the still serving gRPC server", got)
	}
	stopServing()
	deadline := time.Now().Add(5 * time.Second)
	for code() == http.StatusUnauthorized {
		if time.Now().After(deadline) {
			t.Fatal("the gRPC server behind the gateway still answers after the serving context ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// gatewayHeldAccountsServer holds GetCurrentUser open until its call is cut, as a slow call would hold a drain.
type gatewayHeldAccountsServer struct {
	gatewayTestAccountsServer
	entered chan struct{}
}

func (s gatewayHeldAccountsServer) GetCurrentUser(ctx context.Context, _ *controlplanev1.GetCurrentUserRequest) (*controlplanev1.CurrentUser, error) {
	close(s.entered)
	<-ctx.Done()
	return nil, status.Error(codes.Unavailable, "cut")
}

// The in-process gRPC server behind the gateway stops within its bound when the serving context ends, even while a call
// is held open, and the returned channel says when it has stopped, so a role can await it under its close bound.
func TestGatewayStopsItsGRPCServerWithinTheBoundWithAHeldCall(t *testing.T) {
	sessions := scs.New()
	sessionCtx, err := sessions.Load(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	sessions.Put(sessionCtx, userIDKey, "user-1")
	token, _, err := sessions.Commit(sessionCtx)
	if err != nil {
		t.Fatal(err)
	}
	serving, stopServing := context.WithCancel(t.Context())
	defer stopServing()
	held := gatewayHeldAccountsServer{entered: make(chan struct{})}
	handler, stopped, err := newControlGateway(t.Context(), serving, 300*time.Millisecond, sessions, false, held, nil)
	if err != nil {
		t.Fatal(err)
	}
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/users/me", http.NoBody)
		request.AddCookie(&http.Cookie{Name: "robotelos_session", Value: token})
		handler.ServeHTTP(httptest.NewRecorder(), request)
	}()
	select {
	case <-held.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the held call did not reach the gRPC server")
	}
	select {
	case <-stopped:
		t.Fatal("the gRPC server reported a stop before the serving context ended")
	default:
	}
	started := time.Now()
	stopServing()
	select {
	case <-stopped:
		if took := time.Since(started); took > 2*time.Second {
			t.Fatalf("the gRPC server stopped after %s, want about its 300ms bound", took)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the gRPC server behind the gateway did not stop with a held call")
	}
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Fatal("the held request was not answered after the stop")
	}
}

// A bound of zero takes the default, which is not a hard stop at once; a negative bound is refused.
func TestGatewayStopBoundDefaultsAndRefusesANegativeOne(t *testing.T) {
	if got, err := servingStopBound(0); err != nil || got != DefaultServingStopBound || got < time.Second {
		t.Fatalf("servingStopBound(0) = %s, %v; want the default %s", got, err, DefaultServingStopBound)
	}
	if got, err := servingStopBound(2 * time.Second); err != nil || got != 2*time.Second {
		t.Fatalf("servingStopBound(2s) = %s, %v", got, err)
	}
	if _, err := servingStopBound(-time.Second); err == nil {
		t.Fatal("a negative stop bound was accepted")
	}
	if _, _, err := newControlGateway(t.Context(), t.Context(), -time.Second, scs.New(), false, gatewayTestAccountsServer{}, nil); err == nil {
		t.Fatal("the gateway accepted a negative stop bound")
	}
}
