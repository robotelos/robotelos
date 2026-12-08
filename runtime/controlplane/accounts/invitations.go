// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	ErrInvitationNotAllowed = errors.New("invitation is not allowed")
	ErrInvitationNotFound   = errors.New("invitation is invalid or expired")
	ErrInvitationEmailMatch = errors.New("sign in with the email address the invitation was sent to")
	ErrInvalidInvitation    = errors.New("invitation email and role are required")
)

// Invitation contains the reusable parts of the earlier invitations record.
// The bearer token is returned separately only when creating an invitation.
type Invitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	AccountID string    `json:"account_id"`
	Name      string    `json:"account_name"`
	Slug      string    `json:"account_slug"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CreateInvitation creates or refreshes a pending, seven-day invitation. It
// returns the raw bearer token once; only its SHA-256 hash is persisted.
func (s *Service) CreateInvitation(ctx context.Context, inviterID, accountID, email, role string) (Invitation, string, error) {
	inviterID = strings.TrimSpace(inviterID)
	accountID = strings.TrimSpace(accountID)
	role = strings.TrimSpace(role)
	if !validInvitationRole(role) {
		return Invitation{}, "", ErrInvalidInvitation
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if inviterID == "" || accountID == "" {
		return Invitation{}, "", ErrInvitationNotAllowed
	}
	if _, err := uuid.Parse(inviterID); err != nil {
		return Invitation{}, "", ErrInvitationNotAllowed
	}
	if _, err := uuid.Parse(accountID); err != nil {
		return Invitation{}, "", ErrInvalidInvitation
	}

	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return Invitation{}, "", fmt.Errorf("generate invitation token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes[:])
	tokenHash := sha256.Sum256(tokenBytes[:])
	invitationID := uuid.NewString()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Invitation{}, "", fmt.Errorf("begin invitation transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, inviterID); err != nil {
		return Invitation{}, "", fmt.Errorf("set invitation actor: %w", err)
	}
	var accountName, accountSlug string
	var isPersonal, canInvite bool
	var inviterLevel, targetLevel int
	err = tx.QueryRow(ctx, `
		SELECT a.name, COALESCE(a.slug, ''), a.is_personal_account,
		       inviter_role.hierarchy_level, target_role.hierarchy_level,
		       EXISTS (SELECT 1 FROM role_permissions p WHERE p.role = inviter_role.name AND p.permission = 'invites.manage')
		FROM accounts a
		JOIN accounts_memberships m ON m.account_id = a.id AND m.user_id = $2
		JOIN roles inviter_role ON inviter_role.name = m.account_role
		JOIN roles target_role ON target_role.name = $3
		WHERE a.id = $1`, accountID, inviterID, role).Scan(&accountName, &accountSlug, &isPersonal, &inviterLevel, &targetLevel, &canInvite)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, "", ErrInvitationNotAllowed
	}
	if err != nil {
		return Invitation{}, "", fmt.Errorf("authorize account invitation: %w", err)
	}
	if isPersonal || !canInvite || inviterLevel > targetLevel {
		return Invitation{}, "", ErrInvitationNotAllowed
	}
	if _, err := tx.Exec(ctx, `UPDATE invitations SET status = 'expired', updated_at = now() WHERE account_id = $1 AND lower(email) = $2 AND status = 'pending' AND expires_at <= now()`, accountID, email); err != nil {
		return Invitation{}, "", fmt.Errorf("expire previous invitation: %w", err)
	}
	var invitation Invitation
	err = tx.QueryRow(ctx, `
		INSERT INTO invitations (id, email, account_id, invited_by, role, invite_token_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, now() + interval '7 days')
		ON CONFLICT (lower(email), account_id) WHERE status = 'pending'
		DO UPDATE SET id = EXCLUDED.id, invited_by = EXCLUDED.invited_by, role = EXCLUDED.role,
		              invite_token_hash = EXCLUDED.invite_token_hash, created_at = now(),
		              updated_at = now(), expires_at = EXCLUDED.expires_at,
		              accepted_at = NULL, accepted_by_user_id = NULL, revoked_at = NULL
		RETURNING id, email, account_id, role, expires_at`, invitationID, email, accountID, inviterID, role, tokenHash[:]).Scan(&invitation.ID, &invitation.Email, &invitation.AccountID, &invitation.Role, &invitation.ExpiresAt)
	if err != nil {
		return Invitation{}, "", fmt.Errorf("insert account invitation: %w", err)
	}
	invitation.Name = accountName
	invitation.Slug = accountSlug
	if err := tx.Commit(ctx); err != nil {
		return Invitation{}, "", fmt.Errorf("commit account invitation: %w", err)
	}
	return invitation, token, nil
}

// GetInvitation returns a minimal invitation preview to a bearer of the token.
func (s *Service) GetInvitation(ctx context.Context, token string) (Invitation, error) {
	hash, err := hashInvitationToken(token)
	if err != nil {
		return Invitation{}, ErrInvitationNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Invitation{}, fmt.Errorf("begin invitation lookup: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.invite_token_hash', $1, true)`, hex.EncodeToString(hash[:])); err != nil {
		return Invitation{}, fmt.Errorf("set invitation lookup token: %w", err)
	}
	var invitation Invitation
	err = tx.QueryRow(ctx, `
		SELECT i.id, i.email, i.account_id, a.name, COALESCE(a.slug, ''), i.role, i.expires_at
		FROM invitations i JOIN accounts a ON a.id = i.account_id
		WHERE i.invite_token_hash = $1 AND i.status = 'pending' AND i.expires_at > now()`, hash[:]).Scan(&invitation.ID, &invitation.Email, &invitation.AccountID, &invitation.Name, &invitation.Slug, &invitation.Role, &invitation.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, ErrInvitationNotFound
	}
	if err != nil {
		return Invitation{}, fmt.Errorf("load invitation preview: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Invitation{}, fmt.Errorf("commit invitation lookup: %w", err)
	}
	return invitation, nil
}

