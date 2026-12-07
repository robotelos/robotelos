//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

const dataMigrations = "../../../db/data/migrations"

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

type fixture struct {
	admin, intake, engine *pgxpool.Pool
	put, read             *Store
	kp                    *FileKeyProvider
	engineURL             string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	base := pgtest.BaseURL(t)
	adminURL := pgtest.EmptySchema(t, base)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	migrations, err := migrate.LoadDir(dataMigrations)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(ctx, pgtest.OpenDB(t, adminURL, 2), migrations); err != nil {
		t.Fatalf("apply the data migrations: %v", err)
	}
	roleURL := func(role string) string {
		if role == "" {
			return adminURL
		}
		return pgtest.WithParams(t, adminURL, "options", "-c role="+role)
	}
	open := func(role string) *pgxpool.Pool {
		p, err := pgxpool.New(ctx, roleURL(role))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	f := &fixture{admin: open(""), intake: open("robotelos_secret_intake"), engine: open("robotelos_engine"), kp: testProvider(t), engineURL: roleURL("robotelos_engine")}
	if f.put, err = NewStore(f.intake, f.kp); err != nil {
		t.Fatal(err)
	}
	if f.read, err = NewStore(f.engine, f.kp); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestStoreRoundTripPutAsIntakeReadAsEngine(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := testBinding()
	if has, err := f.read.Has(ctx, b.AccountID, b.Environment, b.SecretID); err != nil || has {
		t.Fatalf("before Put: has=%v err=%v", has, err)
	}
	if err := f.put.Put(ctx, b, testValue); err != nil {
		t.Fatal(err)
	}
	if has, err := f.read.Has(ctx, b.AccountID, b.Environment, b.SecretID); err != nil || !has {
		t.Fatalf("after Put: has=%v err=%v", has, err)
	}
	got, err := f.read.Open(ctx, b)
	if err != nil || !bytes.Equal(got, testValue) {
		t.Fatalf("open: %v", err)
	}
	// The row holds no plaintext.
	var ct []byte
	if err := f.admin.QueryRow(ctx, `SELECT ciphertext FROM fleet_secret_versions`).Scan(&ct); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, testValue) {
		t.Fatal("the stored ciphertext holds the value")
	}
	// Another environment or secret is not there.
	if has, _ := f.read.Has(ctx, b.AccountID, "prod", b.SecretID); has {
		t.Fatal("a secret is per environment")
	}
	other := b
	other.VersionID = verB
	if _, err := f.read.Open(ctx, other); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestStoreDuplicatePutReturnsErrVersionExists(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.put.Put(ctx, testBinding(), testValue); err != nil {
		t.Fatal(err)
	}
	err := f.put.Put(ctx, testBinding(), []byte("another value"))
	if !errors.Is(err, ErrVersionExists) {
		t.Fatalf("want ErrVersionExists, got %v", err)
	}
	if strings.Contains(err.Error(), "another value") {
		t.Fatal("error holds a value")
	}
	got, _ := f.read.Open(ctx, testBinding())
	if !bytes.Equal(got, testValue) {
		t.Fatal("the first version must stay")
	}
}

func TestStoreForeignAccountReadsNothing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.put.Put(ctx, testBinding(), testValue); err != nil {
		t.Fatal(err)
	}
	if has, err := f.read.Has(ctx, acctB, "dev", "models/openai"); err != nil || has {
		t.Fatalf("foreign account: has=%v err=%v", has, err)
	}
	foreign := testBinding()
	foreign.AccountID = acctB
	if _, err := f.read.Open(ctx, foreign); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	// Raw: the engine, bound to account B or to none, sees no row of account A.
	for _, setting := range []string{acctB, ""} {
		tx, err := f.engine.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, setting); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fleet_secret_versions`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("setting %q: rows=%d err=%v", setting, n, err)
		}
		_ = tx.Rollback(ctx)
	}
}

func TestIntakeCannotReadAndEngineCannotWrite(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.put.Put(ctx, testBinding(), testValue); err != nil {
		t.Fatal(err)
	}
	if _, err := f.intake.Exec(ctx, `SELECT count(*) FROM fleet_secret_versions`); err == nil {
		t.Fatal("the intake must not read")
	}
	if _, err := f.engine.Exec(ctx, `UPDATE fleet_secret_versions SET state = 'REVOKED'`); err == nil {
		t.Fatal("the engine must not update in slice 1")
	}
	if _, err := f.engine.Exec(ctx, `DELETE FROM fleet_secret_versions`); err == nil {
		t.Fatal("the engine must not delete")
	}
	if err := f.read.Put(ctx, testBinding(), testValue); err == nil {
		t.Fatal("the engine must not insert")
	}
}

const insertRow = `INSERT INTO fleet_secret_versions (account_id, environment, secret_id, version_id, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
	VALUES ($1, 'dev', 's', $2, '\x00', 'k', 1, decode('000000000000000000000000', 'hex'), '\x00')`

// The intake binds its transaction to one account. A row for another account is refused by the row-level security
// WITH CHECK (SQLSTATE 42501), not by a constraint: the nonce below is valid, and the same row for the bound account
// is accepted.
func TestIntakeCannotInsertForAnotherAccount(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	insert := func(bound, row string) error {
		tx, err := f.intake.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, bound); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, insertRow, row, verA)
		return err
	}
	if err := insert(acctA, acctA); err != nil {
		t.Fatalf("the same row for the bound account must be accepted: %v", err)
	}
	err := insert(acctB, acctA)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("want SQLSTATE 42501 (row-level security), got %v", err)
	}
	if err := insert("", acctA); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("no bound account: want SQLSTATE 42501, got %v", err)
	}
}

func revoke(t *testing.T, f *fixture, b Binding) {
	t.Helper()
	tag, err := f.admin.Exec(context.Background(), `UPDATE fleet_secret_versions SET state = 'REVOKED' WHERE account_id = $1 AND environment = $2 AND secret_id = $3 AND version_id = $4`,
		b.AccountID, b.Environment, b.SecretID, b.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("revoke changed %d rows, want 1", tag.RowsAffected())
	}
}

// A revoked version is not there for Has and does not open: it fails closed with ErrRevoked, and never returns a value.
func TestStoreRevokedVersionFailsClosed(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := testBinding()
	if err := f.put.Put(ctx, b, testValue); err != nil {
		t.Fatal(err)
	}
	revoke(t, f, b)
	if has, err := f.read.Has(ctx, b.AccountID, b.Environment, b.SecretID); err != nil || has {
		t.Fatalf("a revoked version must not count: has=%v err=%v", has, err)
	}
	got, err := f.read.Open(ctx, b)
	if !errors.Is(err, ErrRevoked) || got != nil {
		t.Fatalf("want ErrRevoked and no value, got %q, %v", got, err)
	}
	if strings.Contains(err.Error(), string(testValue)) {
		t.Fatal("error holds a value")
	}
	// A newer active version of the same secret is found, and the revoked one stays closed.
	next := b
	next.VersionID = verB
	if err := f.put.Put(ctx, next, []byte("second value")); err != nil {
		t.Fatal(err)
	}
	if has, err := f.read.Has(ctx, b.AccountID, b.Environment, b.SecretID); err != nil || !has {
		t.Fatalf("an active version exists: has=%v err=%v", has, err)
	}
	if _, err := f.read.Open(ctx, b); !errors.Is(err, ErrRevoked) {
		t.Fatalf("the revoked version stays closed, got %v", err)
	}
	if got, err := f.read.Open(ctx, next); err != nil || string(got) != "second value" {
		t.Fatalf("the active version opens: %v", err)
	}
}

// The account is bound to the transaction only. On a pool with one connection, the next transaction and a read without
// a transaction must not see the account of the one before.
func TestStoreAccountSettingIsNotSessionWide(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.put.Put(ctx, testBinding(), testValue); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(f.engineURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	one, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(one.Close)
	s, err := NewStore(one, f.kp)
	if err != nil {
		t.Fatal(err)
	}
	b := testBinding()
	if has, err := s.Has(ctx, b.AccountID, b.Environment, b.SecretID); err != nil || !has {
		t.Fatalf("account A: has=%v err=%v", has, err)
	}
	if has, err := s.Has(ctx, acctB, b.Environment, b.SecretID); err != nil || has {
		t.Fatalf("account B on the same connection: has=%v err=%v", has, err)
	}
	if _, err := s.Open(ctx, b); err != nil {
		t.Fatalf("account A again: %v", err)
	}
	// No transaction, no setting: the one connection must have forgotten account A.
	var setting *string
	var n int
	if err := one.QueryRow(ctx, `SELECT current_setting('robotelos.account_id', true), (SELECT count(*) FROM fleet_secret_versions)`).Scan(&setting, &n); err != nil {
		t.Fatal(err)
	}
	if n != 0 || (setting != nil && *setting != "") {
		t.Fatalf("a read without a setting saw %d rows (setting set: %v)", n, setting != nil && *setting != "")
	}
	if one.Stat().TotalConns() != 1 {
		t.Fatalf("the pool must have used one connection, has %d", one.Stat().TotalConns())
	}
}

// The row records the key id and version that Wrap returned, per account.
func TestStorePersistsTheKEKPerAccount(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b2 := testBinding()
	b2.AccountID = acctB
	for _, b := range []Binding{testBinding(), b2} {
		if err := f.put.Put(ctx, b, testValue); err != nil {
			t.Fatal(err)
		}
		var id string
		var ver int
		if err := f.admin.QueryRow(ctx, `SELECT kek_id, kek_version FROM fleet_secret_versions WHERE account_id = $1`, b.AccountID).Scan(&id, &ver); err != nil {
			t.Fatal(err)
		}
		if id != f.kp.KEKIDFor(b.AccountID) || ver != 1 {
			t.Fatalf("account %s: kek_id %q version %d", b.AccountID, id, ver)
		}
		if got, err := f.read.Open(ctx, b); err != nil || !bytes.Equal(got, testValue) {
			t.Fatalf("open %s: %v", b.AccountID, err)
		}
	}
}

// cancelAfterInsert cancels a context when the INSERT of a version has run, so that the commit that follows cannot be answered.
type cancelAfterInsert struct{ cancel context.CancelFunc }

func (cancelAfterInsert) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (c cancelAfterInsert) TraceQueryEnd(_ context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	if d.Err == nil && strings.Contains(d.CommandTag.String(), "INSERT") {
		c.cancel()
	}
}

// A context that is cancelled before the commit is ErrOutcomeUnknown through Put, not a plain failure. pgx may return before
// it writes the commit, so this test shows the mapping and not a commit that was sent and not answered; the unknown answer is
// the safe one in both cases: the version may or may not be stored, and a caller must not call it either.
func TestStorePutSaysUnknownWhenTheCommitIsNotAnswered(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := f.intake.Config()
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
	err = s.Put(ctx, testBinding(), testValue)
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("want ErrOutcomeUnknown, got %v", err)
	}
	if errors.Is(err, ErrVersionExists) || strings.Contains(err.Error(), string(testValue)) {
		t.Fatalf("the error is misclassified or holds the value: %v", err)
	}
}
