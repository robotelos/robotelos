// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package secretrevoke is public so that the fleet agent, a separate module, can use it. It writes a revocation of a fleet
// secret version and holds the one mapping from a control-plane secret reference to the key of the fleet's store
// (plan-secrets-3b.md, D1 and D5; design-secrets.md).
//
// StoreKey maps "secret://kind/id" to the store key "kind/id". The fleet's intake stores a version under it and a Revoker
// revokes under it, so a revocation always names the row the intake wrote. A revocation that named another key would show
// as revoked while the version still opens.
//
// A Revoker inserts one row into fleet_secret_revocations, bound to the account for row-level security, and nothing else. It
// reads no version, holds no key provider and decrypts nothing. Use a pool connected as robotelos_secret_revoker, never an
// owner or superuser pool: row-level security would not apply.
//
// Errors never carry a reference, an id or a value.
package secretrevoke

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrInvalid means an account, environment, reference, store key or version is missing or malformed. Nothing was written.
	ErrInvalid = errors.New("invalid secret revocation")
	// ErrOutcomeUnknown means the commit was sent and its result was not learned: the row may or may not be stored. A caller
	// must not call it a success or a failure. A revocation is idempotent, so the caller retries the same call.
	ErrOutcomeUnknown = errors.New("the outcome of the secret write is unknown")
)

const (
	// Scheme starts every secret reference.
	Scheme = "secret://"
	// maxStoreKey is the longest key the store accepts (fleet_secret_versions.secret_id).
	maxStoreKey = 255
)

var (
	uuidFormat = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	// keyFormat is the reference alphabet of the control plane (secretstore.ValidRef): it starts with a letter or digit and
	// holds lower-case letters, digits, '.', '_', '-' and '/'.
	keyFormat = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*$`)
)

// StoreKey maps a secret reference "secret://kind/id" to the key the store uses, "kind/id". It refuses with ErrInvalid a
// reference without the scheme, without a kind or an id, with an empty, "." or ".." segment, with a character outside the
// reference alphabet (upper case, space, '%', '\', ':', '?', '#', '@', anything not ASCII), or whose key is longer than 255
// bytes. Every component that stores, revokes or resolves a fleet secret maps the reference here and nowhere else.
func StoreKey(secretRef string) (string, error) {
	key, ok := strings.CutPrefix(secretRef, Scheme)
	if !ok {
		return "", fmt.Errorf("%w: the secret reference does not start with the secret scheme", ErrInvalid)
	}
	if len(key) > maxStoreKey {
		return "", fmt.Errorf("%w: the secret key is longer than %d bytes", ErrInvalid, maxStoreKey)
	}
	if !keyFormat.MatchString(key) {
		return "", fmt.Errorf("%w: the secret reference holds a character outside the reference alphabet", ErrInvalid)
	}
	segments := strings.Split(key, "/")
	if len(segments) < 2 {
		return "", fmt.Errorf("%w: the secret reference has no kind and id", ErrInvalid)
	}
	for _, s := range segments {
		if s == "" || s == "." || s == ".." {
			return "", fmt.Errorf("%w: the secret reference has an empty or relative segment", ErrInvalid)
		}
	}
	return key, nil
}

// Revocation names one version of one secret to revoke, as the control plane sends it.
type Revocation struct {
	AccountID   string // uuid
	Environment string // dev, stg or prod
	SecretRef   string // secret://kind/id
	VersionID   string // uuid
}

// Revoker writes revocations into fleet_secret_revocations.
type Revoker struct {
	pool *pgxpool.Pool
}

// NewRevoker returns a revoker over a pool connected as robotelos_secret_revoker.
func NewRevoker(pool *pgxpool.Pool) (*Revoker, error) {
	if pool == nil {
		return nil, errors.New("a secret revoker needs a database pool")
	}
	return &Revoker{pool: pool}, nil
}

// Revoke records that the version must never be opened again. It maps the reference with StoreKey and then does what
// RevokeStoreKey does.
func (r *Revoker) Revoke(ctx context.Context, rv Revocation) error {
	key, err := StoreKey(rv.SecretRef)
	if err != nil {
		return err
	}
	return r.RevokeStoreKey(ctx, rv.AccountID, rv.Environment, key, rv.VersionID)
}

// RevokeStoreKey records the revocation of the version under a store key that is already mapped (fleetsecrets.Store.Revoke
// uses it; a reference goes through Revoke). It inserts one row and nothing else: it never reads or changes a version, so it
// works before the version is stored.
//
// It is idempotent (INSERT ... ON CONFLICT DO NOTHING): a repeat, or a revocation that already exists, is success. So when the
// commit's answer is lost and it returns ErrOutcomeUnknown, the caller retries the same call safely.
func (r *Revoker) RevokeStoreKey(ctx context.Context, accountID, environment, storeKey, versionID string) error {
	if err := validate(accountID, environment, storeKey, versionID); err != nil {
		return err
	}
	if err := r.insert(ctx, accountID, environment, storeKey, versionID); err != nil {
		return fmt.Errorf("revoke a secret version: %w", err)
	}
	return nil
}

func validate(accountID, environment, storeKey, versionID string) error {
	switch {
	case !uuidFormat.MatchString(accountID):
		return fmt.Errorf("%w: the account is not a uuid", ErrInvalid)
	case environment != "dev" && environment != "stg" && environment != "prod":
		return fmt.Errorf("%w: the environment is not dev, stg or prod", ErrInvalid)
	case storeKey == "" || len(storeKey) > maxStoreKey:
		return fmt.Errorf("%w: the secret key is empty or longer than %d bytes", ErrInvalid, maxStoreKey)
	case !uuidFormat.MatchString(versionID):
		return fmt.Errorf("%w: the version is not a uuid", ErrInvalid)
	}
	return nil
}

// insert runs the one INSERT in a transaction bound to the account, as row-level security needs.
func (r *Revoker) insert(ctx context.Context, accountID, environment, storeKey, versionID string) (err error) {
	tx, err := r.pool.Begin(ctx)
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
	if _, err = tx.Exec(ctx, `INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, accountID, environment, storeKey, versionID); err != nil {
		return fmt.Errorf("insert the revocation: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return CommitError(err)
	}
	return nil
}

