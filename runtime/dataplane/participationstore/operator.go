// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

const (
	// MostStuck is the most activations that one [Operator.Stuck] returns.
	MostStuck = 1000
	// MostOperatorName and MostReason are the limits of the record, as the CHECKs of the table set them.
	MostOperatorName = 200
	MostReason       = 1000

	// operatorLimit bounds each wait for a lock and the idle time inside a transaction of the operator. The record holds the row of
	// one activation, and a controller that waits for it must not wait for a person who froze. It is far below the lease of an owner.
	operatorLimit = 2 * time.Second

	// roleController is the role of the controllers, which an operator is not.
	roleController = "robotelos_participation"

	sqlstateForeignKey = "23503"
	sqlstateCheck      = "23514"
)

// ErrUnknown says that the commit of a write-off failed, so it is not known whether the activation is written off. Running the same write-off
// again reads the record when there is one, and writes the activation off when there is none. An error before the commit leaves
// nothing changed by this run.
var ErrUnknown = errors.New("the result of the write-off is not known")

// errCommit marks the error of the commit of a transaction, so that only a write-off turns it into [ErrUnknown].
var errCommit = errors.New("commit")

// Operator is the view of a person who looks after activations that cannot be ended. It lists the closing ones and writes one off.
// It is safe for concurrent use.
type Operator struct{ db *sql.DB }

// NewOperator returns an operator on db, whose login is a member of the role robotelos_participation_operator. Every method refuses
// a superuser, a login that bypasses row-level security, a login that is no operator, a login that is a member of the controller
// role (one person or process, one job), and a read copy. A login of an owner of the tables is not refused for being the owner,
// because the rules bind it; one with CREATEROLE is a member of the roles that it made (PostgreSQL 16 and later) and is refused for
// that, which is expected but not shown by a test. No rule binds a superuser, and the login in the record would name nobody.
func NewOperator(db *sql.DB) (*Operator, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: no database", ErrInvalid)
	}
	return &Operator{db: db}, nil
}

// Record says who wrote an activation off. Login is the proof; Operator is what the person typed, a claim.
type Record struct {
	Operator string
	Reason   string
	Login    string
	// At is on the clock of the database.
	At time.Time
	// Already is set by [Operator.WriteOff] when the activation had been written off before: the record is the first one.
	Already bool
}

// Entry is one open activation as the operator sees it. Its times are of the clock of the database.
type Entry struct {
	Key          Key
	ActivationID string
	State        string
	Provider     string
	Resource     string
	Observed     string
	Operation    string
	Checks       int
	Created      time.Time
	Changed      time.Time
	SettleAfter  time.Time // zero when no create or attach was ever begun
	NextCheck    time.Time // zero when no check is planned
	// Closing is when the activation began to close, on the clock of the database. It is zero for a reserved or active activation. For
	// a row from before the time was kept it is the time of the request: too old rather than too young.
	Closing time.Time
	// Held is true when an owner of the call has a running lease. That process may go on trying to take the assistant out.
	Held bool
	// Now is the clock of the database at the time of the answer. An age is never counted on the clock of the operator's machine.
	Now time.Time
	// Record is set when the activation was written off.
	Record *Record
}

// WriteOff asks to write one activation off.
type WriteOff struct {
	Key          Key
	ActivationID string
	// Operator is the name that the person types. The reason says why the assistant cannot be proved gone.
	Operator string
	Reason   string
}

// Check refuses what the record would refuse, so that a caller refuses the same input before it asks the database.
func (w WriteOff) Check() error {
	if err := w.Key.check(); err != nil {
		return err
	}
	if err := checkText("the activation ID", w.ActivationID, 128); err != nil {
		return err
	}
	if err := checkLine("the name of the operator", w.Operator, MostOperatorName); err != nil {
		return err
	}
	return checkLine("the reason", w.Reason, MostReason)
}

// checkLine adds to checkText what the CHECKs of the record add: no space at either end, no control character.
func checkLine(name, value string, most int) error {
	if err := checkText(name, value, most); err != nil {
		return err
	}
	if value != strings.Trim(value, " ") || strings.ContainsFunc(value, unicode.IsControl) {
		return fmt.Errorf("%w: %s has no space at either end and no control character", ErrInvalid, name)
	}
	return nil
}

