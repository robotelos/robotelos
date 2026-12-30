// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package worker is the control plane's usage role (ADR 0041, plan Q7). It does four jobs, each safe to repeat and to run in
// several replicas:
//
//   - Provision gives every account its customer in the meter. An account without one is a pending row that is retried with a
//     back-off, never a silent gap.
//   - Forward rates the usage rows of the inbox and sends them to the meter with the source key as the event id, so a replay counts
//     once. It sends only rows of an account whose customer is ready, because the meter accepts an event for an unmapped subject
//     and counts it for nobody. It claims rows, rates them, sends them and records the result in four steps (forward.go); no
//     transaction is open while the meter is called.
//   - ApplyAllowances applies the allowances that wait for the meter: a save or a re-apply whose meter call failed or found
//     another caller's claim (allowances.go). No transaction is open while the meter is called.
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

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/controlplane/usage"
)

// MaxRejections is how often a row may be refused for a reason a retry cannot cure before it is quarantined.
const MaxRejections = 10

var forwardedCount, forwardFailures, provisionFailures, sweptCount, quarantinedCount, driftCount, claimsLost = instruments(otel.GetMeterProvider())

func instruments(mp metric.MeterProvider) (forwarded, forwardFail, provisionFail, swept, quarantined, drift, lost metric.Int64Counter) {
	m := mp.Meter("github.com/robotelos/robotelos/runtime/controlplane/usage/worker")
	forwarded, _ = m.Int64Counter("robotelos.usage.forwarded", metric.WithDescription("Usage rows the meter accepted"), metric.WithUnit("{row}"))
	forwardFail, _ = m.Int64Counter("robotelos.usage.forward.failures", metric.WithDescription("Usage rows that could not be forwarded and will be retried"), metric.WithUnit("{row}"))
	provisionFail, _ = m.Int64Counter("robotelos.usage.provision.failures", metric.WithDescription("Accounts whose customer could not be set up in the meter"), metric.WithUnit("{account}"))
	swept, _ = m.Int64Counter("robotelos.usage.swept", metric.WithDescription("Forwarded inbox rows deleted after their retention"), metric.WithUnit("{row}"))
	quarantined, _ = m.Int64Counter("robotelos.usage.quarantined", metric.WithDescription("Usage rows quarantined after repeated refusals; their usage is not metered until an operator acts"), metric.WithUnit("{row}"))
	drift, _ = m.Int64Counter("robotelos.usage.definition.drift", metric.WithDescription("Passes that found the credit meter different from its definition in code"), metric.WithUnit("{pass}"))
	lost, _ = m.Int64Counter("robotelos.usage.forward.claims_lost", metric.WithDescription("Sent usage rows whose result was not recorded because the forwarder's claim had ended; another forwarder sends them again"), metric.WithUnit("{row}"))
	return forwarded, forwardFail, provisionFail, swept, quarantined, drift, lost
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
	parallelism  int
	meterTimeout time.Duration
	retention    time.Duration
	maxWait      time.Duration
	logger       *slog.Logger
	now          func() time.Time

	// The steps of a forward pass, built by New from the settings above.
	claims  claimer
	sends   sender
	records recorder
	// The allowances that wait for the meter (robotelos/robotelos#764).
	allowances allowancePass
}

// Option configures a Worker.
type Option func(*Worker)

// WithBatch sets how many rows one forward or provision pass takes (default 500, the sink's commit size).
func WithBatch(n int) Option { return func(w *Worker) { w.batch = n } }

// WithParallelism bounds how many events are sent at once, one by one, after the meter refused a batch (default 32, at most 256).
func WithParallelism(n int) Option { return func(w *Worker) { w.parallelism = n } }

// WithMeterTimeout is the timeout of the meter's HTTP client (default 15 seconds, the control plane's). The claim of a batch is
// derived from it (claimDuration), so it must be the client's real bound.
func WithMeterTimeout(d time.Duration) Option { return func(w *Worker) { w.meterTimeout = d } }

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
	w := &Worker{pool: pool, meter: m, catalog: catalog, fixedCatalog: fixed, batch: 500, parallelism: 32, meterTimeout: 15 * time.Second, retention: 35 * 24 * time.Hour, maxWait: 5 * time.Minute, logger: slog.Default(), now: time.Now}
	for _, o := range opts {
		o(w)
	}
	if w.batch < 1 || w.batch > 5000 || w.retention < time.Hour {
		return nil, errors.New("usage worker: batch must be 1 to 5000 and retention at least one hour")
	}
	if w.parallelism < 1 || w.parallelism > 256 || w.meterTimeout <= 0 {
		return nil, errors.New("usage worker: parallelism must be 1 to 256 and the meter timeout positive")
	}
	w.claims = claimer{pool: w.pool, batch: w.batch, duration: claimDuration(w.batch, w.parallelism, w.meterTimeout)}
	w.sends = sender{ingest: w.meter.Ingest, parallelism: w.parallelism}
	w.records = recorder{pool: w.pool, now: w.now, maxWait: w.maxWait, logger: w.logger}
	store, err := usage.NewAllowanceStore(w.pool)
	if err != nil {
		return nil, err
	}
	applier, err := usage.NewAllowanceApplier(w.meter, w.meterTimeout)
	if err != nil {
		return nil, err
	}
	w.allowances = allowancePass{store: store, applier: applier, now: w.now, logger: w.logger}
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

// ApplyAllowances applies the allowances that wait for the meter, one at a time, and returns how many it recorded as applied.
func (w *Worker) ApplyAllowances(ctx context.Context) (int, error) { return w.allowances.run(ctx) }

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
	if _, err := w.ApplyAllowances(ctx); err != nil {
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
