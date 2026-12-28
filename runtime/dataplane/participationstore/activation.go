// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// The states of an activation. The owner writes all but the last one, which only an operator sets.
const (
	StateReserved   = "reserved"
	StateActive     = "active"
	StateClosing    = "closing"
	StateEnded      = "ended"
	StateWrittenOff = "written_off"
)

// What is wanted (present or absent), and what the media server last proved (all four).
const (
	Present = "present"
	Absent  = "absent"
	None    = "none"
	Unknown = "unknown"
)

// Request asks for one assistant in a call.
type Request struct {
	// ID names the request. The same request under the same ID gets the same answer.
	ID        string
	Principal string
	// Other is the other person of the call. It is only in the digest, in no column: the same ID with another one is an [ErrConflict].
	Other           string
	Agent           string
	Audience        string
	Grant           string
	ConsentRevision int64
	// Permission is how long the permission holds from now on. It is longer than the margin.
	Permission time.Duration
	// Provider and Resource name the assistant on the media server. A repeated request gets the names that were stored first.
	Provider string
	Resource string
}

// Activation is one assistant that was asked for, and the receipt for the request. Its times are of the clock of the
// database, except ValidUntil.
type Activation struct {
	ID string
	// OwnerEpoch is the epoch of the owner that reserved it. Only that owner can bring the assistant in.
	OwnerEpoch      int64
	Principal       string
	Agent           string
	Audience        string
	Grant           string
	ConsentRevision int64
	PermissionUntil time.Time
	Provider        string
	Resource        string
	State           string
	Wanted          string
	Observed        string
	// Operation is the command that is on its way to the media server, or empty.
	Operation         string
	OperationEpoch    int64
	OperationDeadline time.Time // zero when no command is on its way
	SettleAfter       time.Time // zero when no create or attach was ever begun

	// ValidUntil is the end of the permission on the local clock: counted from before the request, less the
	// margin. Only the Reserve that stored the activation sets it. For everyone else it is zero, and [Store.RenewPermission] gives a
	// new one.
	ValidUntil time.Time

	digest string
}

// final reports whether nothing writes the activation any more.
func (a Activation) final() bool { return a.State == StateEnded || a.State == StateWrittenOff }

func (r Request) check() error {
	if err := r.checkDigested(); err != nil {
		return err
	}
	for _, f := range []struct {
		name, value string
		most        int
	}{
		{"the provider", r.Provider, 64},
		{"the resource name", r.Resource, 255},
	} {
		if err := checkText(f.name, f.value, f.most); err != nil {
			return err
		}
	}
	if name, ours := strings.CutPrefix(r.Resource, "rbt-"); !ours || name == "" {
		return fmt.Errorf("%w: the resource name starts with rbt-", ErrInvalid)
	}
	return nil
}

// checkDigested checks the ID and the fields that the digest covers.
func (r Request) checkDigested() error {
	for _, f := range []struct {
		name, value string
		most        int
	}{
		{"the activation ID", r.ID, 128},
		{"the principal", r.Principal, 255},
		{"the other person", r.Other, 600},
		{"the agent", r.Agent, 255},
		{"the audience", r.Audience, 255},
		{"the grant", r.Grant, 255},
	} {
		if err := checkText(f.name, f.value, f.most); err != nil {
			return err
		}
	}
	return nil
}