// Stuck returns at most limit activations in the state closing, the one that has been closing for longest first. Each of them is one that the sweep still tries to
// take out. Row-level security would show another login no rows and no error, so a login that does not work as the operator gets
// an error, and never an empty list.
func (o *Operator) Stuck(ctx context.Context, limit int) ([]Entry, error) {
	if limit < 1 || limit > MostStuck {
		return nil, fmt.Errorf("%w: the limit is 1 to %d", ErrInvalid, MostStuck)
	}
	var entries []Entry
	err := o.inTx(ctx, func(tx *sql.Tx) (err error) {
		entries, err = queryEntries(ctx, tx, `WHERE p.state = 'closing'
			ORDER BY COALESCE(p.closing_at, p.created_at), p.account_id, p.call_id, p.generation LIMIT $1`, limit)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("find the stuck activations: %w", err)
	}
	return entries, nil
}

// Find returns one activation that has not ended, with its record when it was written off. An activation that has ended, or that
// does not exist, is an [ErrNotFound].
func (o *Operator) Find(ctx context.Context, key Key, activationID string) (Entry, error) {
	if err := key.check(); err != nil {
		return Entry{}, err
	}
	if err := checkText("the activation ID", activationID, 128); err != nil {
		return Entry{}, err
	}
	var entries []Entry
	err := o.inTx(ctx, func(tx *sql.Tx) (err error) {
		entries, err = queryEntries(ctx, tx, `WHERE p.account_id = $1 AND p.call_id = $2 AND p.generation = $3 AND p.activation_id = $4`,
			key.Account, key.Call, key.Generation, activationID)
		return err
	})
	switch {
	case err != nil:
		return Entry{}, fmt.Errorf("find the activation: %w", err)
	case len(entries) == 0:
		return Entry{}, fmt.Errorf("find the activation: %w", ErrNotFound)
	}
	return entries[0], nil
}

// WriteOff writes one closing activation off and records who did it, in one transaction. A repeat returns the first record with
// Already set, so a repeat after a lost answer is safe. An activation in another state is an [ErrRefused], one that does not exist
// an [ErrNotFound]. The call stays blocked for a new assistant.
//
// The error of the commit is an [ErrUnknown]: the write-off may have happened. The caller runs it again and reads the record.
func (o *Operator) WriteOff(ctx context.Context, w WriteOff) (Record, error) {
	if err := w.Check(); err != nil {
		return Record{}, err
	}
	var rec Record
	err := o.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		rec, err = insertRecord(ctx, tx, w)
		return err
	})
	if errors.Is(err, errCommit) {
		err = fmt.Errorf("%w: %w", ErrUnknown, err)
	}
	if err != nil {
		return Record{}, fmt.Errorf("write the activation off: %w", err)
	}
	return rec, nil
}

// insertRecord writes the record, whose trigger writes the activation off. A second record for the activation is not written: its
// first one is read instead.
func insertRecord(ctx context.Context, tx *sql.Tx, w WriteOff) (Record, error) {
	k := w.Key
	rec, err := scanRecord(tx.QueryRowContext(ctx, `
		INSERT INTO robotelos_participation_write_offs (account_id, call_id, generation, activation_id, operator_name, reason)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING
		RETURNING operator_name, reason, login, written_off_at`, k.Account, k.Call, k.Generation, w.ActivationID, w.Operator, w.Reason))
	if errors.Is(err, sql.ErrNoRows) {
		rec, err = scanRecord(tx.QueryRowContext(ctx, `
			SELECT operator_name, reason, login, written_off_at FROM robotelos_participation_write_offs
			 WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND activation_id = $4`, k.Account, k.Call, k.Generation, w.ActivationID))
		rec.Already = true
	}
	if err != nil {
		return Record{}, writeOffError(err)
	}
	return rec, nil
}

func scanRecord(row *sql.Row) (r Record, err error) {
	err = row.Scan(&r.Operator, &r.Reason, &r.Login, &r.At)
	return r, err
}

