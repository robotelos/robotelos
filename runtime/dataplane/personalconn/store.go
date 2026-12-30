// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personalconn

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
)

var (
	// ErrAlreadyConnected means the person has an active connection of this kind in this environment.
	ErrAlreadyConnected = errors.New("personalconn: the person has an active connection of this kind")
	// ErrNotConnected means the person has no active connection of this kind. The person can connect one; nobody else's is used.
	ErrNotConnected = errors.New("personalconn: the person has no active connection")
	// ErrNotDirect means the person did not come in with their own sign-in, or that the path was not recorded.
	ErrNotDirect = errors.New("personalconn: the person did not sign in directly")
	// ErrNotAnOrigin means the destination is not an https origin in its one written form.
	ErrNotAnOrigin = errors.New("personalconn: the destination is not a normalised https origin")
)

const uniqueViolation = "23505"

// Connection is what a person connects.
type Connection struct {
	AccountID   string // uuid
	Principal   string // the verified principal
	Environment string // dev, stg or prod
	Kind        string // for example google.calendar
	Destination string // the exact https origin the credential may be sent to
	Scopes      []string
	Via         string // the path by which the person came in (server.Principal.Via)
}

// Store writes connections. Its pool connects as robotelos_broker, never as an owner or a superuser: row level security would not apply.
type Store struct {
	pool *pgxpool.Pool
	keys fleetsecrets.KeyProvider
}

// NewStore returns a Store that encrypts credentials with the keys of kp.
func NewStore(pool *pgxpool.Pool, kp fleetsecrets.KeyProvider) (*Store, error) {
	if pool == nil || kp == nil {
		return nil, errors.New("personalconn: a store needs a database pool and a key provider")
	}
	return &Store{pool: pool, keys: kp}, nil
}

// Connect stores an active connection with its first credential, in one transaction, and returns the id of the connection. A person who
// has one of this kind already gets ErrAlreadyConnected, and nothing changes.
func (s *Store) Connect(ctx context.Context, c Connection, credential string) (string, error) {
	if c.Via != server.ViaDirect {
		return "", ErrNotDirect
	}
	if !isOrigin(c.Destination) {
		return "", ErrNotAnOrigin
	}
	id, version := uuid.NewString(), uuid.NewString()
	env, err := fleetsecrets.SealPersonal(ctx, s.keys, binding(c.AccountID, c.Principal, c.Environment, c.Kind, id, version), []byte(credential))
	if err != nil {
		return "", fmt.Errorf("personalconn: encrypt the credential: %w", err)
	}
	scopes := c.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := actAs(ctx, tx, c.AccountID, c.Principal); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO personal_connections
			(account_id, connection_id, principal, environment, kind, destination, scopes, via, credential_version_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			c.AccountID, id, c.Principal, c.Environment, c.Kind, c.Destination, scopes, c.Via, version); err != nil {
			return fmt.Errorf("store the connection: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO personal_credential_versions
			(account_id, connection_id, principal, version_id, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			c.AccountID, id, c.Principal, version, env.Format, env.WrappedDEK, env.KEKID, env.KEKVersion, env.Nonce, env.Ciphertext); err != nil {
			return fmt.Errorf("store the credential: %w", err)
		}
		return nil
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == "personal_connections_one_active" {
		return "", ErrAlreadyConnected
	}
	if err != nil {
		return "", fmt.Errorf("personalconn: connect: %w", err)
	}
	return id, nil
}

// Revoke ends a connection of the person: the next Resolve does not find it. A connection that is not active, or is another person's, is
// ErrNotConnected.
func (s *Store) Revoke(ctx context.Context, accountID, principal, connectionID string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := actAs(ctx, tx, accountID, principal); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE personal_connections SET state = 'REVOKED', updated_at = now()
			WHERE account_id = $1 AND principal = $2 AND connection_id = $3 AND state = 'ACTIVE'`, accountID, principal, connectionID)
		if err != nil {
			return fmt.Errorf("end the connection: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotConnected
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("personalconn: revoke: %w", err)
	}
	return nil
}

// isOrigin says whether s is https, a host and an optional port in the one form the transport will compare: lower case, without the
// default port, a path, a user or a wildcard. Another spelling is refused and not rewritten, because it comes from the operator.
func isOrigin(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || !hostName.MatchString(u.Hostname()) || s != "https://"+u.Host {
		return false
	}
	port := u.Port()
	if port == "" {
		return u.Host == u.Hostname()
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n < 65536 && n != 443 && strconv.Itoa(n) == port
}

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// actAs binds the transaction to one person of one account, as row level security needs.
func actAs(ctx context.Context, tx pgx.Tx, accountID, principal string) error {
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true), set_config('robotelos.principal', $2, true)`, accountID, principal); err != nil {
		return fmt.Errorf("bind the principal: %w", err)
	}
	return nil
}

func binding(accountID, principal, environment, kind, connectionID, versionID string) fleetsecrets.PersonalBinding {
	return fleetsecrets.PersonalBinding{
		AccountID: accountID, Environment: environment, SecretID: kind, VersionID: versionID, Principal: principal, ConnectionID: connectionID,
	}
}
