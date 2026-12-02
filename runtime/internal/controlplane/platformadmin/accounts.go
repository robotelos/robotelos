// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformadmin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// AccountSummary is one account as the platform administration lists it.
type AccountSummary struct {
	ID, Name, Slug          string
	Personal                bool
	OwnerUserID, OwnerEmail string
	CreatedAt               time.Time
	Members                 int64
}

// Member is one member of an account.
type Member struct {
	UserID, Email, DisplayName, Role string
	CreatedAt                        time.Time
	IsPrimaryOwner                   bool
}

// AccountDetail is an account with its members.
type AccountDetail struct {
	Account AccountSummary
	Members []Member
}

// AccountQuery selects a page of accounts. Type is all, team or personal; Query matches the name, the slug and the
// owner's email, ignoring case. Pages count from 1, as the platform accounts table does.
type AccountQuery struct {
	Query, Type    string
	Page, PageSize int
}

// AccountList is one page of accounts and the number of accounts that match.
type AccountList struct {
	Accounts []AccountSummary
	Total    int64
}

const maxPageSize = 100

// ListAccounts lists the accounts of every tenant to a platform administrator, and nobody else.
func (s *Service) ListAccounts(ctx context.Context, userID string, q AccountQuery) (AccountList, error) {
	if err := s.requireControl(userID); err != nil {
		return AccountList{}, err
	}
	if q.Type != "all" && q.Type != "team" && q.Type != "personal" {
		return AccountList{}, core.Errorf(core.ErrInvalid, "the account type is all, team or personal")
	}
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > maxPageSize {
		return AccountList{}, core.Errorf(core.ErrInvalid, "the page starts at 1 and holds 1 to %d accounts", maxPageSize)
	}
	rows, err := s.control.Query(ctx, `SELECT id::text, name, coalesce(slug, ''), is_personal_account, primary_owner_user_id::text, owner_email, created_at, members, total
		FROM robotelos_platform_list_accounts($1, $2, $3, $4)`, q.Query, q.Type, q.PageSize, (q.Page-1)*q.PageSize)
	if err != nil {
		return AccountList{}, fmt.Errorf("list accounts: %w", err)
	}
	defer rows.Close()
	out := AccountList{Accounts: []AccountSummary{}}
	for rows.Next() {
		var a AccountSummary
		if err := rows.Scan(&a.ID, &a.Name, &a.Slug, &a.Personal, &a.OwnerUserID, &a.OwnerEmail, &a.CreatedAt, &a.Members, &out.Total); err != nil {
			return AccountList{}, fmt.Errorf("read an account: %w", err)
		}
		out.Accounts = append(out.Accounts, a)
	}
	if err := rows.Err(); err != nil {
		return AccountList{}, fmt.Errorf("list accounts: %w", err)
	}
	return out, nil
}

// Account returns one account and its members to a platform administrator, and nobody else.
func (s *Service) Account(ctx context.Context, userID, id string) (AccountDetail, error) {
	if err := s.requireControl(userID); err != nil {
		return AccountDetail{}, err
	}
	if !core.IsUUID(id) {
		return AccountDetail{}, core.Errorf(core.ErrNotFound, "account not found")
	}
	var d AccountDetail
	a := &d.Account
	err := s.control.QueryRow(ctx, `SELECT id::text, name, coalesce(slug, ''), is_personal_account, primary_owner_user_id::text, owner_email, created_at, members
		FROM robotelos_platform_account($1)`, id).Scan(&a.ID, &a.Name, &a.Slug, &a.Personal, &a.OwnerUserID, &a.OwnerEmail, &a.CreatedAt, &a.Members)
	if errors.Is(err, pgx.ErrNoRows) {
		return AccountDetail{}, core.Errorf(core.ErrNotFound, "account not found")
	}
	if err != nil {
		return AccountDetail{}, fmt.Errorf("read the account: %w", err)
	}
	rows, err := s.control.Query(ctx, `SELECT user_id::text, email, coalesce(display_name, ''), account_role, created_at, is_primary_owner
		FROM robotelos_platform_account_members($1)`, id)
	if err != nil {
		return AccountDetail{}, fmt.Errorf("read the members: %w", err)
	}
	defer rows.Close()
	d.Members = []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Email, &m.DisplayName, &m.Role, &m.CreatedAt, &m.IsPrimaryOwner); err != nil {
			return AccountDetail{}, fmt.Errorf("read a member: %w", err)
		}
		d.Members = append(d.Members, m)
	}
	if err := rows.Err(); err != nil {
		return AccountDetail{}, fmt.Errorf("read the members: %w", err)
	}
	return d, nil
}

// requireControl refuses a caller who is not a platform administrator and a server without a control database.
func (s *Service) requireControl(userID string) error {
	if !s.IsAdmin(userID) {
		return core.Errorf(core.ErrForbidden, "platform administration is for platform administrators")
	}
	if s.control == nil {
		return core.Errorf(core.ErrFailedPrecondition, "the control database is not configured")
	}
	return nil
}
