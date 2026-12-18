// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package accountapi adapts account application operations to the versioned
// protobuf Control API.
package accountapi

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/apiaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

type accountOperations interface {
	CurrentUser(context.Context, string) (accounts.User, error)
	List(context.Context, string) ([]accounts.Account, error)
	CreateTeamAccount(ctx context.Context, userID, name, kind string) (accounts.Account, error)
	SetActiveAccount(context.Context, string, string) (accounts.Account, error)
	UpdatePersonalAccount(context.Context, string, *string, *string) (accounts.Account, error)
	DeletePersonalAccount(context.Context, string, string) error
	MembersByAccountID(context.Context, string, string) (accounts.AccountMembers, error)
	CreateInvitation(context.Context, string, string, string, string) (accounts.Invitation, string, error)
	RevokeInvitation(context.Context, string, string, string) error
	GetInvitation(context.Context, string) (accounts.Invitation, error)
	AcceptInvitation(context.Context, string, string, string) (accounts.Account, error)
}

type conversationTokens interface {
	Issue(context.Context, apiidentity.Principal, conversationaccess.Request) (conversationaccess.Token, error)
}

type apiTokens interface {
	Issue(ctx context.Context, principal apiidentity.Principal, accountID string, scopes []string) (apiaccess.Token, error)
}

// Server implements the account protobuf API using the existing account
// operations; it contains no HTTP or page-specific behavior.
type Server struct {
	controlplanev1.UnimplementedAccountsServer
	operations accountOperations
	tokens     conversationTokens
	apiTokens  apiTokens
	logger     *slog.Logger
}

// Option configures optional Control API capabilities.
type Option func(*Server)

// WithConversationAccess enables IssueConversationToken.
func WithConversationAccess(tokens conversationTokens) Option {
	return func(s *Server) { s.tokens = tokens }
}

// WithAPIAccess enables IssueApiToken.
func WithAPIAccess(tokens apiTokens) Option {
	return func(s *Server) { s.apiTokens = tokens }
}

func New(operations accountOperations, logger *slog.Logger, options ...Option) (*Server, error) {
	if operations == nil {
		return nil, errors.New("account operations are required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	server := &Server{operations: operations, logger: logger}
	for _, option := range options {
		option(server)
	}
	return server, nil
}

func (s *Server) GetCurrentUser(ctx context.Context, _ *controlplanev1.GetCurrentUserRequest) (*controlplanev1.CurrentUser, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	user, err := s.operations.CurrentUser(ctx, principal.UserID)
	if errors.Is(err, accounts.ErrUserNotFound) {
		return nil, status.Error(codes.NotFound, "user not found")
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "get current user", "error", err)
		return nil, status.Error(codes.Internal, "user could not be loaded")
	}
	return &controlplanev1.CurrentUser{
		UserId: user.ID, Email: user.Email,
		DisplayName: user.DisplayName, ActiveAccountId: user.ActiveAccountID,
	}, nil
}

func (s *Server) SetActiveAccount(ctx context.Context, request *controlplanev1.SetActiveAccountRequest) (*controlplanev1.SetActiveAccountResponse, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	account, err := s.operations.SetActiveAccount(ctx, principal.UserID, request.GetAccountId())
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return nil, status.Error(codes.NotFound, "account not found")
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "set active account", "error", err)
		return nil, status.Error(codes.Internal, "account could not be selected")
	}
	return &controlplanev1.SetActiveAccountResponse{Account: toProto(account)}, nil
}

