//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package core_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/pgdsn"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

// holdRow takes FOR UPDATE on the probe row in a second session and returns its release.
func holdRow(t *testing.T, env *platformtest.Env) (release func()) {
	t.Helper()
	env.Exec(`CREATE TABLE lock_probe (id int PRIMARY KEY, n int NOT NULL DEFAULT 0)`)
	env.Exec(`INSERT INTO lock_probe (id) VALUES (1)`)
	env.Exec(`GRANT SELECT, UPDATE ON lock_probe TO robotelos_app`)
	ctx := context.Background()
	holder, err := env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT id FROM lock_probe WHERE id = 1 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	released := false
	release = func() {
		if !released {
			released = true
			_ = holder.Rollback(ctx)
		}
	}
	t.Cleanup(release)
	return release
}

func lockProbe(calls *int) func(context.Context, pgx.Tx) error {
	return func(ctx context.Context, tx pgx.Tx) error {
		*calls++
		_, err := tx.Exec(ctx, `SELECT id FROM lock_probe WHERE id = 1 FOR UPDATE`)
		return err
	}
}

func TestInTxReturnsALockTimeoutWithinTheBoundAndDoesNotRetryIt(t *testing.T) {
	env := platformtest.New(t)
	acct := env.NewAccount()
	actor := core.Actor{UserID: acct.Owner.ID, AccountID: acct.ID}
	holdRow(t, env)

	const bound = 300 * time.Millisecond
	app := boundedApp(t, env, bound)
	ctx := env.Ctx()
	calls := 0
	start := time.Now()
	err := core.InTx(ctx, app, actor, core.PermAuditRead, lockProbe(&calls))
	elapsed := time.Since(start)

	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if calls != 1 {
		t.Fatalf("fn ran %d times, a lock timeout must not be retried", calls)
	}
	if elapsed < bound || elapsed > bound+3*time.Second {
		t.Fatalf("returned after %v, want about %v", elapsed, bound)
	}
}

func TestInTxSucceedsWhenTheHolderReleasesBeforeTheBound(t *testing.T) {
	env := platformtest.New(t)
	acct := env.NewAccount()
	actor := core.Actor{UserID: acct.Owner.ID, AccountID: acct.ID}
	release := holdRow(t, env)

	const bound = 3 * time.Second
	time.AfterFunc(bound-time.Second, release)
	calls := 0
	err := core.InTx(env.Ctx(), boundedApp(t, env, bound), actor, core.PermAuditRead, lockProbe(&calls))
	if err != nil {
		t.Fatalf("err = %v, want success: the holder released 1s before the bound", err)
	}
	if errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatal("unexpected lock timeout")
	}
}

func TestInTxAppliesTheDefaultBoundWhenNoneIsGiven(t *testing.T) {
	env := platformtest.New(t)
	acct := env.NewAccount()
	actor := core.Actor{UserID: acct.Owner.ID, AccountID: acct.ID}
	var got string
	err := core.InTx(env.Ctx(), env.App, actor, core.PermAuditRead, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SHOW lock_timeout`).Scan(&got)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "10s" {
		t.Fatalf("lock_timeout = %q, want 10s", got)
	}
}

// boundedApp opens a pool of robotelos_app whose connections carry the lock bound as a startup parameter.
func boundedApp(t *testing.T, env *platformtest.Env, bound time.Duration) *pgxpool.Pool {
	t.Helper()
	dsn, err := pgdsn.WithLockTimeoutDSN(env.Schema.App, bound)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(env.Ctx(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
