// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package worker is the control plane's usage role (ADR 0041, plan Q7). It does three jobs, each safe to repeat and to run in
// several replicas:
//
//   - Provision gives every account its customer in the meter. An account without one is a pending row that is retried with a
//     back-off, never a silent gap.
//   - Forward rates the usage rows of the inbox and sends them to the meter with the source key as the event id, so a replay counts
//     once. It sends only rows of an account whose customer is ready, because the meter accepts an event for an unmapped subject
//     and counts it for nobody.
//   - Sweep deletes inbox rows that were forwarded more than the retention ago (the recorded exception of db/AGENTS.md).
//
// It connects as robotelos_control. It never reads the data database.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

// MaxRejections is how often a row may be refused for a reason a retry cannot cure before it is quarantined.
const MaxRejections = 10

var forwardedCount, forwardFailures, provisionFailures, sweptCount, quarantinedCount, driftCount = instruments(otel.GetMeterProvider())

func instruments(mp metric.MeterProvider) (forwarded, forwardFail, provisionFail, swept, quarantined, drift metric.Int64Counter) {
	m := mp.Meter("github.com/robotelos/robotelos/runtime/controlplane/usage/worker")
	forwarded, _ = m.Int64Counter("robotelos.usage.forwarded", metric.WithDescription("Usage rows the meter accepted"), metric.WithUnit("{row}"))
	forwardFail, _ = m.Int64Counter("robotelos.usage.forward.failures", metric.WithDescription("Usage rows that could not be forwarded and will be retried"), metric.WithUnit("{row}"))
	provisionFail, _ = m.Int64Counter("robotelos.usage.provision.failures", metric.WithDescription("Accounts whose customer could not be set up in the meter"), metric.WithUnit("{account}"))
	swept, _ = m.Int64Counter("robotelos.usage.swept", metric.WithDescription("Forwarded inbox rows deleted after their retention"), metric.WithUnit("{row}"))
	quarantined, _ = m.Int64Counter("robotelos.usage.quarantined", metric.WithDescription("Usage rows quarantined after repeated refusals; their usage is not metered until an operator acts"), metric.WithUnit("{row}"))
	drift, _ = m.Int64Counter("robotelos.usage.definition.drift", metric.WithDescription("Passes that found the credit meter different from its definition in code"), metric.WithUnit("{pass}"))
	return forwarded, forwardFail, provisionFail, swept, quarantined, drift
}

// CreateInstruments creates the instruments and records nothing: the check of the dashboards reads their names from it.
func CreateInstruments(mp metric.MeterProvider) { instruments(mp) }

// Worker runs the jobs.
type Worker struct {
	pool    *pgxpool.Pool
	meter   usage.Meter
	catalog *usage.Catalog
	// fixedCatalog is true when the caller passed a catalog: the table is then not read.
	fixedCatalog bool
	limits       LimitsFunc
	dbClock      bool
	batch        int
	retention    time.Duration
	maxWait      time.Duration
	logger       *slog.Logger
	now          func() time.Time
}

// Option configures a Worker.
type Option func(*Worker)

// WithBatch sets how many rows one forward or provision pass takes (default 500, the sink's commit size).
func WithBatch(n int) Option { return func(w *Worker) { w.batch = n } }

// WithRetention sets how long a forwarded row stays in the inbox (default 35 days).
func WithRetention(d time.Duration) Option { return func(w *Worker) { w.retention = d } }

// WithLogger sets the logger.
func WithLogger(l *slog.Logger) Option { return func(w *Worker) { w.logger = l } }

// WithClock sets the clock (tests).
func WithClock(now func() time.Time) Option { return func(w *Worker) { w.now = now } }

