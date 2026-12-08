// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package reconcile is the control plane's level-based worker. It does two jobs, both safe to
// repeat and to run in several replicas:
//
//   - Dispatch turns the committed outbox into per-fleet desired-state revisions. A queue
//     entry is a hint: it says something changed, and the fleet reads the current state.
//   - Settle compares each unfinished deployment with what the fleets observed and moves it
//     to completed or failed, and a promotion with it. Approval and delivery are not success.
//   - Progress takes the next step of a canary whose pause has run, along the steps that were
//     applied (and, in a gated environment, approved). It is the only job that changes desired
//     state, and it changes nothing a person did not declare.
//
// It connects as robotelos_control, which works across accounts but may only write what these
// jobs write.
package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
)

// Worker runs the reconciliation jobs.
type Worker struct {
	pool  *pgxpool.Pool
	batch int
	// pruneBatch is how many rows one delete statement of a prune removes.
	pruneBatch int
	logger     *slog.Logger
	now        func() time.Time
	// deadline, when set, replaces the progress deadline of every environment (tests); otherwise each environment's own is used.
	deadline *time.Duration
	// hook, when set, runs before an event is handled: fault injection for tests.
	hook func(ctx context.Context, id int64, eventType string) error
	// settleHook, when set, runs before a revision is settled: fault injection for tests.
	settleHook func(ctx context.Context, revisionID string) error
}

// WithSettleHook runs fn before each unfinished revision is settled; an error fails that revision only. It is a seam
// for fault-injection tests.
func WithSettleHook(fn func(ctx context.Context, revisionID string) error) Option {
	return func(w *Worker) { w.settleHook = fn }
}

// FleetEventRetention is how long what a fleet reported is kept as events. The audit trail, which is about decisions,
// is kept longer and is not pruned here.
const FleetEventRetention = 90 * 24 * time.Hour

// PruneFleetEvents deletes the fleet events older than olderThan, in batches (see deleteInBatches).
func (w *Worker) PruneFleetEvents(ctx context.Context, olderThan time.Duration) (int64, error) {
	n, err := w.deleteInBatches(ctx, "fleet_events", `created_at < now() - make_interval(secs => $1)`, olderThan.Seconds())
	if err != nil {
		return n, fmt.Errorf("prune the fleet events: %w", err)
	}
	return n, nil
}

// DefaultPruneBatch is how many rows one delete statement of a prune removes.
const DefaultPruneBatch = 1000

// WithPruneBatch sets how many rows one delete statement of a prune removes (default DefaultPruneBatch).
func WithPruneBatch(n int) Option { return func(w *Worker) { w.pruneBatch = n } }

// deleteInBatches deletes the rows of table that match where, DefaultPruneBatch (or WithPruneBatch) rows per statement,
// each statement in a transaction of its own, until a statement deletes fewer than a full batch. Where is a condition
// over the table's own columns with the placeholders $1 to $n for args; table and where are constants of this package,
// never input. After an outage or a backlog a single DELETE over everything old would hold one long transaction, write
// the whole of it to the WAL at once and leave the bloat for one vacuum; a batch bounds each of these. The batch is chosen
// without a row lock, because the role that prunes has DELETE on these tables and not UPDATE, which FOR UPDATE needs; the
// DELETE locks the rows it removes, and a concurrent pass only makes a batch short. It returns the rows deleted so far with an error, so a
// pass that fails halfway still reports its progress.
func (w *Worker) deleteInBatches(ctx context.Context, table, where string, args ...any) (int64, error) {
	size := w.pruneBatch
	if size < 1 {
		size = DefaultPruneBatch
	}
	stmt := fmt.Sprintf(`DELETE FROM %[1]s WHERE id IN (SELECT id FROM %[1]s WHERE %[2]s ORDER BY id LIMIT $%[3]d)`,
		table, where, len(args)+1)
	params := make([]any, 0, len(args)+1)
	params = append(params, args...)
	params = append(params, int64(size))
	var total int64
	for {
		tag, err := w.pool.Exec(ctx, stmt, params...)
		if err != nil {
			return total, fmt.Errorf("delete a batch from %s: %w", table, err)
		}
		n := tag.RowsAffected()
		total += n
		if n < int64(size) {
			return total, nil
		}
	}
}

