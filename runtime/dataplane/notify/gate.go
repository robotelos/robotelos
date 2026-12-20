// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package notify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Whether a notification may be sent now is decided when it is claimed, in the claim's transaction and on the database clock: a rule that
// is not met holds the notification until it can be, or settles it as not needed. Nothing is dropped silently, and a held notification never
// counts as an attempt.
//
// The rules belong to the destination (a person's channel): its priority among the channels of the person, a quiet window of the
// person's day, and a limit of notifications per period. They name no kind of message.

// gateVerdict is what the rules say. An empty state means that the notification may go.
type gateVerdict struct {
	state  string        // PENDING (held), SUPPRESSED (not needed), or empty
	reason string        // why
	wait   time.Duration // for a held notification: until when
}

const (
	reasonHeldQuiet = "held:quiet"
	reasonHeldLimit = "held:limit"
	// reasonWaitFallback holds a notification of a channel that comes after another; it is not folded into a digest.
	reasonWaitFallback = "wait:fallback"
	fallbackPoll       = 2 * time.Second
)

func holdTx(ctx context.Context, tx *sql.Tx, id string, v gateVerdict) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE robotelos_notifications SET state = $2, reason = $3, updated_at = now(), next_attempt_at = now() + make_interval(secs => $4)
		 WHERE notification_id = $1`, id, v.state, v.reason, v.wait.Seconds())
	if err != nil {
		return fmt.Errorf("notify: hold %s: %w", id, err)
	}
	return nil
}

// gate applies the rules of the destination of c to a notification that has not been sent.
func (n *Notifications) gate(ctx context.Context, tx *sql.Tx, c claimed) (gateVerdict, error) {
	var principal string
	var priority int
	var quietFrom, quietUntil, local sql.NullFloat64 // seconds since midnight
	var maxPer, period sql.NullInt64
	err := tx.QueryRowContext(ctx, `
		SELECT principal_id, priority, EXTRACT(epoch FROM quiet_from), EXTRACT(epoch FROM quiet_until),
		       EXTRACT(epoch FROM (now() AT TIME ZONE zone)::time), max_per_period, period_seconds
		  FROM robotelos_notification_destinations WHERE destination_id = $1`, c.destination).
		Scan(&principal, &priority, &quietFrom, &quietUntil, &local, &maxPer, &period)
	if err != nil {
		return gateVerdict{}, fmt.Errorf("proactive: read the rules of %s: %w", c.destination, err)
	}

	// A channel that comes after another is used only if the ones before it did not deliver: what may have been delivered
	// (SENT, UNKNOWN) or that somebody read (SUPPRESSED) makes this one not needed, and what is still on its way is waited for.
	if priority > 0 {
		rows, err := tx.QueryContext(ctx, `
			SELECT o.state, o.reason, EXTRACT(epoch FROM (o.next_attempt_at - now())) FROM robotelos_notifications o JOIN robotelos_notification_destinations od USING (destination_id)
			 WHERE o.event_id = $1 AND od.principal_id = $2 AND od.priority < $3 AND o.notification_id <> $4`, c.event, principal, priority, c.id)
		if err != nil {
			return gateVerdict{}, fmt.Errorf("proactive: read the channels before %s: %w", c.id, err)
		}
		var delivered, onItsWay bool
		wait := fallbackPoll
		for rows.Next() {
			var st string
			var why sql.NullString
			var due float64
			if err := rows.Scan(&st, &why, &due); err != nil {
				_ = rows.Close()
				return gateVerdict{}, err
			}
			switch st {
			case StateSent, StateUnknown:
				delivered = true
			case StateSuppressed:
				// Read by somebody, or delivered by another channel: delivered. Folded into a digest is not: the notification that covers it is
				// the one that delivers.
				delivered = delivered || why.String != "digested"
			case StatePending, StateDispatching:
				onItsWay = true
				if d := time.Duration(due * float64(time.Second)); st == StatePending && d > wait {
					wait = min(d, 5*time.Minute) // what the earlier channel waits for (a quiet window) is waited for here, not polled
				}
			}
		}
		if err := rows.Close(); err != nil {
			return gateVerdict{}, err
		}
		switch {
		case delivered:
			return gateVerdict{state: StateSuppressed, reason: "delivered_elsewhere"}, nil
		case onItsWay:
			return gateVerdict{state: StatePending, reason: reasonWaitFallback, wait: wait}, nil
		}
	}

	// Quiet hours: a window of the person's day, which may pass midnight. Held until it ends.
	if quietFrom.Valid && quietUntil.Valid {
		from, until, t := quietFrom.Float64, quietUntil.Float64, local.Float64
		inQuiet := (from <= until && t >= from && t < until) || (from > until && (t >= from || t < until))
		if inQuiet {
			left := until - t
			if left <= 0 {
				left += 86400
			}
			return gateVerdict{state: StatePending, reason: reasonHeldQuiet, wait: time.Duration(left*float64(time.Second)) + time.Second}, nil
		}
	}

	// A limit per period: counted from what was sent, or may have been, in the period. Held until the oldest of them leaves it.
	if maxPer.Valid && period.Valid {
		var inPeriod int64
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM robotelos_notifications
			 WHERE destination_id = $1 AND (state IN ('SENT', 'DISPATCHING', 'UNKNOWN') OR (state = 'PENDING' AND reason = 'retry')) AND notification_id <> $3 AND dispatched_at > now() - make_interval(secs => $2)`,
			c.destination, period.Int64, c.id).Scan(&inPeriod); err != nil {
			return gateVerdict{}, fmt.Errorf("proactive: count the notifications of %s: %w", c.destination, err)
		}
		if inPeriod >= maxPer.Int64 {
			// Room is made when inPeriod-max+1 of them have left the period: the one at that place, oldest first, is the last to wait for.
			var left sql.NullFloat64
			err := tx.QueryRowContext(ctx, `
				SELECT EXTRACT(epoch FROM (dispatched_at + make_interval(secs => $2) - now())) FROM robotelos_notifications
				 WHERE destination_id = $1 AND (state IN ('SENT', 'DISPATCHING', 'UNKNOWN') OR (state = 'PENDING' AND reason = 'retry')) AND notification_id <> $4 AND dispatched_at > now() - make_interval(secs => $2)
				 ORDER BY dispatched_at OFFSET $3 LIMIT 1`, c.destination, period.Int64, inPeriod-maxPer.Int64, c.id).Scan(&left)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return gateVerdict{}, fmt.Errorf("proactive: find the end of the period of %s: %w", c.destination, err)
			}
			wait := time.Second
			if left.Valid {
				wait = time.Duration(left.Float64*float64(time.Second)) + time.Second
			}
			return gateVerdict{state: StatePending, reason: reasonHeldLimit, wait: max(wait, time.Second)}, nil
		}
	}

	return gateVerdict{}, nil
}

// foldHeld settles what was held for the same destination about the same conversation as covered by a notification that was sent: a notification
// names a message and holds no text, so the one that reached the person says that there is something to read, whatever the message. It is
// done after the send, not before: a send that fails covers nothing.
func (n *Notifications) foldHeld(ctx context.Context, c claimed) error {
	if _, err := n.DB.ExecContext(ctx, `
		UPDATE robotelos_notifications SET state = 'SUPPRESSED', reason = 'digested', updated_at = now()
		 WHERE destination_id = $1 AND conversation_id = $2 AND notification_id <> $3 AND state = 'PENDING' AND reason LIKE 'held:%'`,
		c.destination, c.conversation, c.id); err != nil {
		return fmt.Errorf("proactive: fold the held notifications into %s: %w", c.id, err)
	}
	return nil
}
