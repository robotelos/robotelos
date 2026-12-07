// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/secretrevoke"
)

// revokerRole is the role whose INSERT on fleet_secret_revocations the revoker login uses.
const revokerRole = "robotelos_secret_revoker"

// storeRevoker is what the adapter needs of secretrevoke.Revoker.
type storeRevoker interface {
	Revoke(ctx context.Context, rv secretrevoke.Revocation) error
}

// revokerAdapter makes a secretrevoke.Revoker the agent's fleet.SecretRevoker. It passes the revocation as it came and
// the revoker's error as it is (secretrevoke errors carry no reference, id or value; ErrOutcomeUnknown stays visible).
type revokerAdapter struct{ r storeRevoker }

func (a revokerAdapter) Revoke(ctx context.Context, r fleet.SecretRevocation) error {
	return a.r.Revoke(ctx, secretrevoke.Revocation{AccountID: r.AccountID, Environment: r.Environment, SecretRef: r.SecretRef, VersionID: r.VersionID}) //nolint:wrapcheck // passed on as it is, see above
}

// checkRevokerRole refuses a pool whose login is not held to the revoker's one right: it looks at session_user (who
// logged in) and current_user (who the statements run as): neither may be a superuser or bypass row-level security, and
// both must be able to use the privileges of robotelos_secret_revoker. The message names the problem and never the URL
// or the password.
func checkRevokerRole(ctx context.Context, pool *pgxpool.Pool) error {
	var super, bypass bool
	if err := pool.QueryRow(ctx, `SELECT COALESCE(bool_or(rolsuper), true), COALESCE(bool_or(rolbypassrls), true)
		FROM pg_roles WHERE rolname IN (session_user, current_user)`).Scan(&super, &bypass); err != nil {
		return errors.New("revoker database: cannot read the role of the login")
	}
	if super {
		return errors.New("revoker database: the login is a superuser; use a login that is a member of " + revokerRole)
	}
	if bypass {
		return errors.New("revoker database: the login bypasses row-level security; use a login that is a member of " + revokerRole)
	}
	var sessionMember, currentMember bool
	if err := pool.QueryRow(ctx, `SELECT pg_has_role(session_user, $1, 'USAGE'), pg_has_role(current_user, $1, 'USAGE')`,
		revokerRole).Scan(&sessionMember, &currentMember); err != nil {
		return errors.New("revoker database: cannot read the membership of the login (is the data schema migrated?)")
	}
	if !sessionMember || !currentMember {
		return errors.New("revoker database: the login is not a member of " + revokerRole)
	}
	return nil
}

// newRevoker opens the revoker's own pool, checks its login and returns the agent's revoker and the function that closes
// the pool. Without a configured URL it returns no revoker: the agent then reports every revocation UNRESOLVED.
func newRevoker(ctx context.Context, url string) (fleet.SecretRevoker, func(), error) {
	if url == "" {
		return nil, func() {}, nil
	}
	poolCfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, nil, errors.New("revoker database: the URL is not valid") // the parse error could show the password
	}
	poolCfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("revoker database: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("revoker database: cannot connect: %w", err)
	}
	if err := checkRevokerRole(pctx, pool); err != nil {
		pool.Close()
		return nil, nil, err
	}
	r, err := secretrevoke.NewRevoker(pool)
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("revoker database: %w", err)
	}
	return revokerAdapter{r}, pool.Close, nil
}
