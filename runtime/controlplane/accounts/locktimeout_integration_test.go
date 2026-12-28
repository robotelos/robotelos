//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const (
	testIssuer = "https://idp.example.test"
	testBound  = 500 * time.Millisecond
)

type lockEnv struct {
	svc   *Service
	admin *pgxpool.Pool
}

func newLockEnv(t *testing.T, bound time.Duration) lockEnv {
	t.Helper()
	ctx := t.Context()
	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	app, err := pgxpool.New(ctx, boundedDSN(t, schema.App, bound))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	admin, err := pgxpool.New(ctx, schema.Admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	svc, err := New(app)
	if err != nil {
		t.Fatal(err)
	}
	return lockEnv{svc: svc, admin: admin}
}

// hold opens a second session that runs query and keeps its transaction open until the returned release runs.
func hold(t *testing.T, pool *pgxpool.Pool, query string, args ...any) func() {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, query, args...); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	done := false
	release := func() {
		if !done {
			done = true
			_ = tx.Rollback(ctx)
		}
	}
	t.Cleanup(release)
	return release
}

const identityLock = `SELECT pg_advisory_xact_lock(hashtextextended($1 || chr(31) || $2, 0))`

func TestProvisionIdentityWaitingForItsAdvisoryLockTimesOutWithinTheBound(t *testing.T) {
	env := newLockEnv(t, testBound)
	hold(t, env.admin, identityLock, testIssuer, "locked")
	start := time.Now()
	_, err := env.svc.ProvisionIdentity(t.Context(), testIssuer, "locked", "locked@example.test", "Locked")
	elapsed := time.Since(start)
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if _, ok := errors.AsType[*pgconn.PgError](err); !ok {
		t.Fatalf("cause lost: %v", err)
	}
	if elapsed < testBound-100*time.Millisecond || elapsed > testBound+3*time.Second {
		t.Fatalf("returned after %v, want about %v", elapsed, testBound)
	}
}

func TestProvisionIdentityOfAnotherIdentityIsNotBlocked(t *testing.T) {
	env := newLockEnv(t, testBound)
	hold(t, env.admin, identityLock, testIssuer, "locked")
	if _, err := env.svc.ProvisionIdentity(t.Context(), testIssuer, "free", "free@example.test", "Free"); err != nil {
		t.Fatalf("other identity: %v", err)
	}
}

func TestProvisionIdentitySucceedsWhenTheHolderReleasesBeforeTheBound(t *testing.T) {
	const bound = 2 * time.Second
	env := newLockEnv(t, bound)
	release := hold(t, env.admin, identityLock, testIssuer, "late")
	time.AfterFunc(bound-time.Second, release)
	if _, err := env.svc.ProvisionIdentity(t.Context(), testIssuer, "late", "late@example.test", "Late"); err != nil {
		t.Fatalf("after release: %v", err)
	}
}

func TestRevokeInvitationWaitingForTheInvitationRowTimesOutWithinTheBound(t *testing.T) {
	env := newLockEnv(t, testBound)
	ctx := t.Context()
	user, err := env.svc.ProvisionIdentity(ctx, testIssuer, "owner", "owner@example.test", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	team, err := env.svc.CreateTeamAccount(ctx, user.ID, "Lock Team", "")
	if err != nil {
		t.Fatal(err)
	}
	inv, _, err := env.svc.CreateInvitation(ctx, user.ID, team.ID, "guest@example.test", "developer")
	if err != nil {
		t.Fatal(err)
	}
	hold(t, env.admin, `SELECT 1 FROM invitations WHERE id = $1 FOR UPDATE`, inv.ID)
	start := time.Now()
	err = env.svc.RevokeInvitation(ctx, user.ID, team.ID, inv.ID)
	elapsed := time.Since(start)
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if elapsed > testBound+3*time.Second {
		t.Fatalf("returned after %v", elapsed)
	}
	// The failed call changed nothing and the service still works for other callers.
	if _, err := env.svc.CurrentUser(ctx, user.ID); err != nil {
		t.Fatalf("CurrentUser after timeout: %v", err)
	}
}

// The first List of a fresh pool prepares its query; the prepare waits for the table lock, so Query itself reports the timeout.
func TestListPreparingItsQueryBehindATableLockTimesOutWithinTheBound(t *testing.T) {
	env := newLockEnv(t, testBound)
	ctx := t.Context()
	user, err := env.svc.ProvisionIdentity(ctx, testIssuer, "lister", "lister@example.test", "Lister")
	if err != nil {
		t.Fatal(err)
	}
	release := hold(t, env.admin, `LOCK TABLE accounts_memberships IN ACCESS EXCLUSIVE MODE`)
	start := time.Now()
	_, err = env.svc.List(ctx, user.ID)
	elapsed := time.Since(start)
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if !strings.HasPrefix(err.Error(), "query account memberships: ") {
		t.Fatalf("err = %q, want the timeout from Query", err)
	}
	if _, ok := errors.AsType[*pgconn.PgError](err); !ok {
		t.Fatalf("cause lost: %v", err)
	}
	if elapsed > testBound+3*time.Second {
		t.Fatalf("returned after %v", elapsed)
	}
	release()
	if _, err := env.svc.List(ctx, user.ID); err != nil {
		t.Fatalf("List after release: %v", err)
	}
}

// Once the query is prepared, the lock wait happens while executing it, so the rows report the timeout.
func TestListExecutingItsPreparedQueryBehindATableLockTimesOutWithinTheBound(t *testing.T) {
	env := newLockEnv(t, testBound)
	ctx := t.Context()
	user, err := env.svc.ProvisionIdentity(ctx, testIssuer, "relister", "relister@example.test", "Relister")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.List(ctx, user.ID); err != nil {
		t.Fatalf("first List: %v", err)
	}
	hold(t, env.admin, `LOCK TABLE accounts_memberships IN ACCESS EXCLUSIVE MODE`)
	_, err = env.svc.List(ctx, user.ID)
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if _, ok := errors.AsType[*pgconn.PgError](err); !ok {
		t.Fatalf("cause lost: %v", err)
	}
}

func TestBeginWithACancelledContextIsNotALockTimeout(t *testing.T) {
	env := newLockEnv(t, testBound)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := env.svc.List(ctx, uuid.NewString())
	if !errors.Is(err, context.Canceled) || errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want context.Canceled and no ErrLockTimeout", err)
	}
	if !strings.HasPrefix(err.Error(), "begin account list: ") {
		t.Fatalf("err = %q, want the begin context", err)
	}
}

func boundedDSN(t *testing.T, dsn string, bound time.Duration) string {
	t.Helper()
	out, err := pgdsn.WithLockTimeoutDSN(dsn, bound)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