// writeOffError sorts the errors of the tables: a foreign key means that the activation is unknown, any other rule that it is not
// one to write off.
func writeOffError(err error) error {
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok && pe.Code == sqlstateForeignKey {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return writeError("record", err)
}

// inTx runs fn in a transaction of the operator. The limits are in force before the first lock is taken, and the rights are proved
// before anything is read or written, in the same transaction.
func (o *Operator) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := o.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('idle_in_transaction_session_timeout', $1, true)`,
		strconv.FormatInt(operatorLimit.Milliseconds(), 10)); err != nil {
		return fmt.Errorf("set the idle limit: %w", err)
	}
	if err := pglock.SetLockTimeoutSQL(ctx, tx, operatorLimit); err != nil {
		return err
	}
	if err := proveRights(ctx, tx); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: %w", errCommit, err)
	}
	return nil
}

// proveRights refuses what row-level security would answer with no rows and no error. A read copy can be behind. A superuser and a
// login that bypasses row-level security are bound by no rule, and the login that the record keeps would name nobody. Both the role
// in use and the login of the session must be clean: SET ROLE does not hide a superuser.
func proveRights(ctx context.Context, tx *sql.Tx) error {
	var recovery, operator, bound, controller bool
	if err := tx.QueryRowContext(ctx, `
		SELECT pg_catalog.pg_is_in_recovery(),
		       pg_catalog.pg_has_role(current_user, 'robotelos_participation_operator', 'USAGE'),
		       NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname IN (current_user, session_user) AND (rolsuper OR rolbypassrls)),
		       pg_catalog.pg_has_role(current_user, $1::text, 'MEMBER') OR pg_catalog.pg_has_role(session_user, $1::text, 'MEMBER')`, roleController).
		Scan(&recovery, &operator, &bound, &controller); err != nil {
		return fmt.Errorf("prove the rights: %w", err)
	}
	switch {
	case recovery:
		return fmt.Errorf("prove the rights: %w: the database is a read copy", ErrRefused)
	case !operator:
		return fmt.Errorf("prove the rights: %w: the login does not work as the operator", ErrRefused)
	case !bound:
		return fmt.Errorf("prove the rights: %w: a superuser or a login that bypasses row-level security is not an operator", ErrRefused)
	case controller:
		return fmt.Errorf("prove the rights: %w: a member of the controller role is not an operator", ErrRefused)
	}
	return nil
}

const entryColumns = `
	SELECT p.account_id, p.call_id, p.generation, p.activation_id, p.state, p.provider, p.resource_id, p.observed, p.operation,
	       p.checks, p.created_at, p.updated_at, p.settle_after, p.next_check,
	       CASE WHEN p.state IN ('closing', 'written_off') THEN COALESCE(p.closing_at, p.created_at) END,
	       COALESCE(c.owner <> '' AND c.lease_until > clock_timestamp(), false), clock_timestamp(),
	       w.operator_name, w.reason, w.login, w.written_off_at
	  FROM robotelos_participations p
	  JOIN robotelos_participation_calls c ON c.account_id = p.account_id AND c.call_id = p.call_id AND c.generation = p.generation
	  LEFT JOIN robotelos_participation_write_offs w ON w.account_id = p.account_id AND w.call_id = p.call_id
	       AND w.generation = p.generation AND w.activation_id = p.activation_id `

func queryEntries(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]Entry, error) {
	rows, err := tx.QueryContext(ctx, entryColumns+where, args...)
	if err != nil {
		return nil, fmt.Errorf("read the activations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var entries []Entry
	for rows.Next() {
		var e Entry
		var settle, next, closing, wroteAt sql.NullTime
		var who, why, login sql.NullString
		if err := rows.Scan(&e.Key.Account, &e.Key.Call, &e.Key.Generation, &e.ActivationID, &e.State, &e.Provider, &e.Resource,
			&e.Observed, &e.Operation, &e.Checks, &e.Created, &e.Changed, &settle, &next, &closing, &e.Held, &e.Now, &who, &why, &login, &wroteAt); err != nil {
			return nil, fmt.Errorf("read an activation: %w", err)
		}
		e.SettleAfter, e.NextCheck, e.Closing = settle.Time, next.Time, closing.Time
		if who.Valid {
			e.Record = &Record{Operator: who.String, Reason: why.String, Login: login.String, At: wroteAt.Time}
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
