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
	// ErrRevoked means the version is revoked: Open and Put refuse it, and Has does not count it. Put can return it for a
	// version that was never stored, because a revocation may land before its version.
	ErrRevoked = errors.New("the secret version is not active")
	// ErrOutcomeUnknown means Put sent the commit and did not learn its result: the version may or may not be stored. A
	// caller must not call it a success or a failure. It is the only failure of Put after which the version can exist.
	ErrOutcomeUnknown = errors.New("the outcome of storing the secret version is unknown")
)

const uniqueViolation = "23505"

// Store reads and writes fleet_secret_versions and fleet_secret_revocations through one database role. Write with a pool connected as
// robotelos_secret_intake (Put), revoke with robotelos_secret_revoker (Revoke), read with robotelos_engine (Has, Open). Never use an owner or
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

// revokedSQL asks whether a revocation names exactly this version: it matches all four key columns, so a revocation in another
// account or environment, or for another secret, never counts.
const revokedSQL = `SELECT EXISTS (SELECT 1 FROM fleet_secret_revocations
	WHERE account_id = $1 AND environment = $2 AND secret_id = $3 AND version_id = $4)`

// Put seals value for the binding and inserts one version. A second Put of the same version returns
// ErrVersionExists and changes nothing. A version whose revocation is already committed is refused with ErrRevoked and nothing
// is stored. That check is best effort: a revocation that commits after it, before the insert, is not seen, and the reads (Has,
// Open) are the real guard, because they check the revocations on every call.
func (s *Store) Put(ctx context.Context, b Binding, value []byte) error {
	env, err := Seal(ctx, s.kp, b, value)
	if err != nil {
		return err
	}
	return s.inAccount(ctx, b.AccountID, func(tx pgx.Tx) error {
		var revoked bool
		if err := tx.QueryRow(ctx, revokedSQL, b.AccountID, b.Environment, b.SecretID, b.VersionID).Scan(&revoked); err != nil {
			return fmt.Errorf("check the revocations: %w", err)
		}
		if revoked {
			return ErrRevoked
		}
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
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fleet_secret_versions v
			WHERE v.account_id = $1 AND v.environment = $2 AND v.secret_id = $3 AND v.state = 'ACTIVE'
			AND NOT EXISTS (SELECT 1 FROM fleet_secret_revocations r
				WHERE r.account_id = v.account_id AND r.environment = v.environment AND r.secret_id = v.secret_id AND r.version_id = v.version_id))`,
			accountID, environment, secretID).Scan(&found)
	})
	if err != nil {
		return false, fmt.Errorf("check for a secret: %w", err)
	}
	return found, nil
}

const zeroUUID = "00000000-0000-0000-0000-000000000000"

// Revoke records that the version must never be opened again. It inserts one row into fleet_secret_revocations and nothing
// else: it never reads or changes a version, so it works before the version is stored. Use a store over a pool connected as
// robotelos_secret_revoker.
//
// Revoke is idempotent (INSERT ... ON CONFLICT DO NOTHING): a repeat, or a revocation that already exists, is success. So when
// the commit's answer is lost and Revoke returns ErrOutcomeUnknown, the caller retries the same call safely.
func (s *Store) Revoke(ctx context.Context, accountID, environment, secretID, versionID string) error {
	b := Binding{AccountID: accountID, Environment: environment, SecretID: secretID, VersionID: versionID}
	if err := b.Validate(); err != nil {
		return err
	}
	err := s.inAccount(ctx, accountID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
			VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, accountID, environment, secretID, versionID)
		if err != nil {
			return fmt.Errorf("insert the revocation: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("revoke a secret version: %w", err)
	}
	return nil
}

// Open reads one version and decrypts it. It returns ErrNotFound when the account holds no such version, and
// ErrRevoked when the version is revoked (a row in fleet_secret_revocations, which wins even when the version is stored) or not
// active. The version and its revocation are read in one query, in one transaction.
func (s *Store) Open(ctx context.Context, b Binding) ([]byte, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	var (
		env     Envelope
		state   string
		revoked bool
	)
	err := s.inAccount(ctx, b.AccountID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT v.state, v.format_version, v.wrapped_dek, v.kek_id, v.kek_version, v.nonce, v.ciphertext,
			EXISTS (SELECT 1 FROM fleet_secret_revocations r
				WHERE r.account_id = v.account_id AND r.environment = v.environment AND r.secret_id = v.secret_id AND r.version_id = v.version_id)
			FROM fleet_secret_versions v
			WHERE v.account_id = $1 AND v.environment = $2 AND v.secret_id = $3 AND v.version_id = $4`,
			b.AccountID, b.Environment, b.SecretID, b.VersionID).
			Scan(&state, &env.Format, &env.WrappedDEK, &env.KEKID, &env.KEKVersion, &env.Nonce, &env.Ciphertext, &revoked)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read a secret version: %w", err)
	}
	if revoked || state != "ACTIVE" {
		return nil, ErrRevoked
	}
	return Open(ctx, s.kp, b, env)
}