func (s *Server) UpdatePersonalAccount(ctx context.Context, request *controlplanev1.UpdatePersonalAccountRequest) (*controlplanev1.Account, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	var name, pictureURL *string
	if request.Name != nil {
		trimmed := strings.TrimSpace(request.GetName())
		name = &trimmed
	}
	if request.PictureUrl != nil {
		trimmed := strings.TrimSpace(request.GetPictureUrl())
		pictureURL = &trimmed
	}
	if name == nil && pictureURL == nil {
		return nil, status.Error(codes.InvalidArgument, "at least one field is required")
	}
	account, err := s.operations.UpdatePersonalAccount(ctx, principal.UserID, name, pictureURL)
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return nil, status.Error(codes.NotFound, "personal account not found")
	}
	if err != nil {
		switch {
		case strings.Contains(err.Error(), "at least one field"):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case strings.Contains(err.Error(), "name must be"):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case errors.Is(err, accounts.ErrInvalidPictureURL):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case strings.Contains(err.Error(), "picture_url"):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		default:
			s.logger.ErrorContext(ctx, "update personal account", "error", err)
			return nil, status.Error(codes.Internal, "personal account could not be updated")
		}
	}
	return toProto(account), nil
}

func (s *Server) DeletePersonalAccount(ctx context.Context, request *controlplanev1.DeletePersonalAccountRequest) (*emptypb.Empty, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	confirmEmail := strings.TrimSpace(request.GetConfirmEmail())
	if confirmEmail == "" {
		return nil, status.Error(codes.InvalidArgument, "confirm email is required")
	}
	err := s.operations.DeletePersonalAccount(ctx, principal.UserID, confirmEmail)
	if errors.Is(err, accounts.ErrUserNotFound) {
		return nil, status.Error(codes.NotFound, "user not found")
	}
	if errors.Is(err, accounts.ErrDeleteEmailMismatch) {
		return nil, status.Error(codes.InvalidArgument, "confirm email does not match")
	}
	if errors.Is(err, accounts.ErrDeleteTeamOwner) || errors.Is(err, accounts.ErrDeleteBlockedByOwnedResource) || errors.Is(err, accounts.ErrIdentityDeletionNotConfigured) {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "delete personal account", "error", err)
		return nil, status.Error(codes.Internal, "personal account could not be deleted")
	}
	return &emptypb.Empty{}, nil
}

func (s *Server) ListAccounts(ctx context.Context, _ *controlplanev1.ListAccountsRequest) (*controlplanev1.ListAccountsResponse, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	accountsList, err := s.operations.List(ctx, principal.UserID)
	if err != nil {
		s.logger.ErrorContext(ctx, "list accounts", "error", err)
		return nil, status.Error(codes.Internal, "accounts could not be loaded")
	}
	response := &controlplanev1.ListAccountsResponse{Accounts: make([]*controlplanev1.Account, 0, len(accountsList))}
	for _, account := range accountsList {
		response.Accounts = append(response.Accounts, toProto(account))
	}
	return response, nil
}

func (s *Server) CreateAccount(ctx context.Context, request *controlplanev1.CreateAccountRequest) (*controlplanev1.Account, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	account, err := s.operations.CreateTeamAccount(ctx, principal.UserID, request.GetName(), request.GetKind())
	if errors.Is(err, accounts.ErrInvalidKind) || errors.Is(err, accounts.ErrSlugLooksLikeID) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "create account", "error", err)
		return nil, status.Error(codes.Internal, "account could not be created")
	}
	return toProto(account), nil
}

func (s *Server) GetAccountMembers(ctx context.Context, request *controlplanev1.GetAccountMembersRequest) (*controlplanev1.AccountMembers, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	result, err := s.operations.MembersByAccountID(ctx, principal.UserID, request.GetAccountId())
	if errors.Is(err, accounts.ErrAccountNotFound) {
		return nil, status.Error(codes.NotFound, "account not found")
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "get account members", "error", err)
		return nil, status.Error(codes.Internal, "account members could not be loaded")
	}
	response := &controlplanev1.AccountMembers{
		Account: toProto(result.Account), CanManageInvitations: result.CanInvite,
		Members:     make([]*controlplanev1.AccountMember, 0, len(result.Members)),
		Invitations: make([]*controlplanev1.AccountInvitation, 0, len(result.Invitations)),
	}
	for _, member := range result.Members {
		response.Members = append(response.Members, &controlplanev1.AccountMember{
			UserId: member.UserID, Email: member.Email, DisplayName: member.DisplayName,
			AccountRole: member.Role, IsPrimaryOwner: member.IsOwner,
		})
	}
	for _, invitation := range result.Invitations {
		response.Invitations = append(response.Invitations, toProtoInvitation(accounts.Invitation{
			ID: invitation.ID, Email: invitation.Email, AccountID: result.Account.ID,
			Name: result.Account.Name, Slug: result.Account.Slug, Role: invitation.Role,
			ExpiresAt: invitation.ExpiresAt,
		}, invitation.InvitedBy, invitation.Inviter, "", invitation.IsExpired))
	}
	return response, nil
}

