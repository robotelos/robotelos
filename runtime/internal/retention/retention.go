// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package retention closes idle conversations and deletes expired ones (ADR 0004),
// and deletes the things that are over for longer than their period (ADR 0066).
//
// It connects as robotelos_retention, the only role allowed to delete journal rows,
// and works across accounts. Each pass is idempotent and safe to run in several
// processes at once: a conversation is claimed with FOR UPDATE SKIP LOCKED and
// deleted in one transaction together with its tombstone, so a crash leaves it
// whole and the next pass retries it.
//
// This deletes rows. Destroying encryption keys, which makes the data unreadable in
// backups and replicas as well, is not built yet (ADR 0004 decision 3).
package retention

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// Config tunes the purger. Zero values select the defaults.
type Config struct {
	// BatchSize is how many conversations one pass closes or purges at most.
	// Default 100.
	BatchSize int
	// ReceiptTTL is how long a command receipt is kept: the idempotency window. A
	// retry of a command later than this is a new command. Default 30 days.
	ReceiptTTL time.Duration
	// TurnTTL is how long a finished agent turn is kept. It must be at least
	// ReceiptTTL: the turn's unique key is what stops a retried command from
	// queueing a second reply, and the receipt stops the retry before that.
	// Default 31 days.
	TurnTTL time.Duration
	// UsageRetention is how long a usage row is kept after the call (ADR 0041, owner decision of 2026-12-04). Only a row that was
	// reported to the control plane is ever deleted, however old. Default 396 days (13 months).
	UsageRetention time.Duration
	// ThingRetention is how long a thing is kept after it is over: after its end, else its start, else its making (ADR 0066). Zero
	// deletes no thing; the period is set per environment and has no default.
	ThingRetention time.Duration
	// Interval is the time between passes in Run. Default 1 minute.
	Interval time.Duration
	// LockTimeout bounds a wait for a row lock inside a pass. Default 5 s.
	LockTimeout time.Duration
}

func (c *Config) setDefaults() error {
	if c.BatchSize <= 0 {
		c.BatchSize = 100
	}
	if c.ReceiptTTL <= 0 {
		c.ReceiptTTL = 30 * 24 * time.Hour
	}
	if c.TurnTTL <= 0 {
		c.TurnTTL = c.ReceiptTTL + 24*time.Hour
	}
	if c.UsageRetention <= 0 {
		c.UsageRetention = 396 * 24 * time.Hour
	}
	if c.Interval <= 0 {
		c.Interval = time.Minute
	}
	if c.LockTimeout <= 0 {
		c.LockTimeout = 5 * time.Second
	}
	if c.TurnTTL < c.ReceiptTTL {
		return fmt.Errorf("retention: TurnTTL (%s) must not be shorter than ReceiptTTL (%s)", c.TurnTTL, c.ReceiptTTL)
	}
	return nil
}

// Result counts what one pass did.
type Result struct {
	Closed          int   // idle conversations that got a retention_until
	Purged          int   // conversations deleted
	ReceiptsDeleted int64 // expired command receipts
	TurnsDeleted    int64 // finished agent turns past their TTL
	UsageDeleted    int64 // reported usage rows past the usage retention
	ThingsDeleted   int64 // things past their period, with their links and values
}

// Purger runs the passes.
type Purger struct {
	db  *sql.DB
	cfg Config
	log *slog.Logger
}

// New returns a Purger on a pool that connects as robotelos_retention.
func New(db *sql.DB, cfg Config, log *slog.Logger) (*Purger, error) {
	if err := cfg.setDefaults(); err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	return &Purger{db: db, cfg: cfg, log: log}, nil
}

