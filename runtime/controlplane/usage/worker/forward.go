// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/controlplane/usage"
)

// claimMargin is the part of a claim that no send may use: the result is recorded in it. It is longer than recordTimeout, so a
// record that starts when the send ends still finds the claim held.
const claimMargin = 15 * time.Second

// recordTimeout bounds the transaction that records a pass's result. It runs also when the pass's context was cancelled, so
// that what the meter accepted is not sent again for nothing.
const recordTimeout = 10 * time.Second

// claimDuration is how long a forwarder owns a batch: the batch call, then the events one by one in waves of the parallelism
// (the meter refused the batch), each bounded by the meter's HTTP timeout, and the margin for the record. With the defaults (500
// rows, 32 at once, 15 seconds) it is 15 s × (1 + ⌈500/32⌉) + 15 s = 270 s. The send stops at the claim's end minus the margin
// in every case, so a slower meter leaves events unsent and pending, never sent by two forwarders at once (among replicas that
// all run this code; see claimer). If the meter received such an event before the cut, the next claim sends it again with the
// same id, which the meter de-duplicates within its in-memory window.
func claimDuration(batch, parallelism int, meterTimeout time.Duration) time.Duration {
	waves := (batch + parallelism - 1) / parallelism
	return meterTimeout*time.Duration(1+waves) + claimMargin
}

// Forward sends one batch of due rows of ready customers and returns how many it recorded as forwarded. It is four steps, and
// no transaction is open while the meter is called:
//
//  1. claim: one statement marks the batch as this pass's, with a token new for this claim, until the claim's end;
//  2. rate: the rows become events, or are held when they cannot be rated;
//  3. send: the events go to the meter, bounded by the claim's end;
//  4. record: one short transaction writes the result, only to rows that still carry the token, whose claim has not ended and
//     that are not forwarded.
//
// A forwarder that dies after the send and before the record leaves its rows claimed; after the claim ends another forwarder
// sends them again with the same event ids, which the meter's dedup makes harmless.
func (w *Worker) Forward(ctx context.Context) (int, error) {
	// The catalog is read before the claim: a failure to read it must not leave rows claimed.
	catalog, err := w.currentCatalog(ctx)
	if err != nil {
		return 0, err
	}
	// The send's deadline starts before the claim's statement, whose now() starts the claim, so the send ends before the claim.
	sendCtx, cancelSend := context.WithTimeout(ctx, w.claims.duration-claimMargin)
	defer cancelSend()
	c, err := w.claims.claim(ctx, w.now())
	if err != nil || len(c.rows) == 0 {
		return 0, err
	}
	r := rate(c.rows, catalog)
	sent := w.sends.send(sendCtx, r.events)
	if sent.err != nil {
		forwardFailures.Add(ctx, int64(len(sent.unsent)))
		w.logger.Error("usage: send events", "rows", len(r.events), "unsent", len(sent.unsent), "error", sent.err)
	}
	// What the meter accepted is recorded even when the pass was cancelled during the send.
	recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancelRecord()
	o := outcome{forwarded: sent.accepted, held: r.held, unsent: sent.unsent}
	maps.Copy(o.held, sent.rejected)
	if sent.err != nil {
		o.why = sent.err.Error()
	}
	n, rerr := w.records.record(recordCtx, c.token, o)
	if rerr != nil {
		rerr = fmt.Errorf("record the forwarded rows: %w", rerr)
	}
	forwardedCount.Add(ctx, int64(n))
	return n, errors.Join(sent.err, rerr)
}

// currentCatalog reads the multipliers of the table. A worker built with its own catalog keeps it (tests); an empty table
// falls back to the default one.
func (w *Worker) currentCatalog(ctx context.Context) (*usage.Catalog, error) {
	if w.fixedCatalog {
		return w.catalog, nil
	}
	rs, err := w.pool.Query(ctx, `SELECT provider, model, num, den FROM usage_multipliers`)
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
