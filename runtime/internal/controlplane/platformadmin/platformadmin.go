// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package platformadmin answers what the platform administration area needs: whether a caller is a platform
// administrator, and the account counts of its home page. Who is an administrator is configured for the control plane
// (ROBOTELOS_PLATFORM_ADMINS), as for the fleets and the voice catalog.
package platformadmin

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Service answers for the platform administration area.
type Service struct {
	control    *pgxpool.Pool
	isAdmin    func(userID string) bool
	mcpClients MCPClientDirectory
}

// New returns a service. control is the robotelos_control pool; without it the dashboard is unavailable. isAdmin says who
// is a platform administrator; without it nobody is.
func New(control *pgxpool.Pool, isAdmin func(userID string) bool) *Service {
	return &Service{control: control, isAdmin: isAdmin}
}

// IsAdmin says whether the user is a platform administrator.
func (s *Service) IsAdmin(userID string) bool {
	return userID != "" && s.isAdmin != nil && s.isAdmin(userID)
}

// Counts are the figures of the administration home.
type Counts struct {
	// Accounts is the number of personal accounts, one per user; TeamAccounts the number of team accounts.
	Accounts, TeamAccounts int64
}

// Dashboard returns the account counts to a platform administrator, and nobody else.
func (s *Service) Dashboard(ctx context.Context, userID string) (Counts, error) {
	if !s.IsAdmin(userID) {
		return Counts{}, core.Errorf(core.ErrForbidden, "platform administration is for platform administrators")
	}
	if s.control == nil {
		return Counts{}, core.Errorf(core.ErrFailedPrecondition, "the control database is not configured")
	}
	var c Counts
	if err := s.control.QueryRow(ctx, `SELECT personal, team FROM robotelos_platform_account_counts()`).Scan(&c.Accounts, &c.TeamAccounts); err != nil {
		return Counts{}, fmt.Errorf("read the account counts: %w", err)
	}
	return c, nil
}