// Run does a pass every Interval until ctx ends. A failed pass is logged and the
// next one tries again.
func (p *Purger) Run(ctx context.Context) error {
	t := time.NewTicker(p.cfg.Interval)
	defer t.Stop()
	for {
		res, err := p.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			p.log.Error("retention pass failed", "error", err)
		}
		if res != (Result{}) {
			p.log.Info("retention pass", "closed", res.Closed, "purged", res.Purged,
				"receipts_deleted", res.ReceiptsDeleted, "turns_deleted", res.TurnsDeleted, "usage_deleted", res.UsageDeleted,
				"things_deleted", res.ThingsDeleted)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// RunOnce closes idle conversations, purges expired ones and sweeps receipts and
// finished turns. A failing step does not stop the others; the errors are joined.
func (p *Purger) RunOnce(ctx context.Context) (Result, error) {
	var res Result
	var errs []error
	var err error
	if res.Closed, err = p.closeIdle(ctx); err != nil {
		errs = append(errs, err)
	}
	if res.Purged, err = p.purgeExpired(ctx); err != nil {
		errs = append(errs, err)
	}
	if res.ReceiptsDeleted, err = p.sweep(ctx, "receipts", `
		DELETE FROM robotelos_command_receipts WHERE ctid IN (
			SELECT ctid FROM robotelos_command_receipts
			WHERE created_at < now() - make_interval(secs => $1) LIMIT $2)`, p.cfg.ReceiptTTL); err != nil {
		errs = append(errs, err)
	}
	if res.TurnsDeleted, err = p.sweep(ctx, "finished turns", `
		DELETE FROM robotelos_agent_turns WHERE ctid IN (
			SELECT ctid FROM robotelos_agent_turns
			WHERE status = 'DONE' AND updated_at < now() - make_interval(secs => $1) LIMIT $2)`, p.cfg.TurnTTL); err != nil {
		errs = append(errs, err)
	}
	// A usage row that was not reported yet stays, however old: the control plane has not got it.
	if res.UsageDeleted, err = p.sweep(ctx, "reported usage", `
		DELETE FROM robotelos_usage_events WHERE ctid IN (
			SELECT ctid FROM robotelos_usage_events
			WHERE reported_at IS NOT NULL AND occurred_at < now() - make_interval(secs => $1) LIMIT $2)`, p.cfg.UsageRetention); err != nil {
		errs = append(errs, err)
	}
	if p.cfg.ThingRetention > 0 {
		if res.ThingsDeleted, err = p.sweep(ctx, "things", deleteThings, p.cfg.ThingRetention); err != nil {
			errs = append(errs, err)
		}
	}
	return res, errors.Join(errs...)
}

// deleteThings deletes the things that are over for longer than $1 seconds and no longer in use, at most $2, each with its links and its
// values in the same statement (ADR 0066 decisions 1 to 3). A thing is in use while the run that made it is open, while an open run has a
// step that names its identifier (which is how a run ends it), while its goal is worked on and while an effect on it holds. The command
// knows no capability, so any input of an open run with that identifier counts: it rather keeps a thing too long.
const deleteThings = `
	WITH due AS (
		SELECT t.thing_id, t.account_id FROM robotelos_things t
		 WHERE COALESCE(t.ends_at, t.starts_at, t.created_at) < now() - make_interval(secs => $1)
		   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_runs r
		                    WHERE r.run_id = t.run_id AND r.status IN ('RUNNING', 'PAUSED'))
		   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_runs r
		                     JOIN robotelos_engine_operations o ON o.run_id = r.run_id,
		                          json_each_text(CASE json_typeof(o.input) WHEN 'object' THEN o.input ELSE '{}'::json END) i
		                    WHERE r.account_id = t.account_id AND r.status IN ('RUNNING', 'PAUSED') AND i.value = t.external_id)
		   AND NOT EXISTS (SELECT 1 FROM robotelos_goal_effects e JOIN robotelos_goals g ON g.goal_id = e.goal_id
		                    WHERE e.account_id = t.account_id AND e.thing_id = t.thing_id
		                      AND (g.status IN ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED')
		                           OR (e.undone_at IS NULL AND e.valid_until > now())))
		 ORDER BY COALESCE(t.ends_at, t.starts_at, t.created_at) LIMIT $2),
	links AS (
		DELETE FROM robotelos_thing_links l USING due d WHERE l.from_thing_id = d.thing_id OR l.to_thing_id = d.thing_id),
	kept AS (
		DELETE FROM robotelos_facts f USING due d
		 WHERE f.account_id = d.account_id AND f.scope_kind = 'resource' AND f.scope_id = d.thing_id)
	DELETE FROM robotelos_things t USING due d WHERE t.thing_id = d.thing_id`

// closeIdle gives a conversation without events for idle_days of its class a
// closed_at and a retention_until. Conversations on legal hold are left alone.
func (p *Purger) closeIdle(ctx context.Context) (int, error) {
	res, err := p.db.ExecContext(ctx, `
		UPDATE robotelos_conversations c
		SET closed_at = now(), retention_until = now() + make_interval(days => k.content_days)
		FROM robotelos_retention_classes k
		WHERE k.retention_class = c.retention_class
		  AND c.conversation_id IN (
			SELECT i.conversation_id FROM robotelos_conversations i
			JOIN robotelos_retention_classes ik ON ik.retention_class = i.retention_class
			WHERE i.closed_at IS NULL AND i.legal_hold = false
			  AND i.last_event_at < now() - make_interval(days => ik.idle_days)
			ORDER BY i.last_event_at LIMIT $1
			FOR UPDATE OF i SKIP LOCKED)`, p.cfg.BatchSize)
	if err != nil {
		return 0, fmt.Errorf("retention: close idle conversations: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// purgeExpired deletes up to BatchSize expired conversations, each in its own
// transaction.
func (p *Purger) purgeExpired(ctx context.Context) (int, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT conversation_id FROM robotelos_conversations
		WHERE retention_until <= now() AND legal_hold = false
		ORDER BY retention_until LIMIT $1`, p.cfg.BatchSize)
	if err != nil {
		return 0, fmt.Errorf("retention: find expired conversations: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("retention: scan expired conversation: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("retention: list expired conversations: %w", err)
	}
	_ = rows.Close()

	purged := 0
	var errs []error
	for _, id := range ids {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		ok, err := p.purgeOne(ctx, id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if ok {
			purged++
		}
	}
	return purged, errors.Join(errs...)
}

// purgeOne deletes one conversation and writes its tombstone in one transaction. It
// reports false when the conversation is busy (a command holds its row) or is no
// longer expired: activity clears retention_until, so the recheck under the lock
// is what keeps a conversation that just received a message.
func (p *Purger) purgeOne(ctx context.Context, id string) (bool, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("retention: begin purge of %s: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("SET LOCAL lock_timeout = '%dms'", p.cfg.LockTimeout.Milliseconds())); err != nil {
		return false, fmt.Errorf("retention: set lock timeout: %w", err)
	}

	var account, class, month string
	err = tx.QueryRowContext(ctx, `
		SELECT account_id, retention_class, partition_month::text FROM robotelos_conversations
		WHERE conversation_id = $1 AND retention_until <= now() AND legal_hold = false
		FOR UPDATE SKIP LOCKED`, id).Scan(&account, &class, &month)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("retention: lock %s: %w", id, err)
	}

	// Children first; the journal is named by class and month so one partition is read.
	steps := []struct {
		what string
		sql  string
		args []any
	}{
		// An assistant whose primary conversation this segment is (ADR 0063) moves on to the segment that follows it, read
		// before the journal goes; a segment without a successor takes the assistant with it, and the next start creates one.
		{"assistant", `UPDATE robotelos_assistant_instances SET conversation_id = s.successor
		              FROM (SELECT e.event->'content'->>'successor' AS successor FROM robotelos_conversation_events e
		                    WHERE e.conversation_id = $1 AND e.retention_class = $2 AND e.partition_month = $3::date
		                      AND e.event_type = 'robotelos.conversation' AND e.state_key = ''
		                    ORDER BY e.seq DESC LIMIT 1) s
		              WHERE robotelos_assistant_instances.conversation_id = $1 AND COALESCE(s.successor, '') <> ''`, []any{id, class, month}},
		{"assistant without a successor", `DELETE FROM robotelos_assistant_instances WHERE conversation_id = $1`, []any{id}},
		{"events", `DELETE FROM robotelos_conversation_events WHERE conversation_id = $1 AND retention_class = $2 AND partition_month = $3::date`, []any{id, class, month}},
		{"members", `DELETE FROM robotelos_conversation_members WHERE conversation_id = $1`, []any{id}},
		{"pending approvals", `DELETE FROM robotelos_pending_approvals WHERE conversation_id = $1`, []any{id}},
		{"agent turns", `DELETE FROM robotelos_agent_turns WHERE conversation_id = $1`, []any{id}},
		{"receipts", `DELETE FROM robotelos_command_receipts WHERE conversation_id = $1`, []any{id}},
		{"home index", `DELETE FROM robotelos_conversation_homes WHERE conversation_id = $1`, []any{id}},
		{"conversation", `DELETE FROM robotelos_conversations WHERE conversation_id = $1`, []any{id}},
		{"tombstone", `INSERT INTO robotelos_purged_conversations (conversation_id, account_id, retention_class, reason)
		              VALUES ($1, $2, $3, 'retention_expired') ON CONFLICT (conversation_id) DO NOTHING`, []any{id, account, class}},
	}
	for _, s := range steps {
		if _, err := tx.ExecContext(ctx, s.sql, s.args...); err != nil {
			return false, fmt.Errorf("retention: purge %s of %s: %w", s.what, id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("retention: commit purge of %s: %w", id, err)
	}
	return true, nil
}

// sweep deletes rows older than ttl in batches, with a cap on batches per pass so
// that one pass stays short. It returns how many rows it deleted.
func (p *Purger) sweep(ctx context.Context, what, query string, ttl time.Duration) (int64, error) {
	var total int64
	for range 20 {
		n, err := p.sweepBatch(ctx, query, ttl)
		if err != nil {
			return total, fmt.Errorf("retention: sweep %s: %w", what, err)
		}
		total += n
		if n < int64(p.cfg.BatchSize) {
			break
		}
	}
	return total, nil
}

// sweepBatch runs one batch in its own transaction with a bounded lock wait. A row another
// session holds makes the batch fail with a classified lock timeout (pglock.ErrLockTimeout)
// within the bound; the sweep does not wait for it and the next pass retries.
func (p *Purger) sweepBatch(ctx context.Context, query string, ttl time.Duration) (int64, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := pglock.SetLockTimeoutSQL(ctx, tx, p.cfg.LockTimeout); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, query, ttl.Seconds(), p.cfg.BatchSize)
	if err != nil {
		return 0, pglock.Classify(err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
