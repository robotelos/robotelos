// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrVersionExists means a version with this account, environment, secret and version id is already stored. A
	// version is never overwritten.
	ErrVersionExists = errors.New("this secret version already exists")
	// ErrNotFound means no such version is stored for the account.
	ErrNotFound = errors.New("no such secret version")
	// ErrRevoked means the version is stored but is not active.
	ErrRevoked = errors.New("the secret version is not active")
	// ErrOutcomeUnknown means Put sent the commit and did not learn its result: the version may or may not be stored. A
	// caller must not call it a success or a failure. It is the only failure of Put after which the version can exist.
	ErrOutcomeUnknown = errors.New("the outcome of storing the secret version is unknown")
)

const uniqueViolation = "23505"

// Store reads and writes fleet_secret_versions through one database role. Write with a pool connected as
// robotelos_secret_intake (Put), read with a pool connected as robotelos_engine (Has, Open). Never use an owner or
// superuser pool: row-level security would not apply.
type Store struct {
	pool *pgxpool.Pool
	kp   KeyProvider
}

// NewStore returns a store that seals new versions with kp, under the key kp names for each account, and opens
// versions with kp.
func NewStore(pool *pgxpool.Pool, kp KeyProvider) (*Store, error) {
	if pool == nil || kp == nil {
		return nil, errors.New("a secret store needs a database pool and a key provider")
	}
	return &Store{pool: pool, kp: kp}, nil
}

// inAccount runs fn in a transaction bound to the account, as row-level security needs.
func (s *Store) inAccount(ctx context.Context, accountID string, fn func(pgx.Tx) error) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()
	if _, err = tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, accountID); err != nil {
		return fmt.Errorf("bind the account: %w", err)
	}
	if ferr := fn(tx); ferr != nil {
		err = ferr
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return commitError(err)
	}
	return nil
}

// commitError classifies a failed commit. When the server answered with a rollback or an ordinary error (a deferred constraint,
// a serialization failure), nothing was written. Any other failure (a lost connection, a timeout) leaves the result open, and
// so does an answer that says the server or the connection went down: FATAL or PANIC (judged on the severity that is not
// localized, because the other one follows the server's language), a connection exception (SQLSTATE class 08) and an admin
// shutdown or crash (class 57P). Those are ErrOutcomeUnknown.
func commitError(err error) error {
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrTxCommitRollback) {
		return fmt.Errorf("commit: %w", err)
	}
	if errors.As(err, &pgErr) && !serverWentDown(pgErr) {
		return fmt.Errorf("commit: %w", err)
	}
	return fmt.Errorf("commit: %w: %w", ErrOutcomeUnknown, err)
}

func serverWentDown(e *pgconn.PgError) bool {
	return e.SeverityUnlocalized == "FATAL" || e.SeverityUnlocalized == "PANIC" ||
		strings.HasPrefix(e.Code, "08") || strings.HasPrefix(e.Code, "57P")
}

func mapPutError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return ErrVersionExists
	}
	return fmt.Errorf("store a secret version: %w", err)
}

// Put seals value for the binding and inserts one version. A second Put of the same version returns
// ErrVersionExists and changes nothing.
func (s *Store) Put(ctx context.Context, b Binding, value []byte) error {
	env, err := Seal(ctx, s.kp, b, value)
	if err != nil {
		return err
	}
	return s.inAccount(ctx, b.AccountID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO fleet_secret_versions
			(account_id, environment, secret_id, version_id, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			b.AccountID, b.Environment, b.SecretID, b.VersionID, env.Format, env.WrappedDEK, env.KEKID, env.KEKVersion, env.Nonce, env.Ciphertext)
		return mapPutError(err)
	})
}

// Has reports whether an active version of the secret is stored, without opening it.
func (s *Store) Has(ctx context.Context, accountID, environment, secretID string) (bool, error) {
	if err := (Binding{AccountID: accountID, Environment: environment, SecretID: secretID, VersionID: zeroUUID}).Validate(); err != nil {
		return false, err
	}
	var found bool
	err := s.inAccount(ctx, accountID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fleet_secret_versions
			WHERE account_id = $1 AND environment = $2 AND secret_id = $3 AND state = 'ACTIVE')`,
			accountID, environment, secretID).Scan(&found)
	})
	if err != nil {
		return false, fmt.Errorf("check for a secret: %w", err)
	}
	return found, nil
}

const zeroUUID = "00000000-0000-0000-0000-000000000000"

// Open reads one version and decrypts it. It returns ErrNotFound when the account holds no such version, and
// ErrRevoked when the version is not active.
func (s *Store) Open(ctx context.Context, b Binding) ([]byte, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	var (
		env   Envelope
		state string
	)
	err := s.inAccount(ctx, b.AccountID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT state, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext FROM fleet_secret_versions
			WHERE account_id = $1 AND environment = $2 AND secret_id = $3 AND version_id = $4`,
			b.AccountID, b.Environment, b.SecretID, b.VersionID).
			Scan(&state, &env.Format, &env.WrappedDEK, &env.KEKID, &env.KEKVersion, &env.Nonce, &env.Ciphertext)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read a secret version: %w", err)
	}
	if state != "ACTIVE" {
		return nil, ErrRevoked
	}
	return Open(ctx, s.kp, b, env)
}