// RevisionHistoryLimit is how many revisions of a rollout are kept; older finished ones are deleted.
const RevisionHistoryLimit = 100

// PruneRevisions keeps the newest keep revisions of every rollout (agent and environment) and deletes the older ones
// that are finished and that no promotion refers to. A revision that is still applying is never deleted.
func (w *Worker) PruneRevisions(ctx context.Context, keep int) (int64, error) {
	if keep < 1 {
		return 0, errors.New("keep at least one revision")
	}
	tag, err := w.pool.Exec(ctx, `DELETE FROM agent_rollout_revisions d USING (
			SELECT id, row_number() OVER (PARTITION BY account_id, agent_id, environment_id ORDER BY generation DESC) AS n
			FROM agent_rollout_revisions) ranked
		WHERE ranked.id = d.id AND ranked.n > $1 AND d.status <> 'applying'
		  AND NOT EXISTS (SELECT 1 FROM promotion_requests p WHERE p.deployment_id = d.id)`, keep)
	if err != nil {
		return 0, fmt.Errorf("prune the revision history: %w", err)
	}
	return tag.RowsAffected(), nil
}

// OutboxRetention is how long a handled outbox event is kept before Run deletes it.
const OutboxRetention = 7 * 24 * time.Hour

// MaxEventAttempts is how many times an outbox event is tried before it is parked.
const MaxEventAttempts = 10

// WithProgressDeadline sets how long a deployment may stay Degraded before it fails, for every environment, in place of
// the progress deadline each environment carries (set with its promotion policy, five minutes to begin with). Before
// the deadline a Degraded report is a condition, not an outcome: a probe that flakes once must not fail a production
// promotion for good. 0 fails at once.
func WithProgressDeadline(d time.Duration) Option { return func(w *Worker) { w.deadline = &d } }

// WithEventHook runs fn before each outbox event is handled; an error fails that event only. It is a
// seam for fault-injection tests.
func WithEventHook(fn func(ctx context.Context, id int64, eventType string) error) Option {
	return func(w *Worker) { w.hook = fn }
}

// Option configures New.
type Option func(*Worker)

// WithBatchSize sets how many outbox events one Dispatch handles (default 100).
func WithBatchSize(n int) Option { return func(w *Worker) { w.batch = n } }

// WithLogger sets the logger.
func WithLogger(l *slog.Logger) Option { return func(w *Worker) { w.logger = l } }

// WithClock sets the clock Progress compares step pauses with (default time.Now).
func WithClock(now func() time.Time) Option { return func(w *Worker) { w.now = now } }

// New constructs the worker over the robotelos_control role.
func New(pool *pgxpool.Pool, opts ...Option) (*Worker, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	w := &Worker{pool: pool, batch: 100, logger: slog.Default(), now: time.Now}
	for _, o := range opts {
		o(w)
	}
	return w, nil
}

// FleetClass is the class of fleet that serves an environment: production is served by prod
// fleets, development and staging by nonprod fleets (ADR-0060 of the predecessor).
func FleetClass(environment string) string { return deploy.FleetClass(environment) }

// DispatchResult reports one Dispatch pass.
type DispatchResult struct {
	Events         int
	Failed         int
	FleetsAdvanced int
}

type outboxEvent struct {
	id        int64
	accountID *string
	eventType string
	payload   map[string]any
}

