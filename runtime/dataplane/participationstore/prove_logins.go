// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"fmt"
	"strconv"
	"time"
)

// RequiredSchemaVersion is the newest migration of the participation tables that this package needs.
const RequiredSchemaVersion = "20261224130000"

// roleSweeper is the role of the login of the search.
const roleSweeper = "robotelos_participation_sweeper"

// ProveLogins refuses two logins that are not the two agreed ones, on one database that is new enough. The store's login works as the
// controller role and nothing else, and the finder's login as the sweeper and nothing else. Row-level security would show a wrong login
// no rows and no error, so a process proves the logins before it relies on what they see.
//
// The error is an [ErrRefused] when a rule is broken, and says which login and which rule. An error that is no ErrRefused means that the
// database did not answer, or that the proof could not be made. No error holds an address or a password. Nothing is written: both
// transactions are read only and are rolled back.
//
// Both logins must see one database: the store's transaction takes an advisory lock with a random key, and the finder's login must not
// get it. Advisory locks belong to one database of one server. The two logins must also see the same table, which a different
// search_path would not.
func ProveLogins(ctx context.Context, store *Store, finder *Finder) error {
	if store == nil || finder == nil {
		return fmt.Errorf("prove the logins: %w: a store and a finder are needed", ErrInvalid)
	}
	limit, lock := store.timing.idleLimit(), store.timing.LockTimeout
	calls, err := beginProof(ctx, store.db, side{what: "the login of the calls", role: roleController}, limit, lock)
	if err != nil {
		return err
	}
	defer calls.end()
	search, err := beginProof(ctx, finder.db, side{what: "the login of the search", role: roleSweeper}, limit, lock)
	if err != nil {
		return err
	}
	defer search.end()

	var tables [2]int64
	for i, s := range []*proof{calls, search} {
		if tables[i], err = s.proveRights(ctx); err != nil {
			return err
		}
	}
	if tables[0] != tables[1] {
		return fmt.Errorf("prove the logins: %w: the two logins do not see the same participation tables, check the search_path", ErrRefused)
	}
	key, err := takeKey(ctx, calls)
	if err != nil {
		return err
	}
	return tryKey(ctx, calls, search, key)
}

// side names a login for an error and the one role it works as.
type side struct{ what, role string }

// proof is one open transaction of one login.
type proof struct {
	side
	tx *sql.Tx
}

// end gives the transaction back. Nothing was written, so there is nothing to commit.
func (p *proof) end() { _ = p.tx.Rollback() }

