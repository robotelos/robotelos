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

// inUseQuery answers in one statement, from one snapshot: whether this is a read copy, whether the login works as the sweeper, and the
// names that belong to an open activation. The first two come in a row of their own when no name matches. The condition on the state
// is served by a partial index without the ended rows, so the open rows are read and not the ended ones.
const inUseQuery = `
	SELECT s.recovery, s.sweeper, p.resource_id
	  FROM (SELECT pg_catalog.pg_is_in_recovery() AS recovery,
	               pg_catalog.pg_has_role(current_user, 'robotelos_participation_sweeper', 'USAGE') AS sweeper) s
	  LEFT JOIN robotelos_participations p ON p.state NOT IN ('ended', 'written_off') AND p.resource_id = ANY ($1::text[])`

// provedSweeper refuses an answer that cannot be trusted: from a read copy, which can be behind, or from a login that does not work as
// the sweeper, for which row-level security shows no rows and no error.
func provedSweeper(op string, recovery, sweeper bool) error {
	switch {
	case recovery:
		return fmt.Errorf("%s: %w: the database is a read copy", op, ErrRefused)
	case !sweeper:
		return fmt.Errorf("%s: %w: the login does not work as the sweeper", op, ErrRefused)
	}
	return nil
}

// InUse returns which of names belong to an activation that is open, that is neither ended nor written off: on any media server and in
// any account, so that a wrong name of the media server in a configuration does not make a live assistant look unused. Without names
// it asks nothing.
//
// It never fails open. Row-level security would show another login no rows and no error, so a login that does not work as the role
// robotelos_participation_sweeper gets an error, whatever the rows say. A read copy can be behind, so it gets an error too. A superuser
// passes the check and is not bound by row-level security: it gets the true answer.
//
// The answer can only be trusted when every process that creates resources with this installation's names records them in this
// database first. The record in memory of labs and tests does not. And a database with the right tables that is the wrong one, empty,
// or reached through a wrong search_path cannot be told apart from a restore: none of its names are in use. This is an accepted limit
// (the product owner, 2026-12-21; docs/architecture/design-durable-participation.md, section 5).
func (f *Finder) InUse(ctx context.Context, names []string) (map[string]struct{}, error) {
	used := map[string]struct{}{}
	if len(names) == 0 {
		return used, nil
	}
	rows, err := f.db.QueryContext(ctx, inUseQuery, names)
	if err != nil {
		return nil, fmt.Errorf("find the names in use: %w", err)
	}
	defer func() { _ = rows.Close() }()
	answered := false
	for rows.Next() {
		var recovery, sweeper bool
		var name sql.NullString
		if err := rows.Scan(&recovery, &sweeper, &name); err != nil {
			return nil, fmt.Errorf("read a name in use: %w", err)
		}
		if err := provedSweeper("find the names in use", recovery, sweeper); err != nil {
			return nil, err
		}
		answered = true
		if name.Valid {
			used[name.String] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the names in use: %w", err)
	}
	if !answered { // the statement always returns a row, so this is a broken connection or driver
		return nil, fmt.Errorf("find the names in use: %w: no answer", ErrRefused)
	}
	return used, nil
}
