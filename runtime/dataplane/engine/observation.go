// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// An observation is what the world said about a key (a booking, a stock level, a permit): a version, a value kept as a record and
// the source that reported it. It wakes the runs whose watch names the key, and decides nothing: the run calls its capability, and
// the reading decides (observe.go). That keeps a forged or replayed event from steering a run, and lets an event and a poll about one
// fact agree, because both end in the same reading.

// ErrBadObservation is an observation or a delivery that breaks the rules: the sender's mistake, not the system's.
var ErrBadObservation = errors.New("engine: a bad observation")

// MaxObservationValue bounds the record kept with an observation.
const MaxObservationValue = 4 << 10

// Observation is one event about a key of one account. The ingress that verified who sent it sets AccountID.
type Observation struct {
	AccountID string
	Key       string
	// Version is the order of the source: an event whose version is not above the one stored changes nothing.
	Version int64
	Value   json.RawMessage
	Source  string
}

// Observed is what an observation did.
type Observed struct {
	// Applied is false for a duplicate, an older version, and an event about a key that no running run watches, no kept effect of an
	// achieved goal names before its time and no active event-triggered standing goal names: that one is not kept.
	Applied bool
	// Woken is the number of runs that were woken.
	Woken int
	// Followed is the number of successor runs started for achieved goals whose effect the observation shows undone (effects.go).
	Followed int
	// Started is the number of runs that event-triggered standing goals made for the observation (standingevent.go).
	Started int
}

// Observe records the observation if its version is newer and wakes the runs of the account that watch its key. It is safe to call
// from any number of gateways and engines, and to repeat.
func Observe(ctx context.Context, db *sql.DB, o Observation) (Observed, error) {
	value, err := checkObservation(o)
	if err != nil {
		return Observed{}, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Observed{}, fmt.Errorf("engine: begin observation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	out, err := observeTx(ctx, tx, o, value)
	if err != nil {
		return Observed{}, err
	}
	if err := tx.Commit(); err != nil {
		return Observed{}, fmt.Errorf("engine: commit observation: %w", err)
	}
	return out, nil
}

// checkObservation checks an observation and returns its value, {} when it has none.
func checkObservation(o Observation) (json.RawMessage, error) {
	if o.AccountID == "" || o.Key == "" || len(o.Key) > 200 || o.Version < 0 || len(o.Value) > MaxObservationValue || strings.ContainsRune(o.Key, 0) {
		return nil, fmt.Errorf("%w: it needs an account, a key of 1 to 200 characters, a version and a value of at most 4 KiB", ErrBadObservation)
	}
	value := o.Value
	if len(value) == 0 {
		value = json.RawMessage(`{}`)
	}
	if !json.Valid(value) {
		return nil, fmt.Errorf("%w: its value is not JSON", ErrBadObservation)
	}
	return value, nil
}

// observeTx records the observation and wakes the runs that watch its key, in the caller's transaction.
func observeTx(ctx context.Context, tx *sql.Tx, o Observation, value json.RawMessage) (Observed, error) {
	var version int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO robotelos_observations AS t (account_id, key, version, value, source, observed_at)
		SELECT $1, $2, $3, $4, $5, clock_timestamp()
		 WHERE EXISTS (SELECT 1 FROM robotelos_engine_runs WHERE account_id = $1 AND status = 'RUNNING' AND watch_keys @> ARRAY[$2]::text[])
		    OR EXISTS (SELECT 1 FROM robotelos_goal_effects WHERE account_id = $1 AND key = $2 AND undone_at IS NULL AND valid_until > now())
		    OR EXISTS (SELECT 1 FROM robotelos_standing_goals WHERE account_id = $1 AND status = 'ACTIVE' AND trigger_keys @> ARRAY[$2]::text[] AND until_at > now())
		ON CONFLICT (account_id, key) DO UPDATE SET version = EXCLUDED.version, value = EXCLUDED.value, source = EXCLUDED.source, observed_at = EXCLUDED.observed_at
		 WHERE t.version < EXCLUDED.version
		RETURNING version`, o.AccountID, o.Key, o.Version, string(value), o.Source).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) { // a duplicate or an older event
		return Observed{}, nil
	}
	if err != nil {
		return Observed{}, fmt.Errorf("engine: record observation: %w", pglock.Classify(err))
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_runs SET fact_seq = fact_seq + 1, wake_at = now(), updated_at = now()
		 WHERE account_id = $1 AND status = 'RUNNING' AND watch_keys @> ARRAY[$2]::text[]`, o.AccountID, o.Key)
	if err != nil {
		return Observed{}, fmt.Errorf("engine: wake the runs that watch %s: %w", o.Key, pglock.Classify(err))
	}
	n, _ := res.RowsAffected()
	followed, err := undoEffects(ctx, tx, o, value)
	if err != nil {
		return Observed{}, err
	}
	started, err := fireStanding(ctx, tx, o)
	if err != nil {
		return Observed{}, err
	}
	return Observed{Applied: true, Woken: int(n), Followed: followed, Started: started}, nil
}

// loadObserved reads when an event last came for each key that a watch of the plan names.
func (e *Engine) loadObserved(ctx context.Context, st *runState) error {
	var keys []string
	for _, s := range st.Plan.Steps {
		if s.Watch != nil {
			keys = append(keys, s.Watch.Keys...)
		}
	}
	for _, p := range st.Unanswered {
		keys = append(keys, p.watch.Keys...)
	}
	st.Observed = map[string]time.Time{}
	if len(keys) == 0 {
		return nil
	}
	kj, _ := json.Marshal(keys)
	rows, err := e.cfg.DB.QueryContext(ctx, `SELECT key, observed_at FROM robotelos_observations WHERE account_id = $1 AND key IN (SELECT jsonb_array_elements_text($2::jsonb))`, st.Account, string(kj))
	if err != nil {
		return fmt.Errorf("engine: read the observations of %s: %w", st.ID, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k string
		var at time.Time
		if err := rows.Scan(&k, &at); err != nil {
			return err
		}
		st.Observed[k] = at
	}
	return rows.Err()
}

// eventAfter is the time of the latest event about a key of the watch that came after t.
func eventAfter(st *runState, w *taskplannerWatch, t time.Time) (time.Time, bool) {
	var latest time.Time
	for _, k := range w.Keys {
		if at, ok := st.Observed[k]; ok && at.After(t) && at.After(latest) {
			latest = at
		}
	}
	return latest, !latest.IsZero()
}