// beginProof opens a read-only transaction with its limits in force before the first statement of the proof. The settings end with the
// transaction, so they do not stay on the connection of the pool.
func beginProof(ctx context.Context, db *sql.DB, s side, idle, lock time.Duration) (*proof, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("prove the logins: %s: begin: %w", s.what, err)
	}
	p := &proof{side: s, tx: tx}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('idle_in_transaction_session_timeout', $1, true), set_config('lock_timeout', $2, true)`,
		strconv.FormatInt(idle.Milliseconds(), 10), strconv.FormatInt(lock.Milliseconds(), 10)); err != nil {
		p.end()
		return nil, fmt.Errorf("prove the logins: %s: set the limits: %w", s.what, err)
	}
	return p, nil
}

// ask runs a query that returns one row.
func (p *proof) ask(ctx context.Context, what, query string, args []any, dest ...any) error {
	if err := p.tx.QueryRowContext(ctx, query, args...).Scan(dest...); err != nil {
		return fmt.Errorf("prove the logins: %s: %s: %w", p.what, what, err)
	}
	return nil
}

// facts is what the catalog says about one login. The query reads pg_catalog only, so that a login with no right on the tables gets
// an ErrRefused from [facts.refusal] and not a permission error.
type facts struct {
	recovery bool // a read copy can be behind
	works    bool // current_user has the rights of its role without SET ROLE (USAGE): a member that inherits them
	bound    bool // neither current_user nor session_user is a superuser or bypasses row-level security
	alone    bool // neither is a member of any role except itself and its own role
	owns     bool // one of them owns a participation table, which row-level security would not bind
	versions bool // the table of the schema versions exists on the search_path
	table    sql.NullInt64
}

const factsQuery = `
	SELECT pg_catalog.pg_is_in_recovery(),
	       pg_catalog.pg_has_role(current_user, $1::text, 'USAGE'),
	       NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname IN (current_user, session_user) AND (rolsuper OR rolbypassrls)),
	       NOT EXISTS (SELECT FROM pg_catalog.pg_roles r WHERE r.rolname <> $1::text AND (
	           (r.rolname <> current_user AND pg_catalog.pg_has_role(current_user, r.oid, 'MEMBER'))
	        OR (r.rolname <> session_user AND pg_catalog.pg_has_role(session_user, r.oid, 'MEMBER')))),
	       EXISTS (SELECT FROM pg_catalog.pg_class c
	                WHERE c.oid = ANY (ARRAY[pg_catalog.to_regclass('robotelos_participation_store'), pg_catalog.to_regclass('robotelos_participation_calls'),
	                                         pg_catalog.to_regclass('robotelos_participations'), pg_catalog.to_regclass('robotelos_participation_write_offs')]::oid[])
	                  AND c.relowner IN (SELECT oid FROM pg_catalog.pg_roles WHERE rolname IN (current_user, session_user))),
	       pg_catalog.to_regclass('robotelos_schema_migrations') IS NOT NULL,
	       pg_catalog.to_regclass('robotelos_participations')::oid::bigint`

// refusal names the first rule that the login breaks, or is empty.
func (f facts) refusal() string {
	switch {
	case f.recovery:
		return "is on a read copy of the database"
	case !f.works:
		return "does not work as its own role"
	case !f.bound:
		return "is a superuser or bypasses row-level security"
	case !f.alone:
		return "is a member of a role other than its own"
	case f.owns:
		return "owns the participation tables"
	}
	return ""
}

// proveRights proves the rules of one login, in this order: the catalog, the schema version, and that the table is there. It returns
// the identity of the table of the activations as this login sees it.
func (p *proof) proveRights(ctx context.Context) (int64, error) {
	var f facts
	if err := p.ask(ctx, "read the catalog", factsQuery, []any{p.role},
		&f.recovery, &f.works, &f.bound, &f.alone, &f.owns, &f.versions, &f.table); err != nil {
		return 0, err
	}
	if why := f.refusal(); why != "" {
		return 0, fmt.Errorf("prove the logins: %w: %s %s", ErrRefused, p.what, why)
	}
	recorded := false
	if f.versions {
		if err := p.ask(ctx, "read the schema version", `SELECT EXISTS (SELECT 1 FROM robotelos_schema_migrations WHERE version = $1)`,
			[]any{RequiredSchemaVersion}, &recorded); err != nil {
			return 0, err
		}
	}
	if !recorded {
		return 0, fmt.Errorf("prove the logins: %w: %s sees no record of the migration %s: run robotelos-migrate up", ErrRefused, p.what, RequiredSchemaVersion)
	}
	if !f.table.Valid {
		return 0, fmt.Errorf("prove the logins: %w: %s sees no table of the participation", ErrRefused, p.what)
	}
	return f.table.Int64, nil
}

// newKey is the random key of the lock of the proof. A test replaces it.
var newKey = func() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:]) // never fails since Go 1.24: a failure ends the process
	return int64(binary.BigEndian.Uint64(b[:]))
}

// holdKey tries the lock of the key in the transaction of p.
func (p *proof) holdKey(ctx context.Context, key int64) (held bool, err error) {
	err = p.ask(ctx, "take the lock", `SELECT pg_catalog.pg_try_advisory_xact_lock($1)`, []any{key}, &held)
	return held, err
}

// takeKey takes a fresh random key in the store's transaction and returns it. The transaction holds it until it ends. A key that
// someone else holds is an error and not a refusal: nothing is known about the logins.
func takeKey(ctx context.Context, calls *proof) (int64, error) {
	key := newKey()
	held, err := calls.holdKey(ctx, key)
	if err != nil {
		return 0, err
	}
	if !held {
		return 0, fmt.Errorf("prove the logins: %s did not get a fresh key: run the proof again", calls.what)
	}
	return key, nil
}

// tryKey is the last step: the finder's login must not get the key that the store holds, or the two logins are on two databases. When
// it does get the key, the store's transaction is asked again before the logins are blamed: a transaction that has gone away holds
// nothing, which says nothing about the databases.
func tryKey(ctx context.Context, calls, search *proof, key int64) error {
	got, err := search.holdKey(ctx, key)
	if err != nil {
		return err
	}
	if !got {
		return nil
	}
	var alive int
	if err := calls.ask(ctx, "ask again", `SELECT 1`, nil, &alive); err != nil { // a transaction that is alive still holds its lock
		return err
	}
	return fmt.Errorf("prove the logins: %w: the two logins reach two different databases", ErrRefused)
}
