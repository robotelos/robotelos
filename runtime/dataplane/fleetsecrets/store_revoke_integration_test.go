//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/secretrevoke"
)

// A revocation that lands before its version: the version is refused at Put, and nothing is stored.
func TestRevokedBeforeWriteRefusesPut(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := testBinding()
	revoke(t, f, b)
	err := f.put.Put(ctx, b, testValue)
	if !errors.Is(err, ErrRevoked) {
		t.Fatalf("want ErrRevoked, got %v", err)
	}
	if strings.Contains(err.Error(), string(testValue)) {
		t.Fatal("error holds a value")
	}
	var n int
	if err := f.admin.QueryRow(ctx, `SELECT count(*) FROM fleet_secret_versions`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a refused Put stored %d rows, err %v", n, err)
	}
	if has, err := f.read.Has(ctx, b.AccountID, b.Environment, b.SecretID); err != nil || has {
		t.Fatalf("has=%v err=%v", has, err)
	}
	// Another version id of the same secret is not touched.
	other := b
	other.VersionID = verB
	if err := f.put.Put(ctx, other, testValue); err != nil {
		t.Fatalf("another version of the secret must store: %v", err)
	}
}

// A version stored first and revoked after: the reads are the real guard, and the version row itself is not changed.
func TestRevocationAfterTheWriteClosesTheReads(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := testBinding()
	if err := f.put.Put(ctx, b, testValue); err != nil {
		t.Fatal(err)
	}
	if got, err := f.read.Open(ctx, b); err != nil || !bytes.Equal(got, testValue) {
		t.Fatalf("before the revocation: %v", err)
	}
	revoke(t, f, b)
	if got, err := f.read.Open(ctx, b); !errors.Is(err, ErrRevoked) || got != nil {
		t.Fatalf("want ErrRevoked and no value, got %q, %v", got, err)
	}
	if has, err := f.read.Has(ctx, b.AccountID, b.Environment, b.SecretID); err != nil || has {
		t.Fatalf("has=%v err=%v", has, err)
	}
	var state string
	if err := f.admin.QueryRow(ctx, `SELECT state FROM fleet_secret_versions`).Scan(&state); err != nil || state != "ACTIVE" {
		t.Fatalf("a revocation does not change the version row: %q %v", state, err)
	}
}