// New returns a worker. The catalog rates the rows; nil means the default catalog.
func New(pool *pgxpool.Pool, m usage.Meter, catalog *usage.Catalog, opts ...Option) (*Worker, error) {
	if pool == nil || m == nil {
		return nil, errors.New("usage worker: a pool and a meter are required")
	}
	fixed := catalog != nil
	if catalog == nil {
		catalog = usage.DefaultCatalog()
	}
	w := &Worker{pool: pool, meter: m, catalog: catalog, fixedCatalog: fixed, batch: 500, retention: 35 * 24 * time.Hour, maxWait: 5 * time.Minute, logger: slog.Default(), now: time.Now}
	for _, o := range opts {
		o(w)
	}
	if w.batch < 1 || w.batch > 5000 || w.retention < time.Hour {
		return nil, errors.New("usage worker: batch must be 1 to 5000 and retention at least one hour")
	}
	return w, nil
}

// LimitsFunc computes the limit state of the platform (usage.Service.Limits).
type LimitsFunc func(ctx context.Context) ([]usage.AccountLimit, error)

// WithLimits makes every pass publish the limit state the function computes, for the data plane's hard stop (slice S6).
func WithLimits(f LimitsFunc) Option { return func(w *Worker) { w.limits = f } }

// WithDatabaseClock stamps the published limit state with the control database's clock and not the replica's. Replicas then agree
// on which state is newer: one whose own clock runs ahead cannot write a future time that makes the others skip their publish and
// makes a frozen state look fresh. Without it the worker's clock is used, which the tests set.
func WithDatabaseClock() Option { return func(w *Worker) { w.dbClock = true } }

