// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"fmt"
	"time"
)

// Open counts the activations that have not ended, in all accounts and on every media server.
type Open struct {
	Reserved, Active, Closing, WrittenOff int64
	// OldestClosing is how long the oldest closing activation has been closing, on the clock of the database. It is zero when none is.
	OldestClosing time.Duration
}

// openQuery answers in one statement, from one snapshot, as one row: whether this is a read copy, whether the login works as the
// sweeper, the count of each state and the age of the oldest closing activation. It is one aggregate without a join, so it always
// returns one row, also for an empty table or a login that sees nothing. The condition on the state is served by a partial index
// without the ended rows. An activation counts from closing_at, and from created_at when the row has no time (it was closing before
// the column existed): too old rather than too young.
const openQuery = `
	SELECT pg_catalog.pg_is_in_recovery(),
	       pg_catalog.pg_has_role(current_user, 'robotelos_participation_sweeper', 'USAGE'),
	       count(*) FILTER (WHERE state = 'reserved'),
	       count(*) FILTER (WHERE state = 'active'),
	       count(*) FILTER (WHERE state = 'closing'),
	       count(*) FILTER (WHERE state = 'written_off'),
	       COALESCE(extract(epoch FROM clock_timestamp() - min(COALESCE(closing_at, created_at)) FILTER (WHERE state = 'closing'))::float8, 0)
	  FROM robotelos_participations
	 WHERE state <> 'ended'`

// Open counts the open activations by state and tells how long the oldest closing one has been closing: the answer to "how many
// assistants cannot be proven gone, and since when?". It counts all accounts and every media server, as [Finder.InUse] does.
//
// It never fails open. Row-level security would show another login no rows and no error, and zeros look like "all is well", so a login
// that does not work as the role robotelos_participation_sweeper gets an [ErrRefused], whatever the rows say. A read copy can be
// behind, so it gets one too.
//
// The age is that of the state closing only. A reserved or active activation of a process that died is counted as reserved or
// active until a sweep claims it and closes it.
func (f *Finder) Open(ctx context.Context) (Open, error) {
	var (
		recovery, sweeper bool
		o                 Open
		oldest            float64
	)
	if err := f.db.QueryRowContext(ctx, openQuery).Scan(&recovery, &sweeper, &o.Reserved, &o.Active, &o.Closing, &o.WrittenOff, &oldest); err != nil {
		return Open{}, fmt.Errorf("count the open activations: %w", err)
	}
	if err := provedSweeper("count the open activations", recovery, sweeper); err != nil {
		return Open{}, err
	}
	if o.Closing > 0 && oldest > 0 {
		o.OldestClosing = time.Duration(oldest * float64(time.Second))
	}
	return o, nil
}
