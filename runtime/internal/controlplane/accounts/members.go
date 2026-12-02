// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type Member struct {
	UserID      string `json:"user_id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name,omitempty"`
	Role        string `json:"account_role"`
	IsOwner     bool   `json:"is_primary_owner"`
}

type PendingInvitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	InvitedBy string    `json:"invited_by,omitempty"`
	Inviter   string    `json:"inviter_name,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	IsExpired bool      `json:"is_expired"`
}

type AccountMembers struct {
	Account     Account             `json:"account"`
	Members     []Member            `json:"members"`
	Invitations []PendingInvitation `json:"invitations"`
	CanInvite   bool                `json:"can_manage_invitations"`
}

// MembersByAccountID loads members and, when authorized, pending invitations
// for a team account using its stable ID and transaction-local RLS context.
func (s *Service) MembersByAccountID(ctx context.Context, userID, accountID string) (AccountMembers, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AccountMembers{}, fmt.Errorf("begin account members query: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return AccountMembers{}, fmt.Errorf("set account members identity: %w", err)
	}
	var result AccountMembers
	var resolvedID string
	err = tx.QueryRow(ctx, `
		SELECT a.id, a.name, COALESCE(a.slug, ''), a.is_personal_account, m.account_role,
		       EXISTS (SELECT 1 FROM role_permissions p WHERE p.role = m.account_role AND p.permission = 'invites.manage')
		FROM accounts a JOIN accounts_memberships m ON m.account_id = a.id AND m.user_id = $1
		WHERE a.id::text = $2 AND NOT a.is_personal_account`, userID, accountID).Scan(&resolvedID, &result.Account.Name, &result.Account.Slug, &result.Account.IsPersonalAccount, &result.Account.AccountRole, &result.CanInvite)
	if errors.Is(err, pgx.ErrNoRows) {
		return AccountMembers{}, ErrAccountNotFound
	}
	if err != nil {
		return AccountMembers{}, fmt.Errorf("find account membership: %w", err)
	}
	result.Account.ID = resolvedID
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, resolvedID); err != nil {
		return AccountMembers{}, fmt.Errorf("set selected account context: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT m.user_id, u.email, COALESCE(u.display_name, ''), m.account_role,
		       a.primary_owner_user_id = m.user_id
		FROM accounts_memberships m
		JOIN robotelos_users u ON u.user_id = m.user_id
		JOIN accounts a ON a.id = m.account_id
		WHERE m.account_id = $1
		ORDER BY (a.primary_owner_user_id = m.user_id) DESC, lower(u.email)`, resolvedID)
	if err != nil {
		return AccountMembers{}, fmt.Errorf("query account members: %w", err)
	}
	for rows.Next() {
		var member Member
		if err := rows.Scan(&member.UserID, &member.Email, &member.DisplayName, &member.Role, &member.IsOwner); err != nil {
			rows.Close()
			return AccountMembers{}, fmt.Errorf("scan account member: %w", err)
		}
		result.Members = append(result.Members, member)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return AccountMembers{}, fmt.Errorf("iterate account members: %w", err)
	}
	rows.Close()
	if result.CanInvite {
		rows, err = tx.Query(ctx, `
			SELECT i.id, i.email, i.role, COALESCE(i.invited_by::text, ''),
			       COALESCE(u.display_name, u.email, ''), i.expires_at, i.expires_at <= now()
			FROM invitations i
			LEFT JOIN robotelos_users u ON u.user_id = i.invited_by
			WHERE i.account_id = $1 AND i.status = 'pending'
			ORDER BY i.created_at DESC`, resolvedID)
		if err != nil {
			return AccountMembers{}, fmt.Errorf("query account invitations: %w", err)
		}
		for rows.Next() {
			var invitation PendingInvitation
			if err := rows.Scan(&invitation.ID, &invitation.Email, &invitation.Role, &invitation.InvitedBy, &invitation.Inviter, &invitation.ExpiresAt, &invitation.IsExpired); err != nil {
				rows.Close()
				return AccountMembers{}, fmt.Errorf("scan account invitation: %w", err)
			}
			result.Invitations = append(result.Invitations, invitation)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return AccountMembers{}, fmt.Errorf("iterate account invitations: %w", err)
		}
		rows.Close()
	}
	if result.Members == nil {
		result.Members = []Member{}
	}
	if result.Invitations == nil {
		result.Invitations = []PendingInvitation{}
	}
	if err := tx.Commit(ctx); err != nil {
		return AccountMembers{}, fmt.Errorf("commit account members query: %w", err)
	}
	return result, nil
}

// RevokeInvitation revokes one pending invitation if the caller has the
// existing invites.manage role permission for its account.
func (s *Service) RevokeInvitation(ctx context.Context, userID, accountID, invitationID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin invitation revocation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return fmt.Errorf("set invitation revocation identity: %w", err)
	}
	var authorized bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM accounts_memberships m
			JOIN role_permissions p ON p.role = m.account_role AND p.permission = 'invites.manage'
			WHERE m.account_id = $1 AND m.user_id = $2
		)`, accountID, userID).Scan(&authorized)
	if err != nil {
		return fmt.Errorf("authorize invitation revocation: %w", err)
	}
	if !authorized {
		return ErrInvitationNotAllowed
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, accountID); err != nil {
		return fmt.Errorf("set invitation revocation account: %w", err)
	}
	var revokedID string
	err = tx.QueryRow(ctx, `UPDATE invitations SET status = 'revoked', revoked_at = now(), updated_at = now() WHERE id = $1 AND account_id = $2 AND status = 'pending' RETURNING id`, invitationID, accountID).Scan(&revokedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvitationNotFound
	}
	if err != nil {
		return fmt.Errorf("revoke invitation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit invitation revocation: %w", err)
	}
	return nil
}
