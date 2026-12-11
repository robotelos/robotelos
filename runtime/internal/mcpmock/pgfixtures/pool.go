// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgfixtures

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolConfig is the pool configuration of a mock that serves the account: every connection carries the setting
// robotelos.account_id = account as a startup parameter, so the policies of the mock's tables see that account on
// every statement. The errors do not repeat the URL, which may hold a password.
func PoolConfig(dsn, account string) (*pgxpool.Config, error) {
	if _, err := uuid.Parse(account); err != nil {
		return nil, fmt.Errorf("pgfixtures: the account %q is not a UUID", account)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("pgfixtures: the database URL cannot be parsed")
	}
	cfg.ConnConfig.RuntimeParams["robotelos.account_id"] = account
	return cfg, nil
}

// CheckRole refuses a login the mock must not use: a superuser or a role that bypasses row-level security (either
// would see every account), and a login that is not a member of MockRole (as session and as current user). Its
// errors are fixed texts that name neither the login nor the driver's error.
func CheckRole(ctx context.Context, db Querier) error {
	var super, bypass bool
	if err := db.QueryRow(ctx, `SELECT COALESCE(bool_or(rolsuper), true), COALESCE(bool_or(rolbypassrls), true)
		FROM pg_roles WHERE rolname IN (session_user, current_user)`).Scan(&super, &bypass); err != nil {
		return errors.New("mcp mock database: cannot read the role of the login")
	}
	if super {
		return errors.New("mcp mock database: the login is a superuser; use a login that is a member of " + MockRole)
	}
	if bypass {
		return errors.New("mcp mock database: the login bypasses row-level security; use a login that is a member of " + MockRole)
	}
	var sessionMember, currentMember bool
	if err := db.QueryRow(ctx, `SELECT pg_has_role(session_user, $1, 'USAGE'), pg_has_role(current_user, $1, 'USAGE')`,
		MockRole).Scan(&sessionMember, &currentMember); err != nil {
		return errors.New("mcp mock database: cannot read the membership of the login (is the control schema migrated?)")
	}
	if !sessionMember || !currentMember {
		return errors.New("mcp mock database: the login is not a member of " + MockRole)
	}
	return nil
}