func (s *Server) CreateAccountInvitation(ctx context.Context, request *controlplanev1.CreateAccountInvitationRequest) (*controlplanev1.CreateAccountInvitationResponse, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	invitation, token, err := s.operations.CreateInvitation(ctx, principal.UserID, request.GetAccountId(), request.GetEmail(), request.GetAccountRole())
	if errors.Is(err, accounts.ErrInvalidInvitation) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if errors.Is(err, accounts.ErrInvitationNotAllowed) {
		return nil, status.Error(codes.PermissionDenied, err.Error())
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "create account invitation", "error", err)
		return nil, status.Error(codes.Internal, "invitation could not be created")
	}
	return &controlplanev1.CreateAccountInvitationResponse{Invitation: toProtoInvitation(invitation, "", "", token, false)}, nil
}

func (s *Server) RevokeAccountInvitation(ctx context.Context, request *controlplanev1.RevokeAccountInvitationRequest) (*controlplanev1.RevokeAccountInvitationResponse, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	err := s.operations.RevokeInvitation(ctx, principal.UserID, request.GetAccountId(), request.GetInvitationId())
	if errors.Is(err, accounts.ErrInvitationNotAllowed) {
		return nil, status.Error(codes.PermissionDenied, err.Error())
	}
	if errors.Is(err, accounts.ErrInvitationNotFound) {
		return nil, status.Error(codes.NotFound, "invitation not found")
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "revoke account invitation", "error", err)
		return nil, status.Error(codes.Internal, "invitation could not be revoked")
	}
	return &controlplanev1.RevokeAccountInvitationResponse{}, nil
}

func (s *Server) GetInvitation(ctx context.Context, request *controlplanev1.GetInvitationRequest) (*controlplanev1.AccountInvitation, error) {
	invitation, err := s.operations.GetInvitation(ctx, request.GetToken())
	if errors.Is(err, accounts.ErrInvitationNotFound) {
		return nil, status.Error(codes.NotFound, "invitation not found")
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "get invitation", "error", err)
		return nil, status.Error(codes.Internal, "invitation could not be loaded")
	}
	return toProtoInvitation(invitation, "", "", "", false), nil
}

func (s *Server) AcceptInvitation(ctx context.Context, request *controlplanev1.AcceptInvitationRequest) (*controlplanev1.Account, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	account, err := s.operations.AcceptInvitation(ctx, request.GetToken(), principal.UserID, principal.Email)
	if errors.Is(err, accounts.ErrInvitationNotFound) {
		return nil, status.Error(codes.NotFound, "invitation not found")
	}
	if errors.Is(err, accounts.ErrInvitationEmailMatch) || errors.Is(err, accounts.ErrInvitationNotAllowed) {
		return nil, status.Error(codes.PermissionDenied, err.Error())
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "accept invitation", "error", err)
		return nil, status.Error(codes.Internal, "invitation could not be accepted")
	}
	return toProto(account), nil
}

func toProto(account accounts.Account) *controlplanev1.Account {
	return &controlplanev1.Account{
		Id: account.ID, Name: account.Name, Slug: account.Slug,
		IsPersonalAccount: account.IsPersonalAccount, AccountRole: account.AccountRole,
		PictureUrl: account.PictureURL, Permissions: account.Permissions, Kind: account.Kind,
	}
}