// CommitError classifies a failed commit. When the server answered with a rollback or an ordinary error (a deferred
// constraint, a serialization failure), nothing was written. Any other failure (a lost connection, a timeout) leaves the
// result open, and so does an answer that says the server or the connection went down: FATAL or PANIC (judged on the
// severity that is not localized, because the other one follows the server's language), a connection exception (SQLSTATE
// class 08) and an admin shutdown or crash (class 57P). Those are ErrOutcomeUnknown. fleetsecrets.Store uses it for its
// own commits, so both stores judge a commit the same way.
func CommitError(err error) error {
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

// RevokerRole is the role whose INSERT on fleet_secret_revocations a revoker's login uses.
const RevokerRole = "robotelos_secret_revoker"

// CheckRole refuses a pool whose login is not held to the revoker's one right. It looks at session_user (who logged in)
// and at current_user (who the statements run as, which a SET ROLE can change): neither may be a superuser or bypass
// row-level security, and both must be able to use the privileges of robotelos_secret_revoker. The fleet agent calls it
// at start, before it writes a revocation. The message names the problem and never the URL, the login or the password.
func CheckRole(ctx context.Context, pool *pgxpool.Pool) error {
	var super, bypass bool
	if err := pool.QueryRow(ctx, `SELECT COALESCE(bool_or(rolsuper), true), COALESCE(bool_or(rolbypassrls), true)
		FROM pg_roles WHERE rolname IN (session_user, current_user)`).Scan(&super, &bypass); err != nil {
		return errors.New("revoker database: cannot read the role of the login")
	}
	if super {
		return errors.New("revoker database: the login is a superuser; use a login that is a member of " + RevokerRole)
	}
	if bypass {
		return errors.New("revoker database: the login bypasses row-level security; use a login that is a member of " + RevokerRole)
	}
	var sessionMember, currentMember bool
	if err := pool.QueryRow(ctx, `SELECT pg_has_role(session_user, $1, 'USAGE'), pg_has_role(current_user, $1, 'USAGE')`,
		RevokerRole).Scan(&sessionMember, &currentMember); err != nil {
		return errors.New("revoker database: cannot read the membership of the login (is the data schema migrated?)")
	}
	if !sessionMember || !currentMember {
		return errors.New("revoker database: the login is not a member of " + RevokerRole)
	}
	return nil
}
