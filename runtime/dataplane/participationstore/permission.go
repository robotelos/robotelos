// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// RenewPermission lets an activation hear and speak for this time from now on. The caller asks the authority first; the store cannot
// know whether the assistant may still be there. It never touches the lease of the owner.
//
// Only a permission that still runs grows, while the lease of the owner runs and the activation is reserved or active and wanted.
// Everything else is an [ErrRefused], also an ended lease, or an [ErrLost] or [ErrOldStore] as in the other operations. All three are
// final for the activation. A longer permission that is stored already stays.
//
// validUntil is the end on the local clock, counted from before the request, less the margin. It can be earlier than the one of an
// older answer, and then the older one still holds.
func (s *Store) RenewPermission(
	ctx context.Context, own Ownership, activationID string, permission time.Duration,
) (validUntil time.Time, err error) {
	if err := s.timing.checkPermission(permission); err != nil {
		return time.Time{}, err
	}
	err = s.owned(ctx, own, activationID, func(tx *sql.Tx, c call, a Activation) error {
		// The tables compare both epochs only when the end grows, and a shorter permission does not grow.
		if c.storeEpoch != c.currentStore {
			return ErrOldStore
		}
		if a.OwnerEpoch != own.Epoch {
			return fmt.Errorf("%w: another owner epoch reserved the activation", ErrRefused)
		}
		// The times are compared in the statement that writes. The tables check neither the lease nor the old end here.
		var renewed bool
		err := tx.QueryRowContext(ctx, `
			UPDATE robotelos_participations p SET updated_at = clock_timestamp(),
			       permission_until = GREATEST(p.permission_until, clock_timestamp() + $5 * interval '1 microsecond')
			  FROM robotelos_participation_calls c
			 WHERE p.account_id = $1 AND p.call_id = $2 AND p.generation = $3 AND p.activation_id = $4
			   AND p.permission_until > clock_timestamp() AND p.wanted = 'present' AND p.state IN ('reserved', 'active')
			   AND c.account_id = p.account_id AND c.call_id = p.call_id AND c.generation = p.generation
			   AND c.lease_until > clock_timestamp()
			RETURNING true`,
			own.Key.Account, own.Key.Call, own.Key.Generation, activationID, permission.Microseconds()).Scan(&renewed)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: the permission is not renewed, because it, the lease or the activation has ended", ErrRefused)
		}
		if err != nil {
			return writeError("renew the permission", err)
		}
		validUntil = s.permitted(c, permission)
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return validUntil, nil
}

// permitted is when the owner stops to rely on a permission that this attempt stored.
func (s *Store) permitted(c call, permission time.Duration) time.Time {
	return c.start.Add(permission - s.timing.Margin)
}

// checkPermission refuses a permission that the tables refuse, and one of which the margin leaves nothing.
func (t Timing) checkPermission(permission time.Duration) error {
	if permission <= t.Margin || permission > maxAhead {
		return fmt.Errorf("%w: the permission is longer than the margin and at most %v", ErrInvalid, maxAhead)
	}
	return nil
}
