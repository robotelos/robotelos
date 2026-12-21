// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package participationstore records in PostgreSQL which process owns the assistant's part in a phone call, and which assistants were
// asked for (issue #533, docs/architecture/design-durable-participation.md). At most one assistant is open for each account and call.
//
// The frame gate of slice P2 asks only [Ownership.AudioAllowed] whether the owner's lease allows audio. That is necessary and not
// sufficient: audio also needs an activation of the owner's own epoch that is active and wanted in the list that the last
// [Store.Claim] or [Store.Renew] returned.
//
// AudioAllowed does not remember. After an [ErrLost] a claim under the same name can succeed while the lease in the database still
// runs, and then the same activation may have audio again. Audio that was closed stays closed only because the gate keeps it closed,
// or because the owner closes the activation.
//
// Each create and attach is written down before it is sent ([Store.Begin]), and its result after it ([Store.Finish]). An activation for
// which one was begun ends only after a look at the media server ([Store.StartLook], [Store.End]). The caller sends the commands and
// looks; this package only keeps the record.
//
// [Finder] finds the calls of a stopped owner in all accounts, with a login of its own that only reads, and which resource names belong
// to an open activation ([Finder.InUse]). [Store.StartCheck] and
// [Store.Postpone] store when such a call is looked at again.
//
// An [Operator] is the view of a person who writes an activation off when its media server is gone for good: a role and a record table
// of their own, and two commands of robotelos-migrate. `robotelos-participation` runs the sweep and the search; nothing deploys it yet (no image, no chart).
//
// [Finder.Open] counts the open activations for the metrics of runtime/participation/participationmetrics, which `robotelos-participation`
// exports.
//
// The package runtime/participation uses the store for the record of a call. `robotelos-participation` uses both packages for the sweep and the search, and no process lets an assistant in.
package participationstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// The errors of the store, for errors.Is. No text names a principal, a grant or an account.
var (
	ErrInvalid  = errors.New("invalid value")
	ErrNotFound = errors.New("not found")
	// ErrOwned: another owner holds the call and its lease runs.
	ErrOwned = errors.New("another owner holds the call")
	// ErrLost: the caller does not own the call any more, or the answer came too late to rely on it. It closes the audio.
	ErrLost = errors.New("the ownership of the call is lost")
	// ErrBusy: an activation of the call is open or written off, perhaps one of another generation.
	ErrBusy = errors.New("an activation of the call has not ended")
	// ErrConflict: the activation ID or the resource name was used for something else, or the row does not know the command of a result.
	ErrConflict = errors.New("does not match what is stored")
	// ErrOldStore: the call is from before a restore of the database. It can only be cleaned up.
	ErrOldStore = errors.New("the call belongs to another store epoch")
	// ErrSettling: it is too early. The error is a [SettlingError], which holds the time to wait.
	ErrSettling = errors.New("not settled")
	// ErrRefused: a rule of the store or of the tables does not allow the change. The lease or the store epoch can also have changed
	// while the operation ran: the caller renews or claims again.
	ErrRefused = errors.New("refused by a rule of the store")
	// ErrUnclear: a command is on its way, or nobody knows what it did. The owner closes the activation and then looks.
	ErrUnclear = errors.New("the result of a command is unclear: close, then look, never repeat the command")
	// ErrLate: the command was stored, but its time has passed. Nothing was sent. The owner finishes it with NothingCreated for a create
	// or Present for an attach, or closes the activation.
	ErrLate = errors.New("the command must not be sent any more")
)

// SettlingError is an ErrSettling with the time that is left on the clock of the database. Zero means that the time has passed and
// that only a look at the media server can settle it.
type SettlingError struct{ Wait time.Duration }

func (e *SettlingError) Error() string { return fmt.Sprintf("%v: %v left", ErrSettling, e.Wait) }

// Unwrap makes errors.Is(err, ErrSettling) true.
func (e *SettlingError) Unwrap() error { return ErrSettling }