// A row that got in although its revocation exists (a Put that raced the revocation) still reads as revoked.
func TestRevokedRowThatRacedThePutOpensAsRevoked(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := testBinding()
	revoke(t, f, b)
	env, err := Seal(ctx, f.kp, b, testValue)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.admin.Exec(ctx, `INSERT INTO fleet_secret_versions
		(account_id, environment, secret_id, version_id, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		b.AccountID, b.Environment, b.SecretID, b.VersionID, env.Format, env.WrappedDEK, env.KEKID, env.KEKVersion, env.Nonce, env.Ciphertext); err != nil {
		t.Fatal(err)
	}
	if got, err := f.read.Open(ctx, b); !errors.Is(err, ErrRevoked) || got != nil {
		t.Fatalf("want ErrRevoked and no value, got %q, %v", got, err)
	}
	if has, err := f.read.Has(ctx, b.AccountID, b.Environment, b.SecretID); err != nil || has {
		t.Fatalf("has=%v err=%v", has, err)
	}
}

func TestRevokeIsIdempotent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := testBinding()
	for i := range 3 {
		if err := f.rev.Revoke(ctx, b.AccountID, b.Environment, b.SecretID, b.VersionID); err != nil {
			t.Fatalf("revoke %d: %v", i, err)
		}
	}
	var n int
	if err := f.admin.QueryRow(ctx, `SELECT count(*) FROM fleet_secret_revocations`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows=%d err=%v", n, err)
	}
}

func TestRevocationIsPerAccountAndPerEnvironment(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := testBinding()
	b := a
	b.AccountID = acctB
	prod := a
	prod.Environment = "prod"
	for _, x := range []Binding{a, b, prod} {
		if err := f.put.Put(ctx, x, testValue); err != nil {
			t.Fatal(err)
		}
	}
	revoke(t, f, a)
	if _, err := f.read.Open(ctx, a); !errors.Is(err, ErrRevoked) {
		t.Fatalf("revoked in account A dev: %v", err)
	}
	if got, err := f.read.Open(ctx, b); err != nil || !bytes.Equal(got, testValue) {
		t.Fatalf("account B must not be affected: %v", err)
	}
	if got, err := f.read.Open(ctx, prod); err != nil || !bytes.Equal(got, testValue) {
		t.Fatalf("prod must not be affected by a revocation in dev: %v", err)
	}
	if has, err := f.read.Has(ctx, acctB, "dev", a.SecretID); err != nil || !has {
		t.Fatalf("account B has: %v %v", has, err)
	}
	if has, err := f.read.Has(ctx, acctA, "prod", a.SecretID); err != nil || !has {
		t.Fatalf("prod has: %v %v", has, err)
	}
	// The same version id revoked in account B before its write refuses only account B.
	c := a
	c.VersionID = verB
	c2 := c
	c2.AccountID = acctB
	revoke(t, f, c2)
	if err := f.put.Put(ctx, c, testValue); err != nil {
		t.Fatalf("account A with the same version id: %v", err)
	}
	if err := f.put.Put(ctx, c2, testValue); !errors.Is(err, ErrRevoked) {
		t.Fatalf("account B: %v", err)
	}
}

// The revoker holds no right on the versions or on the revocations beyond INSERT, and nobody else writes revocations.
func TestRevokerCanOnlyInsertRevocations(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.put.Put(ctx, testBinding(), testValue); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`SELECT count(*) FROM fleet_secret_versions`,
		`UPDATE fleet_secret_versions SET state = 'REVOKED'`,
		`DELETE FROM fleet_secret_versions`,
		`SELECT count(*) FROM fleet_secret_revocations`,
		`UPDATE fleet_secret_revocations SET revoked_at = now()`,
		`DELETE FROM fleet_secret_revocations`,
	} {
		if _, err := f.revoker.Exec(ctx, stmt); err == nil {
			t.Errorf("the revoker must not run: %s", stmt)
		}
	}
	if err := f.read.Revoke(ctx, acctA, "dev", "models/openai", verA); err == nil {
		t.Error("the engine must not revoke")
	}
	if err := f.put.Revoke(ctx, acctA, "dev", "models/openai", verA); err == nil {
		t.Error("the intake must not revoke")
	}
}

func TestRevokeForAnotherAccountIsRefusedByRowLevelSecurity(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tx, err := f.revoker.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, acctB); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id) VALUES ($1, 'dev', 's', $2)`, acctA, verA)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("want SQLSTATE 42501, got %v", err)
	}
}

// A Revoke whose commit is not answered is ErrOutcomeUnknown (the store's and secretrevoke's sentinel are one), and the caller's
// retry of the same call is success and leaves exactly one revocation, which closes the version.
func TestRevokeSaysUnknownWhenTheCommitIsNotAnsweredAndARetryIsSafe(t *testing.T) {
	f := newFixture(t)
	b := testBinding()
	if err := f.put.Put(context.Background(), b, testValue); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := f.revoker.Config()
	cfg.ConnConfig.Tracer = cancelAfterInsert{cancel}
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := NewStore(pool, f.kp)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Revoke(ctx, b.AccountID, b.Environment, b.SecretID, b.VersionID)
	if !errors.Is(err, ErrOutcomeUnknown) || !errors.Is(err, secretrevoke.ErrOutcomeUnknown) {
		t.Fatalf("want ErrOutcomeUnknown, got %v", err)
	}
	for range 2 {
		if err := f.rev.Revoke(context.Background(), b.AccountID, b.Environment, b.SecretID, b.VersionID); err != nil {
			t.Fatalf("retry: %v", err)
		}
	}
	var n int
	if err := f.admin.QueryRow(context.Background(), `SELECT count(*) FROM fleet_secret_revocations`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows=%d err=%v", n, err)
	}
	if _, err := f.read.Open(context.Background(), b); !errors.Is(err, ErrRevoked) {
		t.Fatalf("want ErrRevoked, got %v", err)
	}
}

// A failed Revoke names no value (there is none) and wraps the cause; a closed pool is an ordinary error, not UNKNOWN.
func TestRevokeOnAClosedPoolFailsBeforeTheCommit(t *testing.T) {
	f := newFixture(t)
	f.revoker.Close()
	err := f.rev.Revoke(context.Background(), acctA, "dev", "models/openai", verA)
	if err == nil || errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("want a plain failure, got %v", err)
	}
}
