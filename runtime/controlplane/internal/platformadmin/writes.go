// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformadmin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// NewTeamAccount is what a platform administrator names to create a team account: its name, a slug that is free, and
// the email of an existing user who becomes its owner.
// Kind is "members" or "customers" (ADR 0041 point 8); empty means members.
type NewTeamAccount struct{ Name, Slug, OwnerEmail, Kind string }

// Invitation is an invitation to a team account, as the platform administrator made it.
type Invitation struct {
	ID, Email, AccountID, Role string
	ExpiresAt                  time.Time
}

// CreateTeamAccount creates a team account for an existing user, and records who did it in the account's audit trail.
func (s *Service) CreateTeamAccount(ctx context.Context, userID string, n NewTeamAccount) (AccountSummary, error) {
	if err := s.requireControl(userID); err != nil {
		return AccountSummary{}, err
	}
	// Checked before the database function, which maps only its own codes (issue #230).
	if err := core.CheckNameIsNoID(n.Slug); err != nil {
		return AccountSummary{}, err
	}
	kind := n.Kind
	if kind == "" {
		kind = "members"
	}
	var id string
	err := s.control.QueryRow(ctx, `SELECT robotelos_platform_create_team_account($1, $2, $3, $4, $5)::text`, userID, n.Name, n.Slug, n.OwnerEmail, kind).Scan(&id)
	switch core.PgCode(err) {
	case "":
	case "23505":
		return AccountSummary{}, core.Errorf(core.ErrConflict, "an account with that slug already exists")
	case "22023", "P0002":
		return AccountSummary{}, core.Errorf(core.ErrInvalid, "%s", pgMessage(err))
	default:
		return AccountSummary{}, fmt.Errorf("create the team account: %w", err)
	}
	if err != nil {
		return AccountSummary{}, fmt.Errorf("create the team account: %w", err)
	}
	d, err := s.Account(ctx, userID, id)
	if err != nil {
		return AccountSummary{}, err
	}
	return d.Account, nil
}

// Invite invites an email to a team account with a role. It returns the invitation and the bearer token once; only the
// token's hash is stored. Inviting the same email again replaces the pending invitation.
func (s *Service) Invite(ctx context.Context, userID, accountID, email, role string) (Invitation, string, error) {
	if err := s.requireControl(userID); err != nil {
		return Invitation{}, "", err
	}
	if !core.IsUUID(accountID) {
		return Invitation{}, "", core.Errorf(core.ErrNotFound, "account not found")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return Invitation{}, "", fmt.Errorf("generate an invitation token: %w", err)
	}
	hash := sha256.Sum256(raw[:])
	var in Invitation
	err := s.control.QueryRow(ctx, `SELECT id::text, email, account_id::text, role, expires_at FROM robotelos_platform_invite($1, $2, $3, $4, $5)`,
		userID, accountID, email, role, hash[:]).Scan(&in.ID, &in.Email, &in.AccountID, &in.Role, &in.ExpiresAt)
	switch core.PgCode(err) {
	case "":
	case "P0002":
		return Invitation{}, "", core.Errorf(core.ErrNotFound, "account not found")
	case "22023":
		return Invitation{}, "", core.Errorf(core.ErrInvalid, "%s", pgMessage(err))
	default:
		return Invitation{}, "", fmt.Errorf("invite to the account: %w", err)
	}
	if err != nil {
		return Invitation{}, "", fmt.Errorf("invite to the account: %w", err)
	}
	return in, base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// pgMessage is the message a definer function raised for the caller: it says what was wrong with the input.
func pgMessage(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.Message
	}
	return err.Error()
}

// UpdateMemberRole changes the role of a member of a team account. The primary owner keeps the owner role, and a
// personal account has no roles to change.
func (s *Service) UpdateMemberRole(ctx context.Context, userID, accountID, memberID, role string) error {
	if err := s.requireControl(userID); err != nil {
		return err
	}
	if !core.IsUUID(accountID) || !core.IsUUID(memberID) {
		return core.Errorf(core.ErrNotFound, "account or member not found")
	}
	_, err := s.control.Exec(ctx, `SELECT robotelos_platform_update_member_role($1, $2, $3, $4)`, userID, accountID, memberID, role)
	switch core.PgCode(err) {
	case "":
		if err != nil {
			return fmt.Errorf("change the role: %w", err)
		}
		return nil
	case "P0002":
		return core.Errorf(core.ErrNotFound, "%s", pgMessage(err))
	case "22023":
		return core.Errorf(core.ErrInvalid, "%s", pgMessage(err))
	default:
		return fmt.Errorf("change the role: %w", err)
	}
}

// DeleteAccount deletes a team account and everything it owns. The caller types the account's slug to confirm. A
// personal account is not deleted here, and an account that still has an active deployment is refused: retire the
// deployments first. The deletion is kept in the platform audit trail, which no account owns.
func (s *Service) DeleteAccount(ctx context.Context, userID, accountID, confirmSlug string) error {
	if err := s.requireControl(userID); err != nil {
		return err
	}
	if !core.IsUUID(accountID) {
		return core.Errorf(core.ErrNotFound, "account not found")
	}
	_, err := s.control.Exec(ctx, `SELECT robotelos_platform_delete_account($1, $2, $3)`, userID, accountID, confirmSlug)
	switch core.PgCode(err) {
	case "":
		if err != nil {
			return fmt.Errorf("delete the account: %w", err)
		}
		return nil
	case "P0002":
		return core.Errorf(core.ErrNotFound, "%s", pgMessage(err))
	case "22023":
		return core.Errorf(core.ErrInvalid, "%s", pgMessage(err))
	case "55000":
		return core.Errorf(core.ErrFailedPrecondition, "%s", pgMessage(err))
	default:
		return fmt.Errorf("delete the account: %w", err)
	}
}