// digest tells whether a repeated request is the same one. It covers what was permitted. The ID finds the receipt, and the duration,
// provider and resource name of a new try may differ. The length before each field keeps the end of one from being read as the start of
// the next.
func (r Request) digest(key Key) string {
	var b []byte
	for _, field := range []string{
		key.Account, key.Call, strconv.FormatInt(key.Generation, 10),
		r.Principal, r.Other, r.Agent, r.Audience, r.Grant, strconv.FormatInt(r.ConsentRevision, 10),
	} {
		b = binary.BigEndian.AppendUint64(b, uint64(len(field)))
		b = append(b, field...)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

const activationColumns = `activation_id, owner_epoch, principal, agent_id, audience, grant_id, consent_revision, permission_until,
	provider, resource_id, state, wanted, observed, operation, operation_epoch, operation_deadline, settle_after, request_digest`

// setClosing takes an activation out for good and forgets the command that is on its way. observed and settle_after stay: a create
// that was sent can still show itself.
const setClosing = `state = 'closing', wanted = 'absent', operation = '', operation_deadline = NULL, updated_at = clock_timestamp()`

// setEnded ends an activation.
const setEnded = `state = 'ended', wanted = 'absent', operation = '', operation_deadline = NULL, ended_at = clock_timestamp(),
	updated_at = clock_timestamp()`

func scanActivation(row interface{ Scan(dest ...any) error }) (Activation, error) {
	var a Activation
	var deadline, settle sql.NullTime
	err := row.Scan(&a.ID, &a.OwnerEpoch, &a.Principal, &a.Agent, &a.Audience, &a.Grant, &a.ConsentRevision, &a.PermissionUntil,
		&a.Provider, &a.Resource, &a.State, &a.Wanted, &a.Observed, &a.Operation, &a.OperationEpoch, &deadline, &settle, &a.digest)
	a.OperationDeadline, a.SettleAfter = deadline.Time, settle.Time
	return a, err
}

// find reads one activation, or is an ErrNotFound.
func find(ctx context.Context, tx *sql.Tx, key Key, id string) (Activation, error) {
	a, err := scanActivation(tx.QueryRowContext(ctx, `
		SELECT `+activationColumns+` FROM robotelos_participations
		 WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND activation_id = $4`, key.Account, key.Call, key.Generation, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Activation{}, ErrNotFound
	}
	if err != nil {
		return Activation{}, fmt.Errorf("read the activation: %w", err)
	}
	return a, nil
}

// notEnded reads the activations of this generation of the call that have not ended, also one that was written off.
func notEnded(ctx context.Context, tx *sql.Tx, key Key) ([]Activation, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT `+activationColumns+` FROM robotelos_participations
		 WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND state <> 'ended'`, key.Account, key.Call, key.Generation)
	if err != nil {
		return nil, fmt.Errorf("read the activations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var open []Activation
	for rows.Next() {
		a, err := scanActivation(rows)
		if err != nil {
			return nil, fmt.Errorf("read an activation: %w", err)
		}
		open = append(open, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the activations: %w", err)
	}
	return open, nil
}

// update writes one activation and returns it. The values of set start at $5.
func update(ctx context.Context, tx *sql.Tx, key Key, id, set string, values ...any) (Activation, error) {
	a, err := scanActivation(tx.QueryRowContext(ctx, `
		UPDATE robotelos_participations SET `+set+`
		 WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND activation_id = $4
		RETURNING `+activationColumns, append([]any{key.Account, key.Call, key.Generation, id}, values...)...))
	if err != nil {
		return Activation{}, writeError("write the activation", err)
	}
	return a, nil
}

// Reserve writes down that the owner wants one assistant in the call, before anything is asked of the media server. fresh is false
// when the request was stored before: then it returns what was stored, to everyone who knows the request, also after the lease. The
// same ID with another content, and a resource name that was used before, are an ErrConflict.
//
// A new activation needs the owner with a running lease, and that no other one of the call is open in any generation. After a restore
// of the database it also needs that no lease and no command of the older life can still run ([SettlingError]). When the lease ends
// while Reserve runs, the rules of the tables refuse it ([ErrRefused]) and nothing is stored.
func (s *Store) Reserve(ctx context.Context, own Ownership, r Request) (a Activation, fresh bool, err error) {
	if err := own.Key.check(); err != nil {
		return Activation{}, false, err
	}
	if err := r.check(); err != nil {
		return Activation{}, false, err
	}
	if err := s.timing.checkPermission(r.Permission); err != nil {
		return Activation{}, false, err
	}
	digest := r.digest(own.Key)
	err = s.inCall(ctx, own.Key, ErrLost, func(tx *sql.Tx, c call) error {
		var err error
		a, err = find(ctx, tx, own.Key, r.ID)
		if err == nil && a.digest != digest {
			return fmt.Errorf("activation ID: %w", ErrConflict)
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := s.mayReserve(ctx, tx, own, c); err != nil {
			return err
		}
		if a, err = insert(ctx, tx, own, r, digest); err != nil {
			return err
		}
		a.ValidUntil, fresh = s.permitted(c, r.Permission), true
		return nil
	})
	if err != nil {
		return Activation{}, false, err
	}
	return a, fresh, nil
}

func (s *Store) mayReserve(ctx context.Context, tx *sql.Tx, own Ownership, c call) error {
	if !c.heldBy(own) || !c.running {
		return ErrLost
	}
	if c.storeEpoch != c.currentStore {
		return ErrOldStore
	}
	if settled := s.settledAfterRestore(c); settled.After(c.now) {
		return &SettlingError{Wait: settled.Sub(c.now)}
	}
	// Asked before the insert, because an insert that fails ends the transaction.
	var generation int64
	err := tx.QueryRowContext(ctx, `
		SELECT generation FROM robotelos_participations WHERE account_id = $1 AND call_id = $2 AND state <> 'ended'`,
		own.Key.Account, own.Key.Call).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("look for an open activation: %w", err)
	}
	return fmt.Errorf("%w: generation %d", ErrBusy, generation)
}

// LongestWait is the longest time that [Store.StartLook] can wait before a look at the media server counts: the one after a restore of
// the database. The wait after a command is not longer.
func (s *Store) LongestWait() time.Duration {
	return max(s.timing.Lease, s.timing.Command) + s.timing.Settle
}

// settledAfterRestore is when no lease and no command of an older life of the database can still show itself.
func (s *Store) settledAfterRestore(c call) time.Time {
	return c.rotatedAt.Add(s.LongestWait())
}

func insert(ctx context.Context, tx *sql.Tx, own Ownership, r Request, digest string) (Activation, error) {
	a, err := scanActivation(tx.QueryRowContext(ctx, `
		INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, owner_epoch, request_digest, principal,
		       agent_id, audience, grant_id, consent_revision, provider, resource_id, permission_until)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, clock_timestamp() + $14 * interval '1 microsecond')
		RETURNING `+activationColumns,
		own.Key.Account, own.Key.Call, own.Key.Generation, r.ID, own.Epoch, digest, r.Principal,
		r.Agent, r.Audience, r.Grant, r.ConsentRevision, r.Provider, r.Resource, r.Permission.Microseconds()))
	if err == nil {
		return a, nil
	}
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pe.ConstraintName {
		case "robotelos_participations_one_open": // another generation was faster
			return Activation{}, ErrBusy
		case "robotelos_participations_resource_once":
			return Activation{}, fmt.Errorf("resource name: %w", ErrConflict)
		}
	}
	return Activation{}, writeError("write the activation", err)
}

// InvitedWith reports whether other is the other person of the request that stored the activation. The other person is in
// no column, only in the digest. key is the one under which the activation was read.
func (a Activation) InvitedWith(key Key, other string) bool {
	r := Request{
		Principal: a.Principal, Other: other, Agent: a.Agent, Audience: a.Audience, Grant: a.Grant, ConsentRevision: a.ConsentRevision,
	}
	return r.digest(key) == a.digest
}

// Compare reads the activation that r.ID names, for any replica, and says whether it was stored for the same request: the
// stored activation when what the digest covers is the same, [ErrConflict] when it is not, and [ErrNotFound] when there is
// none. It writes nothing and needs no owner. Only the ID and the fields of the digest are checked and read: Permission,
// Provider and Resource may be empty.
func (s *Store) Compare(ctx context.Context, key Key, r Request) (Activation, error) {
	if err := r.checkDigested(); err != nil {
		return Activation{}, err
	}
	return s.anyone(ctx, key, r.ID, func(_ *sql.Tx, a Activation) (Activation, error) {
		if a.digest != r.digest(key) {
			return Activation{}, fmt.Errorf("activation ID: %w", ErrConflict)
		}
		return a, nil
	})
}

// Receipt reads one activation, for any replica.
func (s *Store) Receipt(ctx context.Context, key Key, activationID string) (Activation, error) {
	return s.anyone(ctx, key, activationID, func(_ *sql.Tx, a Activation) (Activation, error) { return a, nil })
}

// Dismiss asks for the absence of the assistant, for any replica and for good. The owner sees it at its next renewal. An activation
// that has ended or was written off stays as it is.
func (s *Store) Dismiss(ctx context.Context, key Key, activationID string) (Activation, error) {
	return s.anyone(ctx, key, activationID, func(tx *sql.Tx, a Activation) (Activation, error) {
		if a.Wanted == Absent || a.final() {
			return a, nil
		}
		return update(ctx, tx, key, activationID, `wanted = 'absent', updated_at = clock_timestamp()`)
	})
}

// anyone runs fn with one activation, for a caller that does not have to own the call.
func (s *Store) anyone(ctx context.Context, key Key, id string, fn func(*sql.Tx, Activation) (Activation, error)) (Activation, error) {
	if err := key.check(); err != nil {
		return Activation{}, err
	}
	var a Activation
	err := s.inCall(ctx, key, ErrNotFound, func(tx *sql.Tx, _ call) error {
		found, err := find(ctx, tx, key, id)
		if err != nil {
			return err
		}
		a, err = fn(tx, found)
		return err
	})
	if err != nil {
		return Activation{}, err
	}
	return a, nil
}

// Close takes an activation out for good. The owner needs its epoch and no running lease, also for what an earlier owner reserved. An
// activation that has ended or was written off stays as it is.
func (s *Store) Close(ctx context.Context, own Ownership, activationID string) error {
	return s.owned(ctx, own, activationID, func(tx *sql.Tx, _ call, a Activation) error {
		if a.final() || (a.State == StateClosing && a.Wanted == Absent && a.Operation == "") {
			return nil
		}
		_, err := update(ctx, tx, own.Key, activationID, setClosing)
		return err
	})
}

// EndUnused ends an activation for which no create or attach was ever begun, so nothing can still come in. The owner needs its epoch
// and no running lease. When one was begun, it is an ErrSettling, also after the settle time. After a restore of the database the row
// does not prove that none was begun: ErrOldStore.
func (s *Store) EndUnused(ctx context.Context, own Ownership, activationID string) error {
	return s.owned(ctx, own, activationID, func(tx *sql.Tx, c call, a Activation) error {
		switch {
		case a.State == StateEnded:
			return nil
		case a.State == StateWrittenOff:
			return fmt.Errorf("%w: a written-off activation does not end", ErrRefused)
		case c.storeEpoch != c.currentStore:
			return ErrOldStore
		case !a.SettleAfter.IsZero():
			return &SettlingError{Wait: max(0, a.SettleAfter.Sub(c.now))}
		}
		_, err := update(ctx, tx, own.Key, activationID, setEnded)
		return err
	})
}

// owned runs fn with one activation when own names the owner of the call.
func (s *Store) owned(ctx context.Context, own Ownership, id string, fn func(*sql.Tx, call, Activation) error) error {
	if err := own.Key.check(); err != nil {
		return err
	}
	return s.inCall(ctx, own.Key, ErrLost, func(tx *sql.Tx, c call) error {
		if !c.heldBy(own) {
			return ErrLost
		}
		a, err := find(ctx, tx, own.Key, id)
		if err != nil {
			return err
		}
		return fn(tx, c, a)
	})
}