// Timing holds the times of the store. There are no defaults: the process that opens the store sets them.
type Timing struct {
	// Lease is how long a claim or a renewal of the call holds. The owner stops Margin earlier. The same margin ends a permission,
	// whose length comes with each request.
	Lease, Margin time.Duration
	// Command is the time to send one command to the media server. Settle is the time after which a late one has shown itself.
	Command, Settle time.Duration
	// LockTimeout bounds each wait for a lock.
	LockTimeout time.Duration
}

// idleLimit is how long a transaction of the store may wait for the next statement of its owner: half the lease. PostgreSQL ends
// the session of an owner that froze inside a transaction, so that the lock on the call goes to the next owner (issue #750).
func (t Timing) idleLimit() time.Duration { return t.Lease / 2 }

// maxAhead is a rule of the tables: no time is further from now.
const maxAhead = time.Hour

func (t Timing) check() error {
	for _, d := range []time.Duration{t.Lease, t.Margin, t.Command, t.Settle} {
		if d <= 0 || d > maxAhead {
			return fmt.Errorf("%w: each time is more than zero and at most %v", ErrInvalid, maxAhead)
		}
	}
	if t.idleLimit() < time.Millisecond { // PostgreSQL counts in milliseconds, and zero turns the limit off
		return fmt.Errorf("%w: half the lease is at least 1ms", ErrInvalid)
	}
	if t.Margin >= t.Lease {
		return fmt.Errorf("%w: the margin is shorter than the lease", ErrInvalid)
	}
	if t.Command+t.Settle > maxAhead {
		return fmt.Errorf("%w: command and settle time are at most %v together", ErrInvalid, maxAhead)
	}
	if err := pglock.ValidateBound(t.LockTimeout); err != nil {
		return fmt.Errorf("%w: lock timeout: %w", ErrInvalid, err)
	}
	return nil
}

// Store reads and writes the participation tables. It is safe for concurrent use.
type Store struct {
	db     *sql.DB
	timing Timing
	now    func() time.Time
}

// New returns a store on db, whose login works as the role robotelos_participation.
func New(db *sql.DB, timing Timing) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: no database", ErrInvalid)
	}
	if err := timing.check(); err != nil {
		return nil, err
	}
	return &Store{db: db, timing: timing, now: time.Now}, nil
}

// Key names one generation of a call in one account.
type Key struct {
	Account    string
	Call       string
	Generation int64
}

var (
	callID     = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
	digitsOnly = regexp.MustCompile(`^\d+$`)
)

func (k Key) check() error {
	if err := checkText("the account", k.Account, 255); err != nil {
		return err
	}
	if !callID.MatchString(k.Call) || digitsOnly.MatchString(k.Call) {
		return fmt.Errorf("%w: the call ID has 16 to 128 letters, digits, _ and -, and not only digits", ErrInvalid)
	}
	if k.Generation <= 0 {
		return fmt.Errorf("%w: the generation is more than zero", ErrInvalid)
	}
	return nil
}

// checkText refuses what a text column of the tables refuses. The error does not repeat the value.
func checkText(name, value string, most int) error {
	if n := utf8.RuneCountInString(value); n < 1 || n > most || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%w: %s has 1 to %d characters", ErrInvalid, name, most)
	}
	return nil
}

// call is the row of a call, read under its lock.
type call struct {
	owner      string
	epoch      int64
	storeEpoch string
	running    bool // the lease runs
	leaseUntil time.Time

	currentStore string // the store epoch of the database
	rotatedAt    time.Time
	now          time.Time // the clock of the database

	start time.Time // the local clock before the first request of this attempt
}

func (c call) heldBy(own Ownership) bool {
	return c.owner == own.Owner && c.epoch == own.Epoch && c.storeEpoch == own.StoreEpoch
}

// attempts is how often a transaction runs when PostgreSQL ends it because of a deadlock.
const attempts = 4

const sqlstateDeadlock = "40P01"

