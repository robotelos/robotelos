// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Ownership is what a claim or a renewal gives to the owner of a call.
type Ownership struct {
	Key   Key
	Owner string
	// Epoch counts the owners of the call. StoreEpoch is the store epoch of the row of the call.
	Epoch      int64
	StoreEpoch string
	// CleanupOnly: the call is from before a restore of the database. Its owner removes what is left and starts nothing.
	CleanupOnly bool
	// ValidUntil is on the local clock: the lease, counted from before the request, less the margin.
	ValidUntil time.Time
}

// Expired reports whether ValidUntil has passed on the steady clock or on the wall clock. A suspended machine can stop the steady one.
func (o Ownership) Expired(now time.Time) bool {
	return expired(o.ValidUntil, now)
}

// expired reports whether end has passed on one of the two clocks.
func expired(end, now time.Time) bool {
	return !now.Before(end) || !now.Round(0).Before(end.Round(0))
}

// AudioAllowed reports whether the owner's lease allows audio. The package comment says what audio needs besides it.
func (o Ownership) AudioAllowed(now time.Time) bool {
	return !o.CleanupOnly && !o.Expired(now)
}

// CheckOwner refuses a name that [Store.Claim] refuses.
func CheckOwner(owner string) error { return checkText("the owner", owner, 128) }

// Claim makes owner, a name that is new at each start of a process, the owner of the call, and creates the call when it does not
// exist. It is an ErrOwned while the lease of another owner runs. A repeated claim renews the lease and keeps the epoch.
//
// Every other claim gives a new epoch and closes what is open: only the owner that reserved an activation can bring the assistant in.
// Claim returns the activations of this generation of the call that have not ended. One of another generation shows as ErrBusy in
// [Store.Reserve].
//
// A call of another store epoch gets the current one, and a new epoch, as soon as all its activations have ended. Until then the
// ownership is for cleanup only.
func (s *Store) Claim(ctx context.Context, key Key, owner string) (Ownership, []Activation, error) {
	if err := key.check(); err != nil {
		return Ownership{}, nil, err
	}
	if err := CheckOwner(owner); err != nil {
		return Ownership{}, nil, err
	}
	var own Ownership
	var open []Activation
	err := s.inCall(ctx, key, nil, func(tx *sql.Tx, c call) error {
		if c.owner != owner && c.running {
			return ErrOwned
		}
		var err error
		if open, err = notEnded(ctx, tx, key); err != nil {
			return err
		}
		own = Ownership{Key: key, Owner: owner, Epoch: c.epoch, StoreEpoch: c.storeEpoch}
		if len(open) == 0 {
			own.StoreEpoch = c.currentStore
		}
		takesOver := c.owner != owner || !c.running || own.StoreEpoch != c.storeEpoch
		if takesOver {
			own.Epoch++
		}
		if err := s.keep(ctx, tx, &own, c); err != nil {
			return err
		}
		if !takesOver || len(open) == 0 {
			return nil
		}
		// The command of the old owner is forgotten. What it may still cause stays in observed and settle_after.
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_participations SET `+setClosing+`
			 WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND state IN ('reserved', 'active', 'closing')`,
			key.Account, key.Call, key.Generation); err != nil {
			return writeError("close the activations", err)
		}
		open, err = notEnded(ctx, tx, key)
		return err
	})
	return s.inTime(own, open, err)
}

// Renew gives the owner a new lease while the old one runs, and returns the activations that have not ended, so that the owner sees a
// wish for absence. Otherwise it is an ErrLost: an ended lease is never renewed, the owner has to claim again. Renew does not touch the
// permission of an activation. When the store epoch of the database has changed, the ownership is for cleanup only.
func (s *Store) Renew(ctx context.Context, own Ownership) (Ownership, []Activation, error) {
	if err := own.Key.check(); err != nil {
		return Ownership{}, nil, err
	}
	var open []Activation
	err := s.inCall(ctx, own.Key, ErrLost, func(tx *sql.Tx, c call) error {
		if !c.heldBy(own) || !c.running {
			return ErrLost
		}
		if err := s.keep(ctx, tx, &own, c); err != nil {
			return err
		}
		var err error
		open, err = notEnded(ctx, tx, own.Key)
		return err
	})
	return s.inTime(own, open, err)
}

// keep writes own with a new lease into the row of the call.
func (s *Store) keep(ctx context.Context, tx *sql.Tx, own *Ownership, c call) error {
	own.CleanupOnly = own.StoreEpoch != c.currentStore
	own.ValidUntil = c.start.Add(s.timing.Lease - s.timing.Margin)
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_participation_calls SET owner = $4, epoch = $5, store_epoch = $6::uuid,
		       lease_until = clock_timestamp() + $7 * interval '1 microsecond', updated_at = clock_timestamp()
		 WHERE account_id = $1 AND call_id = $2 AND generation = $3`,
		own.Key.Account, own.Key.Call, own.Key.Generation, own.Owner, own.Epoch, own.StoreEpoch, s.timing.Lease.Microseconds()); err != nil {
		return writeError("write the owner", err)
	}
	return nil
}

// inTime returns an answer only when the owner can still rely on it.
func (s *Store) inTime(own Ownership, open []Activation, err error) (Ownership, []Activation, error) {
	if err == nil && own.Expired(s.now()) {
		err = fmt.Errorf("%w: the answer came after the lease", ErrLost)
	}
	if err != nil {
		return Ownership{}, nil, err
	}
	return own, open, nil
}

// Release gives the call back: no owner and no lease, and the epoch stays. It is an ErrBusy while an activation is reserved, active or
// closing. A repeated release changes nothing. It needs no running lease.
func (s *Store) Release(ctx context.Context, own Ownership) error {
	if err := own.Key.check(); err != nil {
		return err
	}
	return s.inCall(ctx, own.Key, ErrLost, func(tx *sql.Tx, c call) error {
		released := own
		released.Owner = ""
		if c.heldBy(released) {
			return nil
		}
		if !c.heldBy(own) {
			return ErrLost
		}
		open, err := notEnded(ctx, tx, own.Key)
		if err != nil {
			return err
		}
		for _, a := range open {
			if a.State != StateWrittenOff {
				return ErrBusy
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_participation_calls SET owner = '', lease_until = NULL, updated_at = clock_timestamp()
			 WHERE account_id = $1 AND call_id = $2 AND generation = $3`, own.Key.Account, own.Key.Call, own.Key.Generation); err != nil {
			return writeError("release the call", err)
		}
		return nil
	})
}
