// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// observe runs a store operation inside a span and records its duration and, on
// failure, the kind of error. An unknown conversation is an answer, not a failure.
func (s *Store) observe(ctx context.Context, op string, fn func(context.Context) error) error {
	ctx, span := s.tracer.Start(ctx, "robotelos.store."+op, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("db.system.name", "postgresql"), telemetry.KeyOperation.String(op)))
	started := time.Now()
	var err error
	if s.beforeOp != nil {
		err = s.beforeOp(ctx, op) // inside the span and the duration: a wait here is seen
	}
	if err == nil {
		err = fn(ctx)
	}
	outcome := "ok"
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		outcome = "error"
		kind := errorKind(err)
		if txDoneAfterCallerLeft(ctx, err) {
			kind = "caller_gone"
		}
		s.metrics.Count(ctx, s.metrics.StoreErrors, 1, telemetry.KeyReason.String(kind))
		span.SetAttributes(attribute.String("error.type", kind))
	}
	s.metrics.Seconds(ctx, s.metrics.StoreDuration, time.Since(started),
		telemetry.KeyOperation.String(op), telemetry.KeyOutcome.String(outcome))
	if outcome == "error" {
		telemetry.EndSpan(span, err)
	} else {
		span.End()
	}
	return err
}

// errorKind sorts a database error into a small set for the store.errors metric. A code
// of the database wins; then a caller that left (its context cancelled, even inside a
// failed connect) is "caller_gone", which the store alert ignores. A passed deadline is
// not a caller that left: it stays "other", or "connection" inside a failed connect.
// sql.ErrTxDone carries no context error, so observe, which has the caller's context,
// counts it as caller_gone when that context was cancelled (txDoneAfterCallerLeft).
func errorKind(err error) string {
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pe.Code {
		case "55P03":
			return "lock_timeout"
		case "40001", "40P01":
			return "serialization"
		}
		if len(pe.Code) >= 2 && pe.Code[:2] == "08" {
			return "connection"
		}
		return "other"
	}
	if errors.Is(err, context.Canceled) {
		return "caller_gone"
	}
	var ce *pgconn.ConnectError
	if errors.As(err, &ce) || errors.Is(err, sql.ErrConnDone) {
		return "connection"
	}
	return "other"
}

// txDoneAfterCallerLeft reports a statement or commit that found its transaction already
// ended because the caller left: database/sql rolls a transaction back once its context is
// cancelled, and a later Commit, Exec or Query returns sql.ErrTxDone without the
// context's error (issue 503). A code of the database wins, and a passed deadline is not a
// caller that left.
func txDoneAfterCallerLeft(ctx context.Context, err error) bool {
	if _, ok := errors.AsType[*pgconn.PgError](err); ok {
		return false
	}
	return errors.Is(err, sql.ErrTxDone) && errors.Is(ctx.Err(), context.Canceled)
}

// observePools registers the gauges that read the connection pools.
func (s *Store) observePools() {
	if s.metrics == nil || s.metrics.Meter() == nil {
		return
	}
	pools := map[string]*sql.DB{"app": s.db}
	if s.workerDB != s.db {
		pools["worker"] = s.workerDB
	}
	reg, err := s.metrics.Meter().RegisterCallback(func(_ context.Context, o metric.Observer) error {
		for name, db := range pools {
			st := db.Stats()
			pool := telemetry.KeyPool.String(name)
			o.ObserveInt64(s.metrics.PoolConns, int64(st.InUse), metric.WithAttributes(pool, telemetry.KeyPoolState.String("used")))
			o.ObserveInt64(s.metrics.PoolConns, int64(st.Idle), metric.WithAttributes(pool, telemetry.KeyPoolState.String("idle")))
			o.ObserveFloat64(s.metrics.PoolWaitTime, st.WaitDuration.Seconds(), metric.WithAttributes(pool))
		}
		return nil
	}, s.metrics.PoolConns, s.metrics.PoolWaitTime)
	if err == nil {
		s.unregister = reg.Unregister
	}
}

// TurnStats implements store.StatsReader. It reads the queue as the worker role,
// across accounts, with one statement over the partial claim index.
func (s *Store) TurnStats(ctx context.Context) (store.TurnStats, error) {
	var queued, running int
	var oldest float64
	err := s.workerDB.QueryRowContext(ctx, `
		SELECT count(*) FILTER (WHERE status = 'ENQUEUED' OR (status = 'CLAIMED' AND lease_until < now())),
		       count(*) FILTER (WHERE status = 'CLAIMED' AND lease_until >= now()),
		       COALESCE(EXTRACT(EPOCH FROM now() - min(created_at) FILTER (WHERE status = 'ENQUEUED' OR (status = 'CLAIMED' AND lease_until < now()))), 0)
		FROM robotelos_agent_turns WHERE status IN ('ENQUEUED', 'CLAIMED')`).Scan(&queued, &running, &oldest)
	if err != nil {
		return store.TurnStats{}, err
	}
	return store.TurnStats{Queued: queued, Running: running, OldestQueued: time.Duration(oldest * float64(time.Second))}, nil
}

var _ store.StatsReader = (*Store)(nil)