// Dispatch handles one batch of the outbox: for every event that changes what a fleet must
// serve, it advances the desired-state revision of the fleets concerned, and it marks the
// batch handled, in one transaction. A crash before the commit leaves the events pending, so
// they are handled again; advancing a revision twice is harmless because a fleet reads the
// current state, not the event.
func (w *Worker) Dispatch(ctx context.Context) (DispatchResult, error) {
	var res DispatchResult
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("begin dispatch: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `SELECT id, account_id::text, event_type, payload FROM outbox_events
		WHERE processed_at IS NULL AND next_attempt_at <= now() ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, w.batch)
	if err != nil {
		return res, fmt.Errorf("claim outbox events: %w", err)
	}
	var events []outboxEvent
	for rows.Next() {
		var e outboxEvent
		var payload []byte
		if err := rows.Scan(&e.id, &e.accountID, &e.eventType, &payload); err != nil {
			rows.Close()
			return res, err
		}
		_ = json.Unmarshal(payload, &e.payload)
		events = append(events, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	if len(events) == 0 {
		return res, nil
	}

	// Each event is handled in a savepoint of its own: one that cannot be handled is backed off and,
	// after MaxEventAttempts, parked, and never blocks the others or the batch.
	fleets := map[string]bool{}
	var handled []int64
	for _, e := range events {
		ids, err := w.handleEvent(ctx, tx, e)
		if err != nil {
			w.logger.WarnContext(ctx, "an outbox event could not be handled", "event", e.id, "type", e.eventType, "error", err)
			if ferr := failEvent(ctx, tx, e.id, err); ferr != nil {
				return res, ferr
			}
			res.Failed++
			continue
		}
		handled = append(handled, e.id)
		for _, id := range ids {
			fleets[id] = true
		}
	}
	for id := range fleets {
		if _, err := tx.Exec(ctx, `INSERT INTO fleet_revisions (fleet_id, revision) VALUES ($1, 1)
			ON CONFLICT (fleet_id) DO UPDATE SET revision = fleet_revisions.revision + 1, updated_at = now()`, id); err != nil {
			return res, fmt.Errorf("advance fleet revision: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE outbox_events SET processed_at = now(), attempts = attempts + 1, last_error = NULL WHERE id = ANY($1)`, handled); err != nil {
		return res, fmt.Errorf("mark events handled: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return res, fmt.Errorf("commit dispatch: %w", err)
	}
	res.Events, res.FleetsAdvanced = len(handled), len(fleets)
	return res, nil
}

// handleEvent resolves the fleets one event concerns inside a savepoint, so that its failure undoes
// nothing else.
func (w *Worker) handleEvent(ctx context.Context, tx pgx.Tx, e outboxEvent) ([]string, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("savepoint: %w", err)
	}
	if w.hook != nil {
		if err := w.hook(ctx, e.id, e.eventType); err != nil {
			_ = sp.Rollback(ctx)
			return nil, err
		}
	}
	ids, err := w.fleetsFor(ctx, sp, e)
	if err != nil {
		_ = sp.Rollback(ctx)
		return nil, err
	}
	if err := sp.Commit(ctx); err != nil {
		return nil, fmt.Errorf("release savepoint: %w", err)
	}
	return ids, nil
}

// failEvent records a failed attempt: the event is retried after a capped exponential delay, and parked
// (marked processed with its last error kept) after MaxEventAttempts, so an operator can see it and
// nothing keeps retrying it.
func failEvent(ctx context.Context, tx pgx.Tx, id int64, cause error) error {
	if _, err := tx.Exec(ctx, `UPDATE outbox_events SET attempts = attempts + 1, last_error = $2,
			next_attempt_at = now() + LEAST(interval '5 minutes', make_interval(secs => power(2, attempts))),
			processed_at = CASE WHEN attempts + 1 >= $3 THEN now() END
		WHERE id = $1`, id, cause.Error(), MaxEventAttempts); err != nil {
		return fmt.Errorf("record a failed event: %w", err)
	}
	return nil
}

// Parked returns how many events gave up after MaxEventAttempts.
func (w *Worker) Parked(ctx context.Context) (int, error) {
	var n int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE processed_at IS NOT NULL AND last_error IS NOT NULL`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count parked events: %w", err)
	}
	return n, nil
}

// Prune deletes the events that were handled more than olderThan ago. Parked events stay: someone
// should look at them.
func (w *Worker) Prune(ctx context.Context, olderThan time.Duration) (int64, error) {
	n, err := w.deleteInBatches(ctx, "outbox_events", `processed_at IS NOT NULL AND last_error IS NULL AND processed_at < now() - make_interval(secs => $1)`, olderThan.Seconds())
	if err != nil {
		return n, fmt.Errorf("prune the outbox: %w", err)
	}
	return n, nil
}

// fleetsFor names the fleets that must learn about one event.
func (w *Worker) fleetsFor(ctx context.Context, tx pgx.Tx, e outboxEvent) ([]string, error) {
	switch e.eventType {
	case "deployment.changed":
		if e.accountID == nil {
			return nil, nil
		}
		env, _ := e.payload["environment"].(string)
		return queryIDs(ctx, tx, `SELECT f.id::text FROM fleet_account_grants g JOIN fleets f ON f.id = g.fleet_id
			WHERE g.account_id = $1 AND f.status = 'active' AND f.fleet_class = $2`, *e.accountID, FleetClass(env))
	case "environment.changed":
		if e.accountID == nil {
			return nil, nil
		}
		return queryIDs(ctx, tx, `SELECT f.id::text FROM fleet_account_grants g JOIN fleets f ON f.id = g.fleet_id WHERE g.account_id = $1 AND f.status = 'active'`, *e.accountID)
	case "secret.revoked":
		// A revocation reaches the active fleets that hold a grant record of the version and are still granted the
		// account (plan-secrets-3b.md D4); a fleet that never received the version has nothing to stop opening. The id
		// is compared as text, so a malformed payload finds no fleet instead of failing the event.
		version, _ := e.payload["versionId"].(string)
		if e.accountID == nil || version == "" {
			return nil, nil
		}
		return queryIDs(ctx, tx, `SELECT DISTINCT f.id::text FROM secret_versions v
			JOIN fleets f ON f.id = v.fleet_id
			JOIN fleet_account_grants g ON g.fleet_id = v.fleet_id AND g.account_id = v.account_id
			WHERE v.account_id = $1 AND v.version_id::text = lower($2) AND f.status = 'active'`, *e.accountID, version)
	case "pool.changed", "fleet.changed":
		if id, _ := e.payload["fleetId"].(string); id != "" {
			return []string{id}, nil
		}
	}
	// Authoring events (agent.created, agent.version.created, promotion.*, ...) change nothing a
	// fleet serves until a deployment says so.
	return nil, nil
}

func queryIDs(ctx context.Context, tx pgx.Tx, q string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("find fleets: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SettleResult reports one Settle pass.
type SettleResult struct {
	Completed  int
	Failed     int
	Superseded int
}

// Settle moves unfinished deployments to completed or failed according to what the fleets
// observed, and settles the promotions that wait on them.
func (w *Worker) Settle(ctx context.Context) (SettleResult, error) {
	var res SettleResult
	// The unfinished revisions are listed first and settled one at a time, each in a transaction of its own: a revision
	// that fails to settle is logged and left for the next pass, and neither blocks the others nor holds locks on
	// them while the rest are read.
	rows, err := w.pool.Query(ctx, `SELECT id::text FROM agent_rollout_revisions WHERE status = 'applying' ORDER BY started_at LIMIT 500`)
	if err != nil {
		return res, fmt.Errorf("list unfinished deployments: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return res, fmt.Errorf("read an unfinished deployment: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, fmt.Errorf("list unfinished deployments: %w", err)
	}
	var errs []error
	for _, id := range ids {
		one, err := w.settleOne(ctx, id)
		if err != nil {
			w.logger.WarnContext(ctx, "a deployment could not be settled; it stays for the next pass", "deployment", id, "error", err)
			errs = append(errs, err)
			continue
		}
		res.Completed += one.Completed
		res.Failed += one.Failed
		res.Superseded += one.Superseded
	}
	if err := w.settlePromotions(ctx); err != nil {
		errs = append(errs, err)
	}
	return res, errors.Join(errs...)
}

// settleOne settles one revision in a transaction of its own. A revision that another worker holds, or that is no
// longer applying, is left alone.
func (w *Worker) settleOne(ctx context.Context, id string) (SettleResult, error) {
	var res SettleResult
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("begin settle: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	type pendingDeployment struct {
		id, accountID, agentID, envID, envName, kind, digest string
		generation, active                                   int64
		want                                                 deploy.DesiredSplit
		startedAt                                            time.Time
		deadline                                             time.Duration
	}
	var p pendingDeployment
	var deadlineSeconds int
	err = tx.QueryRow(ctx, `SELECT d.id::text, d.account_id::text, d.agent_id::text, d.environment_id::text, d.environment_name, d.kind, COALESCE(sr.digest, r.digest),
			d.generation, COALESCE(a.generation, 0), d.started_at,
			COALESCE(cr.digest, ''), COALESCE(`+deploy.SplitPercentSQL+`, 0), e.progress_deadline_seconds
		FROM agent_rollout_revisions d JOIN agent_releases r ON r.id = d.release_id
		JOIN environments e ON e.id = d.environment_id
		LEFT JOIN agent_rollouts a ON a.account_id = d.account_id AND a.agent_id = d.agent_id AND a.environment_id = d.environment_id
		LEFT JOIN agent_releases cr ON cr.id = a.candidate_release_id AND a.state = 'ACTIVE'
		LEFT JOIN agent_releases sr ON sr.id = a.release_id
		WHERE d.id = $1 AND d.status = 'applying' FOR UPDATE OF d SKIP LOCKED`, id).
		Scan(&p.id, &p.accountID, &p.agentID, &p.envID, &p.envName, &p.kind, &p.digest, &p.generation, &p.active, &p.startedAt, &p.want.CandidateDigest, &p.want.Percent, &deadlineSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return res, nil
	}
	if err != nil {
		return res, fmt.Errorf("read the deployment: %w", err)
	}
	p.deadline = time.Duration(deadlineSeconds) * time.Second
	if w.deadline != nil {
		p.deadline = *w.deadline
	}
	if w.settleHook != nil {
		if err := w.settleHook(ctx, id); err != nil {
			return res, err
		}
	}
	if p.active > p.generation {
		if _, err := tx.Exec(ctx, `UPDATE agent_rollout_revisions SET status = 'cancelled', completed_at = now(), error_message = 'superseded by a newer generation' WHERE id = $1`, p.id); err != nil {
			return res, fmt.Errorf("supersede deployment: %w", err)
		}
		res.Superseded++
		return res, commitSettled(ctx, tx)
	}
	expected, err := queryIDs(ctx, tx, `SELECT f.id::text FROM fleet_account_grants g JOIN fleets f ON f.id = g.fleet_id
	WHERE g.account_id = $1 AND f.status = 'active' AND f.fleet_class = $2 ORDER BY 1`, p.accountID, FleetClass(p.envName))
	if err != nil {
		return res, err
	}
	if len(expected) == 0 {
		msg := fmt.Sprintf("no fleet serves %s for this account", p.envName)
		if _, err := tx.Exec(ctx, `UPDATE agent_rollout_revisions SET error_message = $2 WHERE id = $1 AND error_message IS DISTINCT FROM $2`, p.id, msg); err != nil {
			return res, fmt.Errorf("record blocked deployment: %w", err)
		}
		return res, commitSettled(ctx, tx)
	}
	observed := map[string]deploy.Observation{}
	orows, err := tx.Query(ctx, `SELECT fleet_id::text, observed_generation, phase, COALESCE(observed_release_digest, ''), message, observed_candidate_digest, observed_candidate_percent
	FROM agent_rollout_observations WHERE account_id = $1 AND agent_id = $2 AND environment_id = $3`, p.accountID, p.agentID, p.envID)
	if err != nil {
		return res, fmt.Errorf("read observations: %w", err)
	}
	for orows.Next() {
		var o deploy.Observation
		if err := orows.Scan(&o.FleetID, &o.Generation, &o.Phase, &o.Digest, &o.Message, &o.CandidateDigest, &o.CandidatePercent); err != nil {
			orows.Close()
			return res, err
		}
		observed[o.FleetID] = o
	}
	orows.Close()
	if err := orows.Err(); err != nil {
		return res, err
	}
	var list []deploy.Observation
	for _, id := range expected {
		o, ok := observed[id]
		if !ok {
			o = deploy.Observation{FleetID: id} // not reported yet: behind
		}
		if p.kind == "revoke" && o.Phase == "Applied" {
			o.Phase = "Ready" // a revocation is done when the release is unloaded
		}
		list = append(list, o)
	}
	phase, msg := deploy.Aggregate(p.generation, p.digest, p.want, list)
	switch phase {
	case deploy.PhaseReady:
		if _, err := tx.Exec(ctx, `UPDATE agent_rollout_revisions SET status = 'completed', completed_at = now(), error_message = NULL WHERE id = $1`, p.id); err != nil {
			return res, fmt.Errorf("complete deployment: %w", err)
		}
		res.Completed++
	case deploy.PhaseDegraded:
		if p.deadline > 0 && w.now().Sub(p.startedAt) < p.deadline {
			// Within the progress deadline Degraded is a condition: say so, and keep waiting.
			if _, err := tx.Exec(ctx, `UPDATE agent_rollout_revisions SET error_message = $2 WHERE id = $1 AND error_message IS DISTINCT FROM $2`, p.id, msg); err != nil {
				return res, fmt.Errorf("note a degraded condition: %w", err)
			}
			return res, commitSettled(ctx, tx)
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_rollout_revisions SET status = 'failed', completed_at = now(), error_message = $2 WHERE id = $1`, p.id, msg); err != nil {
			return res, fmt.Errorf("fail deployment: %w", err)
		}
		res.Failed++
	default:
		if _, err := tx.Exec(ctx, `UPDATE agent_rollout_revisions SET error_message = NULLIF($2, '') WHERE id = $1 AND error_message IS DISTINCT FROM NULLIF($2, '')`, p.id, msg); err != nil {
			return res, fmt.Errorf("note progress: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return res, fmt.Errorf("commit settle: %w", err)
	}
	return res, nil
}

// commitSettled commits the transaction of one settled revision.
func commitSettled(ctx context.Context, tx pgx.Tx) error {
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit settle: %w", err)
	}
	return nil
}

// settlePromotions ends the promotions whose deployments have ended.
func (w *Worker) settlePromotions(ctx context.Context) error {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin settling promotions: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// An immediate promotion is over when its revision is. A canary or blue/green is over when the rollout is: it
	// succeeded when the candidate became the stable release, and failed when its first revision failed or when
	// the rollout was ended before it completed. A step that supersedes the first revision is not an end.
	if _, err := tx.Exec(ctx, `UPDATE promotion_requests p SET state = CASE d.status WHEN 'completed' THEN 'succeeded' ELSE 'failed' END,
			failure_reason = CASE d.status WHEN 'completed' THEN NULL ELSE COALESCE(d.error_message, 'the deployment did not complete') END, updated_at = now()
		FROM agent_rollout_revisions d WHERE p.deployment_id = d.id AND p.state = 'applying' AND d.status IN ('completed', 'failed', 'cancelled')
		  AND COALESCE(p.strategy ->> 'type', '') NOT IN ('canary', 'blueGreen')`); err != nil {
		return fmt.Errorf("settle promotions: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE promotion_requests p SET state = 'succeeded', failure_reason = NULL, updated_at = now()
		FROM agent_rollout_revisions d WHERE p.deployment_id = d.id AND p.state = 'applying' AND p.strategy ->> 'type' IN ('canary', 'blueGreen')
		  AND EXISTS (SELECT 1 FROM agent_rollout_revisions r WHERE r.account_id = d.account_id AND r.agent_id = d.agent_id AND r.environment_id = d.environment_id
		    AND r.generation > d.generation AND r.release_id = d.release_id AND r.kind IN ('complete', 'deploy', 'promotion') AND r.status = 'completed')`); err != nil {
		return fmt.Errorf("settle progressive promotions: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE promotion_requests p SET state = 'failed', updated_at = now(),
			failure_reason = CASE WHEN d.status = 'failed' THEN COALESCE(d.error_message, 'the deployment did not complete') ELSE 'the rollout was ended before it completed' END
		FROM agent_rollout_revisions d WHERE p.deployment_id = d.id AND p.state = 'applying' AND p.strategy ->> 'type' IN ('canary', 'blueGreen')
		  AND (d.status = 'failed' OR EXISTS (SELECT 1 FROM agent_rollout_revisions r WHERE r.account_id = d.account_id AND r.agent_id = d.agent_id AND r.environment_id = d.environment_id
		    AND r.generation > d.generation AND (r.kind = 'abort' OR (r.kind IN ('canary', 'blue-green') AND r.release_id <> d.release_id))))`); err != nil {
		return fmt.Errorf("fail progressive promotions: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit settling promotions: %w", err)
	}
	return nil
}

// Progress advances the canaries whose current step has run its pause, and completes those on
// their last step. Several replicas may run it: each step is taken once.
func (w *Worker) Progress(ctx context.Context) (deploy.AdvanceResult, error) {
	res, err := deploy.AdvanceDue(ctx, w.pool, w.now(), w.batch)
	if err != nil {
		return res, fmt.Errorf("advance canaries: %w", err)
	}
	return res, nil
}

// Run progresses, dispatches and settles every interval until ctx ends. Errors are logged and retried on
// the next tick: the work is level-based, so nothing is lost by trying again.
func (w *Worker) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		return errors.New("interval must be positive")
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	// A notification from the database wakes the loop before its tick; the tick is the backstop when one is lost
	// or the listener is down.
	wake := make(chan struct{}, 1)
	listenCtx, stopListening := context.WithCancel(ctx)
	defer stopListening()
	go w.listen(listenCtx, wake)
	lastPrune := time.Time{}
	for {
		if time.Since(lastPrune) >= time.Hour {
			lastPrune = time.Now()
			if n, err := w.Prune(ctx, OutboxRetention); err != nil {
				w.logger.ErrorContext(ctx, "prune the outbox", "error", err)
			} else if n > 0 {
				w.logger.InfoContext(ctx, "pruned handled outbox events", "events", n)
			}
			if n, err := w.PruneFleetEvents(ctx, FleetEventRetention); err != nil {
				w.logger.ErrorContext(ctx, "prune the fleet events", "error", err)
			} else if n > 0 {
				w.logger.InfoContext(ctx, "pruned old fleet events", "events", n)
			}
			if n, err := w.PruneRevisions(ctx, RevisionHistoryLimit); err != nil {
				w.logger.ErrorContext(ctx, "prune the revision history", "error", err)
			} else if n > 0 {
				w.logger.InfoContext(ctx, "pruned old rollout revisions", "revisions", n)
			}
		}
		if _, err := w.Progress(ctx); err != nil {
			w.logger.ErrorContext(ctx, "advance canaries", "error", err)
		}
		for {
			res, err := w.Dispatch(ctx)
			if err != nil {
				w.logger.ErrorContext(ctx, "dispatch outbox", "error", err)
				break
			}
			if res.Events == 0 {
				break
			}
		}
		if _, err := w.Settle(ctx); err != nil {
			w.logger.ErrorContext(ctx, "settle deployments", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		case <-wake:
		}
	}
}

// OutboxChannel is the notification channel on which the database announces new outbox events.
const OutboxChannel = "robotelos_outbox"

// listen sends on wake whenever the database announces outbox events, until ctx ends. It reconnects after
// a failure; while it is down the loop runs on its tick.
func (w *Worker) listen(ctx context.Context, wake chan<- struct{}) {
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		err := w.listenOnce(ctx, wake)
		if ctx.Err() != nil {
			return
		}
		w.logger.WarnContext(ctx, "outbox notifications interrupted; dispatching on the tick", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > 10*time.Second {
			backoff = 10 * time.Second
		}
	}
}

func (w *Worker) listenOnce(ctx context.Context, wake chan<- struct{}) error {
	conn, err := pgx.ConnectConfig(ctx, w.pool.Config().ConnConfig.Copy())
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	if _, err := conn.Exec(ctx, "LISTEN "+OutboxChannel); err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	select { // events that arrived before the listener was ready
	case wake <- struct{}{}:
	default:
	}
	for {
		if _, err := conn.WaitForNotification(ctx); err != nil {
			return fmt.Errorf("wait for a notification: %w", err)
		}
		select {
		case wake <- struct{}{}:
		default: // a wake-up is already pending
		}
	}
}
