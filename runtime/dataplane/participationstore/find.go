// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"fmt"
)

// MostStranded is the most calls that one [Finder.Stranded] returns.
const MostStranded = 1000

// Finder finds the calls that a stopped owner left behind, in all accounts. It only reads. It is safe for concurrent use.
type Finder struct{ db *sql.DB }

// NewFinder returns a finder on db, whose login works as the role robotelos_participation_sweeper.
func NewFinder(db *sql.DB) (*Finder, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: no database", ErrInvalid)
	}
	return &Finder{db: db}, nil
}

// CheckProvider refuses a name of a media server that [Finder.Stranded] refuses.
func CheckProvider(provider string) error { return checkText("the provider", provider, 64) }

// Stranded returns at most limit calls with an open activation on this media server whose resource starts with prefix, whose owner is
// gone or has a lease that has ended, and whose next check is due. The oldest check comes first, and a call that was never checked
// before it. prefix names one installation: the resources of another one are not for the caller.
//
// The answer is old when it arrives. Only a [Store.Claim] decides who cleans up.
func (f *Finder) Stranded(ctx context.Context, provider, prefix string, limit int) ([]Key, error) {
	if err := CheckProvider(provider); err != nil {
		return nil, err
	}
	if err := checkText("the prefix", prefix, 255); err != nil {
		return nil, err
	}
	if limit < 1 || limit > MostStranded {
		return nil, fmt.Errorf("%w: the limit is 1 to %d", ErrInvalid, MostStranded)
	}
	// starts_with and not LIKE, which reads some characters of a prefix as a pattern.
	rows, err := f.db.QueryContext(ctx, `
		SELECT p.account_id, p.call_id, p.generation
		  FROM robotelos_participations p
		  JOIN robotelos_participation_calls c USING (account_id, call_id, generation)
		 WHERE p.state IN ('reserved', 'active', 'closing') AND p.provider = $1 AND starts_with(p.resource_id, $2)
		   AND (c.owner = '' OR c.lease_until <= clock_timestamp())
		   AND (p.next_check IS NULL OR p.next_check <= clock_timestamp())
		 ORDER BY p.next_check NULLS FIRST, p.created_at, p.account_id, p.call_id, p.generation
		 LIMIT $3`, provider, prefix, limit)
	if err != nil {
		return nil, fmt.Errorf("find the stranded calls: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var keys []Key
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.Account, &k.Call, &k.Generation); err != nil {
			return nil, fmt.Errorf("read a stranded call: %w", err)
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the stranded calls: %w", err)
	}
	return keys, nil
}
