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
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

type fakeAccountOperations struct {
	current            accounts.User
	currentErr         error
	listedFor          string
	createdFor         string
	createdName        string
	createdKind        string
	list               []accounts.Account
	create             accounts.Account
	createErr          error
	selected           accounts.Account
	selectErr          error
	members            accounts.AccountMembers
	invitation         accounts.Invitation
	inviteToken        string
	inviteErr          error
	revokeErr          error
	preview            accounts.Invitation
	accept             accounts.Account
	acceptErr          error
	inviterID          string
	accountID          string
	inviteEmail        string
	inviteRole         string
	inviteRead         string
	acceptToken        string
	acceptUser         string
	deleteConfirmEmail string
	deletePersonalErr  error
	updatedPersonal    accounts.Account
	updatePersonalErr  error
	updateName         *string
	updatePicture      *string
	acceptEmail        string
}

func (f *fakeAccountOperations) CurrentUser(_ context.Context, userID string) (accounts.User, error) {
	f.listedFor = userID
	return f.current, f.currentErr
}

func (f *fakeAccountOperations) SetActiveAccount(_ context.Context, userID, accountID string) (accounts.Account, error) {
	f.listedFor, f.accountID = userID, accountID
	return f.selected, f.selectErr
}

func (f *fakeAccountOperations) UpdatePersonalAccount(_ context.Context, userID string, name, pictureURL *string) (accounts.Account, error) {
	f.listedFor = userID
	f.updateName, f.updatePicture = name, pictureURL
	return f.updatedPersonal, f.updatePersonalErr
}

func (f *fakeAccountOperations) DeletePersonalAccount(_ context.Context, userID, confirmEmail string) error {
	f.listedFor = userID
	f.deleteConfirmEmail = confirmEmail
	return f.deletePersonalErr
}

func (f *fakeAccountOperations) MembersByAccountID(_ context.Context, userID, accountID string) (accounts.AccountMembers, error) {
	f.listedFor, f.accountID = userID, accountID
	return f.members, nil
}

func (f *fakeAccountOperations) CreateInvitation(_ context.Context, inviterID, accountID, email, role string) (accounts.Invitation, string, error) {
	f.inviterID, f.accountID, f.inviteEmail, f.inviteRole = inviterID, accountID, email, role
	return f.invitation, f.inviteToken, f.inviteErr
}

func (f *fakeAccountOperations) RevokeInvitation(_ context.Context, userID, accountID, invitationID string) error {
	f.listedFor, f.accountID, f.inviteRead = userID, accountID, invitationID
	return f.revokeErr
}

func (f *fakeAccountOperations) GetInvitation(_ context.Context, token string) (accounts.Invitation, error) {
	f.inviteRead = token
	return f.preview, f.inviteErr
}

func (f *fakeAccountOperations) AcceptInvitation(_ context.Context, token, userID, email string) (accounts.Account, error) {
	f.acceptToken, f.acceptUser, f.acceptEmail = token, userID, email
	return f.accept, f.acceptErr
}

func (f *fakeAccountOperations) List(_ context.Context, userID string) ([]accounts.Account, error) {
	f.listedFor = userID
	return f.list, nil
}

func TestAccountMembersUsesPrincipalAndMapsMembersAndInvitations(t *testing.T) {
	operations := &fakeAccountOperations{members: accounts.AccountMembers{
		Account:     accounts.Account{ID: "account-1", Name: "Northwind", Slug: "northwind", AccountRole: "owner"},
		Members:     []accounts.Member{{UserID: "user-1", Email: "alex@example.test", Role: "owner", IsOwner: true}},
		Invitations: []accounts.PendingInvitation{{ID: "invite-1", Email: "sam@example.test", Role: "developer", InvitedBy: "user-1", Inviter: "Alex", ExpiresAt: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)}},
		CanInvite:   true,
	}}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	response, err := server.GetAccountMembers(ctx, &controlplanev1.GetAccountMembersRequest{AccountId: "account-1"})
	if err != nil {
		t.Fatalf("GetAccountMembers() error = %v", err)
	}
	if operations.listedFor != "user-1" || operations.accountID != "account-1" {
		t.Fatalf("operation scope = %q/%q", operations.listedFor, operations.accountID)
	}
	if response.GetAccount().GetSlug() != "northwind" || !response.GetCanManageInvitations() {
		t.Fatalf("unexpected account result: %+v", response)
	}
	if len(response.GetMembers()) != 1 || !response.GetMembers()[0].GetIsPrimaryOwner() {
		t.Fatalf("unexpected members: %+v", response.GetMembers())
	}
	if len(response.GetInvitations()) != 1 || response.GetInvitations()[0].GetAccountId() != "account-1" {
		t.Fatalf("unexpected invitations: %+v", response.GetInvitations())
	}
}

