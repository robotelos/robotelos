// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// The inbox of observations (ADR 0052 decision 3, robotelos/robotelos#834). The gateway verifies who sent an event and puts it in
// the inbox with the account its secret belongs to; the engine takes it from there and records it (Observe). The gateway wakes no
// run: the engine stays the only authority of progression. The delivery id of the source keys the row, so a replayed delivery is
// stored once.

// InboxRetention is how long a delivery is kept after it arrived. It is far longer than the age of a timestamp the ingress accepts,
// so a replay is either a duplicate of a kept row or refused for its age.
const InboxRetention = 24 * time.Hour

// inboxBatch bounds the deliveries one pass takes.
const inboxBatch = 32

// Delivery is one verified event, as the ingress puts it in the inbox.
type Delivery struct {
	Observation
	// ID is the delivery id of the source: unique per source and account.
	ID string
}

// Receive puts a verified delivery in the inbox, on the gateway's database role. It reports false for a delivery id that is there
// already: a replay, which is not stored again.
func Receive(ctx context.Context, db *sql.DB, d Delivery) (bool, error) {
	value, err := checkObservation(d.Observation)
	if err != nil {
		return false, err
	}
	if d.Source == "" || len(d.Source) > 100 || d.ID == "" || len(d.ID) > 200 || strings.ContainsRune(d.Source+d.ID, 0) {
		return false, fmt.Errorf("%w: a delivery needs a source of 1 to 100 characters and an id of 1 to 200", ErrBadObservation)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("engine: begin the delivery: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, d.AccountID); err != nil {
		return false, fmt.Errorf("engine: bind the delivery to its account: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_observation_inbox (account_id, source, delivery_id, key, version, value)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`, d.AccountID, d.Source, d.ID, d.Key, d.Version, string(value))
	if err != nil {
		return false, fmt.Errorf("engine: store the delivery: %w", pglock.Classify(err))
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("engine: commit the delivery: %w", err)
	}
	return n == 1, nil
}

// TakeObservations records the waiting deliveries of the inbox, oldest first, and forgets those past InboxRetention. It reports
// whether it took any. Engines take disjoint deliveries (SKIP LOCKED), and a delivery is taken in the transaction that records it.
func (e *Engine) TakeObservations(ctx context.Context) (bool, error) {
	tx, err := e.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("engine: begin the inbox pass: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `
		SELECT account_id, source, delivery_id, key, version, value FROM robotelos_observation_inbox
		 WHERE taken_at IS NULL ORDER BY received_at LIMIT $1 FOR UPDATE SKIP LOCKED`, inboxBatch)
	if err != nil {
		return false, fmt.Errorf("engine: read the inbox: %w", pglock.Classify(err))
	}
	var batch []Delivery
	for rows.Next() {
		var d Delivery
		var value string
		if err := rows.Scan(&d.AccountID, &d.Source, &d.ID, &d.Key, &d.Version, &value); err != nil {
			_ = rows.Close()
			return false, fmt.Errorf("engine: read a delivery: %w", err)
		}
		d.Value = json.RawMessage(value)
		batch = append(batch, d)
	}
	if err := rows.Close(); err != nil {
		return false, fmt.Errorf("engine: read the inbox: %w", err)
	}
	for _, d := range batch {
		if _, err := observeTx(ctx, tx, d.Observation, d.Value); err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE robotelos_observation_inbox SET taken_at = now() WHERE account_id = $1 AND source = $2 AND delivery_id = $3`,
			d.AccountID, d.Source, d.ID); err != nil {
			return false, fmt.Errorf("engine: take the delivery %s: %w", d.ID, pglock.Classify(err))
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM robotelos_observation_inbox WHERE ctid IN (
		SELECT ctid FROM robotelos_observation_inbox WHERE taken_at IS NOT NULL AND received_at < now() - make_interval(secs => $1)
		 LIMIT 500 FOR UPDATE SKIP LOCKED)`, InboxRetention.Seconds()); err != nil {
		return false, fmt.Errorf("engine: forget old deliveries: %w", pglock.Classify(err))
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("engine: commit the inbox pass: %w", err)
	}
	return len(batch) > 0, nil
}