func toProtoInvitation(invitation accounts.Invitation, invitedBy, inviter, token string, expired bool) *controlplanev1.AccountInvitation {
	return &controlplanev1.AccountInvitation{
		Id: invitation.ID, Email: invitation.Email, AccountRole: invitation.Role,
		InvitedBy: invitedBy, InviterName: inviter, AccountName: invitation.Name,
		AccountSlug: invitation.Slug, AccountId: invitation.AccountID, Token: token,
		ExpiresAt: timestamppb.New(invitation.ExpiresAt), IsExpired: expired,
	}
}

func (s *Server) IssueConversationToken(ctx context.Context, request *controlplanev1.IssueConversationTokenRequest) (*controlplanev1.ConversationToken, error) {
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if s.tokens == nil {
		return nil, status.Error(codes.FailedPrecondition, "conversation access is not configured")
	}
	token, err := s.tokens.Issue(ctx, principal, conversationaccess.Request{
		AccountID: request.GetAccountId(), Environment: request.GetEnvironment(), FleetID: request.GetFleetId(),
	})
	switch {
	case errors.Is(err, accounts.ErrAccountNotFound):
		return nil, status.Error(codes.NotFound, "account not found")
	case errors.Is(err, conversationaccess.ErrFleetNotFound):
		return nil, status.Error(codes.NotFound, "no active fleet of this account serves the environment")
	case errors.Is(err, conversationaccess.ErrInvalidRequest):
		return nil, status.Error(codes.InvalidArgument, "the environment must be dev, stg or prod and the fleet must be given by its id")
	case errors.Is(err, conversationaccess.ErrEnvironmentUnavailable):
		return nil, status.Error(codes.InvalidArgument, "the environment is not one of the account's enabled environments")
	case errors.Is(err, conversationaccess.ErrFleetAmbiguous):
		return nil, status.Error(codes.InvalidArgument, "more than one fleet serves the environment; name the fleet")
	case errors.Is(err, conversationaccess.ErrProductionNeedsSigner):
		return nil, status.Error(codes.FailedPrecondition, "production conversation tokens need an asymmetric signing key")
	case errors.Is(err, conversationaccess.ErrNotConfigured):
		return nil, status.Error(codes.FailedPrecondition, "conversation access is not configured")
	case err != nil:
		s.logger.ErrorContext(ctx, "issue conversation token", "error", err)
		return nil, status.Error(codes.Internal, "conversation access could not be issued")
	}
	return &controlplanev1.ConversationToken{
		AccessToken: token.AccessToken, TokenType: token.TokenType, ExpiresAt: timestamppb.New(token.ExpiresAt),
		ParticipantId: token.ParticipantID, AccountId: token.AccountID,
	}, nil
}

// IssueApiToken issues a token for the Control API itself. Only an identity provider's token can ask: a token that was itself
// issued for the API (its membership is a claim) cannot renew itself or raise its own scopes.
func (s *Server) IssueApiToken(ctx context.Context, request *controlplanev1.IssueApiTokenRequest) (*controlplanev1.ApiToken, error) { //nolint:revive // the name is fixed by the generated gRPC interface
	principal, ok := apiidentity.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if principal.Claimed() {
		return nil, status.Error(codes.PermissionDenied, "a token for the API cannot issue another token")
	}
	if s.apiTokens == nil {
		return nil, status.Error(codes.FailedPrecondition, "API tokens are not configured")
	}
	token, err := s.apiTokens.Issue(ctx, principal, request.GetAccountId(), request.GetScopes())
	switch {
	case errors.Is(err, accounts.ErrAccountNotFound):
		return nil, status.Error(codes.NotFound, "account not found")
	case errors.Is(err, apiaccess.ErrInvalidRequest):
		return nil, status.Error(codes.InvalidArgument, "the request names a scope that is not registered, or none")
	case err != nil:
		s.logger.ErrorContext(ctx, "issue API token", "error", err)
		return nil, status.Error(codes.Internal, "the API token could not be issued")
	}
	return &controlplanev1.ApiToken{
		AccessToken: token.AccessToken, TokenType: token.TokenType, ExpiresAt: timestamppb.New(token.ExpiresAt),
		AccountId: token.AccountID, Role: token.Role, Scopes: token.Scopes,
	}, nil
}