func TestInvitationOperationsUseAuthenticatedIdentityAndMapTokenOnce(t *testing.T) {
	operations := &fakeAccountOperations{
		invitation:  accounts.Invitation{ID: "invite-1", Email: "sam@example.test", AccountID: "account-1", Name: "Northwind", Slug: "northwind", Role: "developer", ExpiresAt: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)},
		inviteToken: "one-time-token",
		preview:     accounts.Invitation{ID: "invite-1", Email: "sam@example.test", AccountID: "account-1", Name: "Northwind", Slug: "northwind", Role: "developer", ExpiresAt: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)},
		accept:      accounts.Account{ID: "account-1", Name: "Northwind", Slug: "northwind", AccountRole: "developer"},
	}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1", Email: "sam@example.test"})
	created, err := server.CreateAccountInvitation(ctx, &controlplanev1.CreateAccountInvitationRequest{AccountId: "account-1", Email: "sam@example.test", AccountRole: "developer"})
	if err != nil {
		t.Fatalf("CreateAccountInvitation() error = %v", err)
	}
	if created.GetInvitation().GetToken() != "one-time-token" || operations.inviterID != "user-1" {
		t.Fatalf("unexpected invitation create: %+v / %+v", created, operations)
	}

	preview, err := server.GetInvitation(context.Background(), &controlplanev1.GetInvitationRequest{Token: "one-time-token"})
	if err != nil {
		t.Fatalf("GetInvitation() error = %v", err)
	}
	if preview.GetToken() != "" || operations.inviteRead != "one-time-token" {
		t.Fatalf("preview must not return token: %+v", preview)
	}

	accepted, err := server.AcceptInvitation(ctx, &controlplanev1.AcceptInvitationRequest{Token: "one-time-token"})
	if err != nil {
		t.Fatalf("AcceptInvitation() error = %v", err)
	}
	if accepted.GetId() != "account-1" || operations.acceptUser != "user-1" || operations.acceptEmail != "sam@example.test" {
		t.Fatalf("unexpected accept result: %+v / %+v", accepted, operations)
	}
}

func (f *fakeAccountOperations) CreateTeamAccount(_ context.Context, userID, name, kind string) (accounts.Account, error) {
	f.createdFor, f.createdName, f.createdKind = userID, name, kind
	return f.create, f.createErr
}

func TestListAccountsRequiresPrincipalAndUsesAuthenticatedUser(t *testing.T) {
	operations := &fakeAccountOperations{list: []accounts.Account{{ID: "a1", Name: "Team", Slug: "team", AccountRole: "owner"}}}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := server.ListAccounts(context.Background(), &controlplanev1.ListAccountsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated request code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}

	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	response, err := server.ListAccounts(ctx, &controlplanev1.ListAccountsRequest{})
	if err != nil {
		t.Fatalf("ListAccounts() error = %v", err)
	}
	if operations.listedFor != "user-1" {
		t.Fatalf("queried user = %q, want authenticated user", operations.listedFor)
	}
	if len(response.Accounts) != 1 || response.Accounts[0].GetId() != "a1" || response.Accounts[0].GetAccountRole() != "owner" {
		t.Fatalf("unexpected account response: %+v", response)
	}
}