// inCall runs fn in a transaction that is bound to the account of key and holds the lock on the call. Every operation takes this lock
// first and the activation after it. When the call does not exist, the error is missing; a nil missing creates the call.
//
// Only a transaction that PostgreSQL ended because of a deadlock runs again: nothing of it was stored. After a lost answer to the
// commit nobody knows that, so the caller decides.
func (s *Store) inCall(ctx context.Context, key Key, missing error, fn func(tx *sql.Tx, c call) error) error {
	var err error
	for range attempts {
		err = s.tryInCall(ctx, key, missing, fn)
		if pe, ok := errors.AsType[*pgconn.PgError](err); !ok || pe.Code != sqlstateDeadlock {
			break
		}
	}
	return err
}

func (s *Store) tryInCall(ctx context.Context, key Key, missing error, fn func(tx *sql.Tx, c call) error) error {
	start := s.now()
	// The guards of the tables need READ COMMITTED, so the default of the database must not decide.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The settings end with the transaction, so they do not stay on the connection of the pool. The idle limit is in force before
	// the first lock is taken: an owner that freezes inside the transaction keeps no lock for longer than it.
	if _, err := tx.ExecContext(ctx, `SELECT set_config('idle_in_transaction_session_timeout', $2, true),
		set_config('robotelos.account_id', $1, true)`,
		key.Account, strconv.FormatInt(s.timing.idleLimit().Milliseconds(), 10)); err != nil {
		return fmt.Errorf("set account and idle limit: %w", err)
	}
	if err := pglock.SetLockTimeoutSQL(ctx, tx, s.timing.LockTimeout); err != nil {
		return err
	}
	if missing == nil {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_participation_calls (account_id, call_id, generation, store_epoch)
			SELECT $1, $2, $3, epoch FROM robotelos_participation_store
			ON CONFLICT (account_id, call_id, generation) DO NOTHING`, key.Account, key.Call, key.Generation); err != nil {
			return writeError("create the call", err)
		}
		missing = ErrNotFound
	}
	c, err := lockCall(ctx, tx, key, missing)
	if err != nil {
		return err
	}
	c.start = start
	if err := fn(tx, c); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func lockCall(ctx context.Context, tx *sql.Tx, key Key, missing error) (call, error) {
	var locked bool
	err := tx.QueryRowContext(ctx, `
		SELECT true FROM robotelos_participation_calls WHERE account_id = $1 AND call_id = $2 AND generation = $3
		   FOR NO KEY UPDATE`, key.Account, key.Call, key.Generation).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return call{}, missing
	}
	if err != nil {
		return call{}, fmt.Errorf("lock the call: %w", pglock.Classify(err))
	}
	// A statement of its own: one that waits for the lock can read the clock and the store epoch before it waits.
	var c call
	var lease sql.NullTime
	if err := tx.QueryRowContext(ctx, `
		SELECT c.owner, c.epoch, c.store_epoch::text, COALESCE(c.lease_until > clock_timestamp(), false), c.lease_until,
		       s.epoch::text, s.rotated_at, clock_timestamp()
		  FROM robotelos_participation_calls c CROSS JOIN robotelos_participation_store s
		 WHERE c.account_id = $1 AND c.call_id = $2 AND c.generation = $3`, key.Account, key.Call, key.Generation).
		Scan(&c.owner, &c.epoch, &c.storeEpoch, &c.running, &lease, &c.currentStore, &c.rotatedAt, &c.now); err != nil {
		return call{}, fmt.Errorf("read the call: %w", err)
	}
	c.leaseUntil = lease.Time
	return c, nil
}

// writeError names what failed. A rule of the tables (SQLSTATE class 23) is an ErrRefused, and a lock wait that took too long is a
// pglock.ErrLockTimeout.
func writeError(what string, err error) error {
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok && strings.HasPrefix(pe.Code, "23") {
		return fmt.Errorf("%s: %w: %w", what, ErrRefused, err)
	}
	return fmt.Errorf("%s: %w", what, pglock.Classify(err))
}
