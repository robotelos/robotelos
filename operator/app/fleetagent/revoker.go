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
	if err := secretrevoke.CheckRole(pctx, pool); err != nil { // tested against PostgreSQL in runtime/dataplane/fleetsecrets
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
