// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personalconn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
)

var (
	// ErrNoRun means there is no run of this id that is under way.
	ErrNoRun = errors.New("personalconn: no such run is under way")
	// ErrNoPrincipal means the run acts for no person whose connection could be used.
	ErrNoPrincipal = errors.New("personalconn: the run acts for no person")
	// ErrNotPersonal means the capability uses no personal connection.
	ErrNotPersonal = errors.New("personalconn: the capability uses no personal connection")
)

// Kinds names the kind of connection a capability needs. It is false for a capability that needs none.
type Kinds func(capability string) (kind string, ok bool)

// Credential is what a call of a run may present, and where. It never prints its token.
type Credential struct {
	ConnectionID string
	VersionID    string
	Destination  string // the only origin the token may be sent to
	Scopes       []string
	// token is a function because fmt prints the fields of a value that sits in an unexported field without asking its String.
	token func() string
}

const redacted = "[redacted]"

// Token is the credential in clear. Its caller sends it to Destination and nowhere else.
func (c Credential) Token() string {
	if c.token == nil {
		return ""
	}
	return c.token()
}

// String names the connection without the token.
func (c Credential) String() string {
	return "personalconn.Credential{" + c.ConnectionID + " " + redacted + "}"
}

// GoString is String, for %#v.
func (c Credential) GoString() string { return c.String() }

// LogValue is String, for slog.
func (c Credential) LogValue() slog.Value { return slog.StringValue(c.String()) }

// Resolver finds the credential of a run. Its pool connects as robotelos_broker.
type Resolver struct {
	pool  *pgxpool.Pool
	keys  fleetsecrets.KeyProvider
	kinds Kinds
}

// NewResolver returns a Resolver that opens credentials with the keys of kp.
func NewResolver(pool *pgxpool.Pool, kp fleetsecrets.KeyProvider, kinds Kinds) (*Resolver, error) {
	if pool == nil || kp == nil || kinds == nil {
		return nil, errors.New("personalconn: a resolver needs a database pool, a key provider and the kinds of the capabilities")
	}
	return &Resolver{pool: pool, keys: kp, kinds: kinds}, nil
}

// Resolve returns the credential that the run may use for the capability: the one of the person the run acts for. No argument names an
// account, a person or a connection. Every error means that nothing may be sent; ErrNotConnected is the one the person can end by
// connecting.
func (r *Resolver) Resolve(ctx context.Context, runID, capability string) (Credential, error) {
	kind, ok := r.kinds(capability)
	if !ok || kind == "" {
		return Credential{}, ErrNotPersonal
	}
	var (
		cred Credential
		b    fleetsecrets.PersonalBinding
		env  fleetsecrets.Envelope
	)
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		w, err := whoseRun(ctx, tx, runID)
		if err != nil {
			return err
		}
		if err := actAs(ctx, tx, w.account, w.principal); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT c.connection_id::text, c.credential_version_id::text, c.destination, c.scopes,
			v.format_version, v.wrapped_dek, v.kek_id, v.kek_version, v.nonce, v.ciphertext
			FROM personal_connections c
			JOIN personal_credential_versions v ON v.account_id = c.account_id AND v.connection_id = c.connection_id
				AND v.principal = c.principal AND v.version_id = c.credential_version_id
			WHERE c.account_id = $1 AND c.principal = $2 AND c.environment = $3 AND c.kind = $4 AND c.state = 'ACTIVE'`,
			w.account, w.principal, w.environment, kind).
			Scan(&cred.ConnectionID, &cred.VersionID, &cred.Destination, &cred.Scopes,
				&env.Format, &env.WrappedDEK, &env.KEKID, &env.KEKVersion, &env.Nonce, &env.Ciphertext)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotConnected
		}
		if err != nil {
			return fmt.Errorf("read the connection: %w", err)
		}
		b = binding(w.account, w.principal, w.environment, kind, cred.ConnectionID, cred.VersionID)
		return nil
	})
	if err != nil {
		return Credential{}, fmt.Errorf("personalconn: resolve: %w", err)
	}
	token, err := fleetsecrets.OpenPersonal(ctx, r.keys, b, env)
	if err != nil {
		return Credential{}, fmt.Errorf("personalconn: open the credential: %w", err)
	}
	cred.token = func() string { return string(token) }
	return cred, nil
}

// caller is who a run acts for.
type caller struct{ account, principal, environment string }

// whoseRun reads who the run acts for from the run itself. A path that was not recorded is refused like a gateway's.
func whoseRun(ctx context.Context, tx pgx.Tx, runID string) (caller, error) {
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.run_id', $1, true)`, runID); err != nil {
		return caller{}, fmt.Errorf("bind the run: %w", err)
	}
	var (
		c   caller
		via string
	)
	err := tx.QueryRow(ctx, `SELECT account_id, COALESCE(owner_principal, ''), COALESCE(owner_environment, ''), COALESCE(owner_via, '')
		FROM robotelos_engine_runs WHERE run_id = $1 AND status = 'RUNNING'`, runID).Scan(&c.account, &c.principal, &c.environment, &via)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return caller{}, ErrNoRun
	case err != nil:
		return caller{}, fmt.Errorf("read the run: %w", err)
	case c.principal == "":
		return caller{}, ErrNoPrincipal
	case via != server.ViaDirect:
		return caller{}, ErrNotDirect
	}
	if _, err := uuid.Parse(c.account); err != nil {
		return caller{}, ErrNotConnected // connections belong to accounts of the control plane, whose ids are uuids
	}
	return c, nil
}