// AcceptInvitation atomically records acceptance and adds the member. The
// caller supplies the verified email from its server-side OIDC session.
func (s *Service) AcceptInvitation(ctx context.Context, token, userID, verifiedEmail string) (Account, error) {
	hash, err := hashInvitationToken(token)
	if err != nil {
		return Account{}, ErrInvitationNotFound
	}
	userID = strings.TrimSpace(userID)
	verifiedEmail = strings.ToLower(strings.TrimSpace(verifiedEmail))
	if userID == "" || verifiedEmail == "" {
		return Account{}, ErrInvitationNotAllowed
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Account{}, fmt.Errorf("begin invitation acceptance: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true), set_config('robotelos.user_email', $2, true), set_config('robotelos.invite_token_hash', $3, true)`, userID, verifiedEmail, hex.EncodeToString(hash[:])); err != nil {
		return Account{}, fmt.Errorf("set invitation acceptance identity: %w", err)
	}
	var invitationID, email, status, acceptedBy, role string
	var accountID string
	var expiresAt time.Time
	err = tx.QueryRow(ctx, `SELECT id, email, account_id, role, status, COALESCE(accepted_by_user_id::text, ''), expires_at FROM invitations WHERE invite_token_hash = $1`, hash[:]).Scan(&invitationID, &email, &accountID, &role, &status, &acceptedBy, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrInvitationNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("load invitation for acceptance: %w", err)
	}
	if !strings.EqualFold(email, verifiedEmail) {
		return Account{}, ErrInvitationEmailMatch
	}
	if status == "accepted" && acceptedBy == userID {
		return loadAcceptedAccount(ctx, tx, accountID, role)
	}
	if status != "pending" || !expiresAt.After(time.Now()) {
		return Account{}, ErrInvitationNotFound
	}
	var acceptedAccountID string
	err = tx.QueryRow(ctx, `UPDATE invitations SET status = 'accepted', accepted_at = now(), accepted_by_user_id = $2, updated_at = now() WHERE id = $1 AND status = 'pending' AND expires_at > now() RETURNING account_id`, invitationID, userID).Scan(&acceptedAccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrInvitationNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("record invitation acceptance: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role, created_by, updated_by) VALUES ($1, $2, $3, $1, $1) ON CONFLICT (user_id, account_id) DO NOTHING`, userID, acceptedAccountID, role); err != nil {
		return Account{}, fmt.Errorf("add invited account member: %w", err)
	}
	return loadAcceptedAccount(ctx, tx, acceptedAccountID, role)
}

func loadAcceptedAccount(ctx context.Context, tx pgx.Tx, accountID, role string) (Account, error) {
	var account Account
	err := tx.QueryRow(ctx, `SELECT id, name, COALESCE(slug, ''), is_personal_account FROM accounts WHERE id = $1`, accountID).Scan(&account.ID, &account.Name, &account.Slug, &account.IsPersonalAccount)
	if err != nil {
		return Account{}, fmt.Errorf("load joined account: %w", err)
	}
	account.AccountRole = role
	if account.Permissions, err = permissionsOfRole(ctx, tx, role); err != nil {
		return Account{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Account{}, fmt.Errorf("commit invitation acceptance: %w", err)
	}
	return account, nil
}

func hashInvitationToken(token string) ([32]byte, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(token))
	if err != nil || len(decoded) != 32 {
		return [32]byte{}, errors.New("invalid invitation token")
	}
	return sha256.Sum256(decoded), nil
}

func validInvitationRole(role string) bool {
	switch role {
	case "owner", "maintainer", "developer", "reporter", "operator":
		return true
	default:
		return false
	}
}