func TestGetCurrentUserReturnsOnlyTheAuthenticatedPrincipal(t *testing.T) {
	operations := &fakeAccountOperations{current: accounts.User{
		ID: "user-1", Email: "alex@example.test", DisplayName: "Alex", ActiveAccountID: "account-1",
	}}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.GetCurrentUser(context.Background(), &controlplanev1.GetCurrentUserRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated current-user code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	currentUser, err := server.GetCurrentUser(ctx, &controlplanev1.GetCurrentUserRequest{})
	if err != nil {
		t.Fatalf("GetCurrentUser() error = %v", err)
	}
	if currentUser.GetUserId() != "user-1" || currentUser.GetEmail() != "alex@example.test" || currentUser.GetDisplayName() != "Alex" || currentUser.GetActiveAccountId() != "account-1" {
		t.Fatalf("unexpected current user: %+v", currentUser)
	}
	if operations.listedFor != "user-1" {
		t.Fatalf("current-user query used user %q, want authenticated user", operations.listedFor)
	}
}

func TestSetActiveAccountRequiresPrincipalAndUsesAuthenticatedUser(t *testing.T) {
	operations := &fakeAccountOperations{selected: accounts.Account{ID: "account-1", Name: "Northwind", Slug: "northwind", AccountRole: "owner"}}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	request := &controlplanev1.SetActiveAccountRequest{AccountId: "account-1"}
	if _, err := server.SetActiveAccount(context.Background(), request); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated selection code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	response, err := server.SetActiveAccount(ctx, request)
	if err != nil {
		t.Fatalf("SetActiveAccount() error = %v", err)
	}
	if operations.listedFor != "user-1" || operations.accountID != "account-1" || response.GetAccount().GetSlug() != "northwind" {
		t.Fatalf("unexpected account selection: operation=%+v response=%+v", operations, response)
	}
	operations.selectErr = accounts.ErrAccountNotFound
	if _, err := server.SetActiveAccount(ctx, request); status.Code(err) != codes.NotFound {
		t.Fatalf("unknown account selection code = %v, want %v", status.Code(err), codes.NotFound)
	}
}

func TestUpdatePersonalAccountRequiresPrincipalAndPassesFields(t *testing.T) {
	name := "Alex Updated"
	operations := &fakeAccountOperations{updatedPersonal: accounts.Account{ID: "personal-1", Name: name, IsPersonalAccount: true, AccountRole: "owner"}}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.UpdatePersonalAccount(context.Background(), &controlplanev1.UpdatePersonalAccountRequest{Name: &name}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated update code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	updated, err := server.UpdatePersonalAccount(ctx, &controlplanev1.UpdatePersonalAccountRequest{Name: &name})
	if err != nil {
		t.Fatalf("UpdatePersonalAccount() error = %v", err)
	}
	if operations.listedFor != "user-1" || operations.updateName == nil || *operations.updateName != name {
		t.Fatalf("unexpected update scope: %+v", operations)
	}
	if updated.GetName() != name || !updated.GetIsPersonalAccount() {
		t.Fatalf("unexpected account: %+v", updated)
	}
	if _, err := server.UpdatePersonalAccount(ctx, &controlplanev1.UpdatePersonalAccountRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("empty update code = %v, want %v", status.Code(err), codes.InvalidArgument)
	}
}

func TestCreateAccountMapsValidationAndUsesAuthenticatedUser(t *testing.T) {
	operations := &fakeAccountOperations{create: accounts.Account{ID: "a1", Name: "Northwind", Slug: "northwind", AccountRole: "owner"}}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	account, err := server.CreateAccount(ctx, &controlplanev1.CreateAccountRequest{Name: "Northwind"})
	if err != nil {
		t.Fatalf("CreateAccount() error = %v", err)
	}
	if operations.createdFor != "user-1" || operations.createdName != "Northwind" || account.GetSlug() != "northwind" {
		t.Fatalf("unexpected account creation: operations=%+v response=%+v", operations, account)
	}

	operations.createErr = errors.New("database unavailable")
	if _, err := server.CreateAccount(ctx, &controlplanev1.CreateAccountRequest{Name: "Northwind"}); status.Code(err) != codes.Internal {
		t.Fatalf("database error code = %v, want %v", status.Code(err), codes.Internal)
	}
}

func TestCreateAccountPassesTheKindAndAnswersWithIt(t *testing.T) {
	operations := &fakeAccountOperations{create: accounts.Account{ID: "a1", Name: "Shop", AccountRole: "owner", Kind: "customers"}}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	account, err := server.CreateAccount(ctx, &controlplanev1.CreateAccountRequest{Name: "Shop", Kind: "customers"})
	if err != nil {
		t.Fatal(err)
	}
	if operations.createdKind != "customers" || account.GetKind() != "customers" {
		t.Fatalf("kind: asked %q, answered %q", operations.createdKind, account.GetKind())
	}
	// A refused kind is the caller's mistake, not a server error.
	operations.createErr = accounts.ErrInvalidKind
	if _, err := server.CreateAccount(ctx, &controlplanev1.CreateAccountRequest{Name: "Shop", Kind: "everyone"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("invalid kind code = %v, want InvalidArgument", status.Code(err))
	}
}

// A display name whose slug would look like an id is the caller's mistake (issue #230): InvalidArgument with the rule.
func TestCreateAccountRefusesANameWhoseSlugLooksLikeAnId(t *testing.T) {
	refusal := fmt.Errorf("%w: the display name %q", accounts.ErrSlugLooksLikeID, "3f2a9c1e 7b4d 4e8a 9f10 2c5d6e7f8a9b")
	operations := &fakeAccountOperations{createErr: refusal}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	_, err = server.CreateAccount(ctx, &controlplanev1.CreateAccountRequest{Name: "3f2a9c1e 7b4d 4e8a 9f10 2c5d6e7f8a9b"})
	if status.Code(err) != codes.InvalidArgument || !strings.Contains(status.Convert(err).Message(), core.NameIsNoIDRule) {
		t.Fatalf("CreateAccount() = %v, want InvalidArgument naming the rule", err)
	}
}
