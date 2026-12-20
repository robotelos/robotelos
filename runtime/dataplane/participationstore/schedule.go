// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// StartCheck counts a try to clean the call up. The caller asks for it after its claim and before it asks the media server for anything:
// an activation that has ended is not counted any more. It sets the next check to the pause that belongs to this try, so a process that
// dies in the middle does not make the call come back at once. The pause is first after the first try, doubles with each one, and is
// never longer than most.
//
// The owner needs its epoch and no running lease. A call with nothing open stays as it is, and that is no error.
func (s *Store) StartCheck(ctx context.Context, own Ownership, first, most time.Duration) error {
	return s.setNextCheck(ctx, own, first, most, 1)
}

// Postpone sets the next check again when the try that [Store.StartCheck] counted has failed: the same pause, from now on. It does not
// count. Everything else is as for StartCheck.
func (s *Store) Postpone(ctx context.Context, own Ownership, first, most time.Duration) error {
	return s.setNextCheck(ctx, own, first, most, 0)
}

func (s *Store) setNextCheck(ctx context.Context, own Ownership, first, most time.Duration, tries int) error {
	if err := own.Key.check(); err != nil {
		return err
	}
	if first < time.Microsecond || most < first || most > maxAhead {
		return fmt.Errorf("%w: the first pause is at least 1µs and not longer than the longest, which is at most %v", ErrInvalid, maxAhead)
	}
	return s.inCall(ctx, own.Key, ErrLost, func(tx *sql.Tx, c call) error {
		if !c.heldBy(own) {
			return ErrLost
		}
		// The exponent is bounded before the power and the count before the column, so no number of checks is an overflow.
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_participations SET checks = least(checks::bigint + $4, 2147483647), updated_at = clock_timestamp(),
			       next_check = clock_timestamp() + interval '1 microsecond' *
			                    least($6::float8, $5::float8 * power(2::float8, least(greatest(checks::bigint + $4 - 1, 0), 30)))
			 WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND state IN ('reserved', 'active', 'closing')`,
			own.Key.Account, own.Key.Call, own.Key.Generation, tries, first.Microseconds(), most.Microseconds()); err != nil {
			return writeError("set the next check", err)
		}
		return nil
	})
}