// PublishLimits replaces the published limit state with a freshly computed one, in one transaction. When the state cannot be
// computed at all nothing is changed: the data plane keeps the last state until its bound runs out (it fails open, Q13).
func (w *Worker) PublishLimits(ctx context.Context) error {
	if w.limits == nil {
		return nil
	}
	// The state is as old as the moment its computation began: a slow computation must not look fresher than it is.
	started := w.now()
	if w.dbClock {
		if err := w.pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&started); err != nil {
			return fmt.Errorf("read the database clock: %w", err)
		}
	}
	limits, err := w.limits(ctx)
	if err != nil {
		return fmt.Errorf("compute the limits: %w", err)
	}
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("publish the limits: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Replicas publish one at a time, and a state computed before the published one never replaces it.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('robotelos.usage_limit_state'))`); err != nil {
		return fmt.Errorf("publish the limits: %w", err)
	}
	var newer bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usage_limit_meta WHERE computed_at > $1)`, started).Scan(&newer); err != nil {
		return fmt.Errorf("publish the limits: %w", err)
	}
	if newer {
		return nil
	}
	// An account whose members could not be checked keeps the blocked members published last.
	var unknown []string
	for _, l := range limits {
		if l.MembersUnknown {
			unknown = append(unknown, l.AccountID)
		}
	}
	previous := map[string][]string{}
	if len(unknown) > 0 {
		rows, err := tx.Query(ctx, `SELECT account_id::text, blocked_members FROM usage_limit_state WHERE account_id::text = ANY($1)`, unknown)
		if err != nil {
			return fmt.Errorf("publish the limits: %w", err)
		}
		for rows.Next() {
			var id string
			var members []string
			if err := rows.Scan(&id, &members); err != nil {
				rows.Close()
				return fmt.Errorf("publish the limits: %w", err)
			}
			previous[id] = members
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("publish the limits: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM usage_limit_state`); err != nil {
		return fmt.Errorf("publish the limits: %w", err)
	}
	for _, l := range limits {
		members := l.BlockedMembers
		if l.MembersUnknown {
			members = previous[l.AccountID]
		}
		if l.Reason == "" && len(members) == 0 {
			continue
		}
		if members == nil {
			members = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO usage_limit_state (account_id, reason, blocked_members) VALUES ($1, $2, $3)`, l.AccountID, l.Reason, members); err != nil {
			return fmt.Errorf("publish the limit of account %s: %w", l.AccountID, err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO usage_limit_meta (singleton, computed_at) VALUES (true, $1)
		ON CONFLICT (singleton) DO UPDATE SET computed_at = EXCLUDED.computed_at`, started); err != nil {
		return fmt.Errorf("publish the limits: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("publish the limits: %w", err)
	}
	return nil
}

// Definitions makes sure the meter and the feature exist. It runs at start and before a pass that finds the meter without them.
func (w *Worker) Definitions(ctx context.Context) error {
	if err := w.meter.EnsureMeter(ctx, usage.CreditMeter); err != nil {
		return fmt.Errorf("ensure the credit meter: %w", err)
	}
	if err := w.meter.EnsureFeature(ctx, usage.CreditFeature); err != nil {
		return fmt.Errorf("ensure the credit feature: %w", err)
	}
	if err := w.meter.EnsureMeter(ctx, usage.VoiceMeter); err != nil {
		return fmt.Errorf("ensure the voice meter: %w", err)
	}
	if err := w.meter.EnsureFeature(ctx, usage.VoiceFeature); err != nil {
		return fmt.Errorf("ensure the voice feature: %w", err)
	}
	w.checkDrift(ctx, usage.CreditMeter)
	w.checkDrift(ctx, usage.VoiceMeter)
	return nil
}

// checkDrift compares the meter as the meter holds it with the definition in code, and reports a difference. It changes nothing: an
// operator may have changed the meter on purpose, and a meter's aggregation cannot be changed without losing its history.
func (w *Worker) checkDrift(ctx context.Context, want usage.MeterDef) {
	got, err := w.meter.Definition(ctx, want.Slug)
	if err != nil {
		w.logger.Warn("usage: a meter could not be read for the drift check", "meter", want.Slug, "error", err)
		return
	}
	if got.EventType == want.EventType && got.ValueProperty == want.ValueProperty && maps.Equal(got.GroupBy, want.GroupBy) {
		return
	}
	driftCount.Add(ctx, 1)
	w.logger.Error("usage: a meter differs from its definition in code; nothing was changed", "meter", want.Slug,
		"event_type", got.EventType, "value_property", got.ValueProperty, "group_by", got.GroupBy)
}

// Provision creates the missing customer rows and sets up the pending ones. It returns how many became ready.
func (w *Worker) Provision(ctx context.Context) (int, error) {
	if _, err := w.pool.Exec(ctx, `INSERT INTO usage_customers (account_id, customer_key, next_attempt_at)
		SELECT id, 'acct:' || id, $2 FROM robotelos_usage_accounts_without_customer($1) AS id ON CONFLICT DO NOTHING`, w.batch, w.now()); err != nil {
		return 0, fmt.Errorf("create the customer rows: %w", err)
	}
	type pending struct{ account, key, name string }
	var due []pending
	rows, err := w.pool.Query(ctx, `SELECT c.account_id::text, c.customer_key, c.customer_key FROM usage_customers c
		WHERE c.state = 'pending' AND c.next_attempt_at <= $1 ORDER BY c.next_attempt_at LIMIT $2`, w.now(), w.batch)
	if err != nil {
		return 0, fmt.Errorf("find the pending customers: %w", err)
	}
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.account, &p.key, &p.name); err != nil {
			rows.Close()
			return 0, err
		}
		due = append(due, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	ready := 0
	for _, p := range due {
		id, err := w.meter.EnsureCustomer(ctx, p.key, p.name, []string{usage.SubjectKey(p.account)})
		if err == nil {
			err = w.meter.EnsureEntitlement(ctx, p.key, usage.FeatureCredits)
		}
		if err != nil {
			provisionFailures.Add(ctx, 1)
			w.logger.Error("usage: set up the customer", "account", p.account, "error", err)
			if _, uerr := w.pool.Exec(ctx, `UPDATE usage_customers SET attempts = attempts + 1, last_error = $2, updated_at = $3::timestamptz,
				next_attempt_at = $3::timestamptz + make_interval(secs => LEAST(5 * power(2, LEAST(attempts, 10)), $4::int))
				WHERE account_id = $1`, p.account, truncate(err.Error()), w.now(), int(w.maxWait.Seconds())); uerr != nil {
				return ready, fmt.Errorf("record the failure: %w", uerr)
			}
			if errors.Is(err, usage.ErrUnavailable) {
				return ready, nil // the meter is down: the rest would fail the same way
			}
			continue
		}
		if _, err := w.pool.Exec(ctx, `UPDATE usage_customers SET state = 'ready', customer_id = $2, last_error = '', updated_at = $3 WHERE account_id = $1`, p.account, id, w.now()); err != nil {
			return ready, fmt.Errorf("mark the customer ready: %w", err)
		}
		ready++
	}
	return ready, nil
}

// environmentUnknown is the environment of an event whose row did not state one: a row reported before the environment was.
const environmentUnknown = "unknown"

type inboxRow struct {
	key, account, member, provider, model, class, status, agent, conversation, turn, environment, fleet string
	at                                                                                                  time.Time
	input, output, cached, reasoning, voiceSeconds                                                      int64
	attempt                                                                                             int
}

// Forward sends one batch of due rows of ready customers and returns how many the meter accepted. Rows are claimed with
// FOR UPDATE SKIP LOCKED in one transaction, so replicas take different rows; a crash after the send and before the commit sends
// the rows again, which the meter's dedup on the event id makes harmless.
func (w *Worker) Forward(ctx context.Context) (int, error) {
	tx, err := w.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, fmt.Errorf("begin the forward transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	catalog, err := w.currentCatalog(ctx, tx)
	if err != nil {
		return 0, err
	}
	rs, err := tx.Query(ctx, `SELECT i.source_key, i.account_id::text, i.member_id, i.provider, i.model, i.traffic_class, i.status, i.agent_id, i.conversation_id, i.turn_id,
			i.occurred_at, i.input_tokens, i.output_tokens, i.cached_input_tokens, i.reasoning_tokens, i.attempt,
			i.environment, f.name, i.voice_seconds
		FROM usage_inbox i JOIN fleets f ON f.id = i.fleet_id JOIN usage_customers c ON c.account_id = i.account_id AND c.state = 'ready'
		WHERE i.forwarded_at IS NULL AND i.rejections < $3 AND i.next_attempt_at <= $1
		ORDER BY i.next_attempt_at, i.received_at LIMIT $2 FOR UPDATE OF i SKIP LOCKED`, w.now(), w.batch, MaxRejections)
	if err != nil {
		return 0, fmt.Errorf("claim usage rows: %w", err)
	}
	var claimed []inboxRow
	for rs.Next() {
		var r inboxRow
		if err := rs.Scan(&r.key, &r.account, &r.member, &r.provider, &r.model, &r.class, &r.status, &r.agent, &r.conversation, &r.turn,
			&r.at, &r.input, &r.output, &r.cached, &r.reasoning, &r.attempt, &r.environment, &r.fleet, &r.voiceSeconds); err != nil {
			rs.Close()
			return 0, err
		}
		claimed = append(claimed, r)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return 0, err
	}
	if len(claimed) == 0 {
		return 0, nil
	}
	var (
		events []usage.Event
		sent   []string
		held   = map[string]string{} // source key -> why it cannot be rated
	)
	for _, r := range claimed {
		if r.voiceSeconds > 0 {
			// A voice call is not rated: its minutes are the quantity a plan prices.
			events = append(events, voiceEvent(r))
			sent = append(sent, r.key)
			continue
		}
		if r.provider == voiceProvider && r.model == voiceModel {
			// A voice call that arrives without its seconds (a control plane or an agent older than the voice rows dropped them) must not
			// be rated as a model call of zero credits and marked forwarded: it waits, and an operator sees it.
			held[r.key] = "a voice call without its seconds"
			continue
		}
		credits, err := catalog.Credits(r.provider, r.model, r.status, r.input, r.output, r.reasoning)
		if err != nil {
			held[r.key] = err.Error()
			continue
		}
		environment := r.environment
		if environment == "" {
			environment = environmentUnknown
		}
		events = append(events, usage.Event{ID: r.key, Subject: usage.SubjectKey(r.account), Time: r.at.UTC(), Data: map[string]any{
			"credits": credits, "input_tokens": r.input, "output_tokens": r.output, "cached_input_tokens": r.cached, "reasoning_tokens": r.reasoning,
			"provider": r.provider, "model": r.model, "traffic_class": r.class, "status": r.status, "member": r.member, "agent": r.agent,
			"conversation": r.conversation, "turn": r.turn, "environment": environment, "fleet": r.fleet,
		}})
		sent = append(sent, r.key)
	}
	accepted, rejected := sent, map[string]string{}
	if len(events) > 0 {
		var ierr error
		accepted, rejected, ierr = w.ingest(ctx, events)
		if ierr != nil {
			forwardFailures.Add(ctx, int64(len(events)))
			w.logger.Error("usage: send events", "rows", len(events), "error", ierr)
			// The rows back off in their own statement after the transaction ended: a rollback would discard the record.
			_ = tx.Rollback(ctx)
			if uerr := w.backOff(ctx, sent, ierr.Error()); uerr != nil {
				return 0, fmt.Errorf("record the failure: %w", uerr)
			}
			if uerr := w.holdRows(ctx, held); uerr != nil {
				return 0, fmt.Errorf("record the failure: %w", uerr)
			}
			return 0, ierr
		}
		if _, err := tx.Exec(ctx, `UPDATE usage_inbox SET forwarded_at = $2, last_error = '' WHERE source_key = ANY($1)`, accepted, w.now()); err != nil {
			return 0, fmt.Errorf("mark rows forwarded: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit forwarded rows: %w", err)
	}
	// Rows the meter refused or that could not be rated wait after the commit, when their locks are free. They stay unforwarded,
	// with their error, and are counted; the rows next to them are not held back.
	maps.Copy(held, rejected)
	if err := w.holdRows(ctx, held); err != nil {
		return len(accepted), fmt.Errorf("record the held rows: %w", err)
	}
	forwardedCount.Add(ctx, int64(len(accepted)))
	return len(accepted), nil
}

// currentCatalog reads the multipliers of the table. A worker built with its own catalog keeps it (tests); an empty table
// falls back to the default one.
func (w *Worker) currentCatalog(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
},
) (*usage.Catalog, error) {
	if w.fixedCatalog {
		return w.catalog, nil
	}
	rs, err := q.Query(ctx, `SELECT provider, model, num, den FROM usage_multipliers`)
	if err != nil {
		return nil, fmt.Errorf("read the credit multipliers: %w", err)
	}
	rules, err := pgx.CollectRows(rs, func(row pgx.CollectableRow) (usage.Multiplier, error) {
		var m usage.Multiplier
		err := row.Scan(&m.Provider, &m.Model, &m.Num, &m.Den)
		return m, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the credit multipliers: %w", err)
	}
	if len(rules) == 0 {
		return w.catalog, nil
	}
	c, err := usage.NewCatalog(rules)
	if err != nil {
		return nil, fmt.Errorf("the credit multipliers are invalid: %w", err)
	}
	return c, nil
}

// ingest sends the events. A batch the meter refuses as invalid (usage.ErrRejected) is sent again one event at a time, so
// that one bad event does not hold back the others: the accepted keys and the refused ones with the reason are returned. Any other
// error ends the pass, and the caller sends the whole batch again, which the meter's dedup on the event id makes harmless.
func (w *Worker) ingest(ctx context.Context, events []usage.Event) (accepted []string, rejected map[string]string, err error) {
	err = w.meter.Ingest(ctx, events)
	if err == nil {
		for _, e := range events {
			accepted = append(accepted, e.ID)
		}
		return accepted, map[string]string{}, nil
	}
	if !errors.Is(err, usage.ErrRejected) {
		return nil, nil, err
	}
	rejected = map[string]string{}
	for _, e := range events {
		switch one := w.meter.Ingest(ctx, []usage.Event{e}); {
		case one == nil:
			accepted = append(accepted, e.ID)
		case errors.Is(one, usage.ErrRejected):
			rejected[e.ID] = one.Error()
		default:
			return nil, nil, one
		}
	}
	return accepted, rejected, nil
}

// holdRows records an error for rows that stay in the inbox and makes them wait.
func (w *Worker) holdRows(ctx context.Context, held map[string]string) error {
	for key, why := range held {
		forwardFailures.Add(ctx, 1)
		var rejections int
		if err := w.pool.QueryRow(ctx, `UPDATE usage_inbox SET attempts = attempts + 1, rejections = rejections + 1, last_error = $2, next_attempt_at = $3
			WHERE source_key = $1 RETURNING rejections`, key, truncate(why), w.now().Add(w.maxWait)).Scan(&rejections); err != nil {
			return fmt.Errorf("hold the row %s: %w", key, err)
		}
		if rejections == MaxRejections {
			quarantinedCount.Add(ctx, 1)
			w.logger.Error("usage: a row is quarantined and no longer forwarded", "source_key", key, "reason", why)
		}
	}
	return nil
}

// backOff makes rows wait: 5 seconds, doubling with every attempt up to maxWait.
func (w *Worker) backOff(ctx context.Context, keys []string, why string) error {
	_, err := w.pool.Exec(ctx, `UPDATE usage_inbox SET attempts = attempts + 1, last_error = $2,
		next_attempt_at = $3::timestamptz + make_interval(secs => LEAST(5 * power(2, LEAST(attempts, 10)), $4::int)) WHERE source_key = ANY($1)`,
		keys, truncate(why), w.now(), int(w.maxWait.Seconds()))
	if err != nil {
		return fmt.Errorf("back off the rows: %w", err)
	}
	return nil
}

// Sweep deletes forwarded rows older than the retention, in batches.
func (w *Worker) Sweep(ctx context.Context) (int64, error) {
	var total int64
	for {
		tag, err := w.pool.Exec(ctx, `DELETE FROM usage_inbox WHERE source_key IN (
			SELECT source_key FROM usage_inbox WHERE forwarded_at IS NOT NULL AND forwarded_at < $1 LIMIT $2)`, w.now().Add(-w.retention), w.batch)
		if err != nil {
			return total, fmt.Errorf("sweep the inbox: %w", err)
		}
		total += tag.RowsAffected()
		if tag.RowsAffected() < int64(w.batch) {
			break
		}
	}
	if total > 0 {
		sweptCount.Add(ctx, total)
	}
	return total, nil
}

// Once runs one pass of every job. It returns the first error after trying all of them.
func (w *Worker) Once(ctx context.Context) error {
	var errs []error
	if err := w.Definitions(ctx); err != nil {
		// Without the meter and feature nothing else can work, but a suspension needs no meter: it is still published.
		return errors.Join(err, w.PublishLimits(ctx))
	}
	if _, err := w.Provision(ctx); err != nil {
		errs = append(errs, err)
	}
	for {
		n, err := w.Forward(ctx)
		if err != nil {
			errs = append(errs, err)
			break
		}
		if n < w.batch {
			break
		}
	}
	if _, err := w.Sweep(ctx); err != nil {
		errs = append(errs, err)
	}
	if err := w.PublishLimits(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Run repeats Once every interval until the context ends.
func (w *Worker) Run(ctx context.Context, interval time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := w.Once(ctx); err != nil && ctx.Err() == nil {
			w.logger.Error("usage: pass failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

func truncate(s string) string {
	if len(s) > 500 {
		return s[:500]
	}
	return s
}

// voiceEvent is the event of a finished voice call: its length in minutes, and the seconds it was counted from.
func voiceEvent(r inboxRow) usage.Event {
	environment := r.environment
	if environment == "" {
		environment = environmentUnknown
	}
	return usage.Event{ID: r.key, Type: usage.EventTypeVoice, Subject: usage.SubjectKey(r.account), Time: r.at.UTC(), Data: map[string]any{
		"minutes": float64(r.voiceSeconds) / 60, "seconds": r.voiceSeconds, "member": r.member, "agent": r.agent,
		"environment": environment, "fleet": r.fleet,
	}}
}

// The provider and the model of the row of a voice call (see usagestore.ProviderVoice and ModelVoice).
const (
	voiceProvider = "robotelos"
	voiceModel    = "voice-call"
)
