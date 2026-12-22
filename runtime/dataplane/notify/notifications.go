// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package notify tells a person, on a channel outside the client, that there is something to read in a conversation.
// A notification names a message and holds none of its text; the intent to send is stored before the send, and an
// ambiguous send is settled by the channel's own evidence, never by sending again.
package notify

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/robotelos/robotelos/protocol/server/store"
)

// TemplateUpdate is the only template of a notification today: it says that there is something to read.
// The words are the channel adapter's, in the person's language; a notification carries no text of the message.
const TemplateUpdate = "update.available"

// Notification is what a Channel is asked to send. It names a message and holds none of it, so a channel cannot show
// more than the fact that there is something to read.
type Notification struct {
	// Key is the same on every attempt for one message and one destination. A channel that honours it cannot send twice.
	Key            string
	Channel        string
	Address        string
	Template       string
	ConversationID string
	EventID        string
}

// Channel is a way to reach a person outside the client: a messaging service, a push service. It is the seam between
// Robotelos and a provider; an adapter owns the provider's protocol.
type Channel interface {
	// Send asks the provider to send. nil means the provider accepted it and returns its receipt. ErrNotSent means it
	// certainly did not. Any other error is ambiguous: the provider may have accepted it.
	Send(ctx context.Context, n Notification) (receipt string, err error)
	// Lookup asks the provider whether a send with this key took effect. ErrNoLookup means the provider cannot say.
	Lookup(ctx context.Context, key string) (receipt string, found bool, err error)
}

var (
	// ErrNotSent is the error of a Send that certainly did not reach the provider's queue.
	ErrNotSent = errors.New("proactive: the channel did not send")
	// ErrNoLookup is the error of a Lookup of a provider that has no evidence to give.
	ErrNoLookup = errors.New("proactive: the channel cannot say whether it sent")
)

// The states of a notification (robotelos_notifications.state).
const (
	StatePending     = "PENDING"
	StateDispatching = "DISPATCHING"
	StateSent        = "SENT"
	StateUnknown     = "UNKNOWN"
	StateFailed      = "FAILED"
	StateSuppressed  = "SUPPRESSED"
	StateRefused     = "REFUSED"
)

// decidedRetry says that the claim found its row taken by another notifier; nothing was decided.
const decidedRetry = "RETRY"

// Notifications plans and sends the notifications of messages that were appended while nobody was connected. It reads
// the clock of the database only.
type Notifications struct {
	// DB is the engine role.
	DB *sql.DB
	// Presence says whether somebody listens to a conversation now; a message that somebody can read is not notified.
	Presence store.Presence
	// Channels are the adapters, by the channel name of a destination. A destination of a channel without an adapter is refused.
	Channels map[string]Channel
	// MaxAttempts bounds the sends of one notification; zero takes 5.
	MaxAttempts int
	// Backoff is the wait before the second attempt, doubled for each further one; zero takes 30 seconds.
	Backoff time.Duration
	// Lease is how long a send may be in flight before the row is taken as UNKNOWN; zero takes 2 minutes.
	Lease time.Duration
	// Batch bounds one Tick; zero takes 50.
	Batch int
	// Reads says whether a person has read a message (ADR 0053): a notification for what they read, on any device, is not needed. Nil
	// checks nothing.
	Reads Reads
	// Questions says whether a message asks a question that is no longer open (ADR 0053): answered, withdrawn or expired. A
	// notification for it is not needed. Nil checks nothing.
	Questions Questions
}

// Reads is what a person has read.
type Reads interface {
	HasRead(ctx context.Context, account, conversation, principal, eventID string) (bool, error)
}

// Questions is what the agent still waits for an answer to.
type Questions interface {
	// Closed reports whether the message eventID asked a question that is no longer open. A message that asks nothing, or that it does
	// not know, is not closed.
	Closed(ctx context.Context, account, conversation, eventID string) (bool, error)
}

// NotificationKey is the stable key of the notification of one message to one destination.
func NotificationKey(eventID, destinationID string) string {
	sum := sha256.Sum256([]byte(eventID + "\x00" + destinationID))
	return "ntf_" + hex.EncodeToString(sum[:10])
}

// Plan stores the intent to notify each destination that the given people opted in to and did not revoke, about one
// message. It is idempotent: the same message and destination store one row.
func (n *Notifications) Plan(ctx context.Context, account, conversation, eventID string, principals []string) error {
	// One transaction for all the rows of the message: a channel that comes after another never finds its row before the earlier one exists.
	tx, err := n.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("proactive: begin the plan of %s: %w", eventID, err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, p := range principals {
		rows, err := tx.QueryContext(ctx, `
			SELECT destination_id FROM robotelos_notification_destinations
			 WHERE account_id = $1 AND principal_id = $2 AND opted_in_at IS NOT NULL AND revoked_at IS NULL`, account, p)
		if err != nil {
			return fmt.Errorf("proactive: read the destinations of %s: %w", p, err)
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return fmt.Errorf("proactive: read a destination: %w", err)
			}
			ids = append(ids, id)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO robotelos_notifications (notification_id, account_id, conversation_id, event_id, destination_id)
				VALUES ($1, $2, $3, $4, $5) ON CONFLICT (event_id, destination_id) DO NOTHING`,
				NotificationKey(eventID, id), account, conversation, eventID, id); err != nil {
				return fmt.Errorf("proactive: plan the notification of %s: %w", eventID, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("proactive: commit the notifications of %s: %w", eventID, err)
	}
	return nil
}

// NotifyResult counts what one Tick did, by the state the notifications reached.
type NotifyResult struct {
	Sent, Retry, Unknown, Failed, Suppressed, Refused, Held int
}

// Processed is the number of notifications the Tick decided.
func (r NotifyResult) Processed() int {
	return r.Sent + r.Retry + r.Unknown + r.Failed + r.Suppressed + r.Refused + r.Held
}

// BatchSize is the most notifications one Tick takes.
func (n *Notifications) BatchSize() int {
	_, _, _, batch := n.defaults()
	return batch
}

type claimed struct {
	id, account, conversation, event, destination, channel, address, principal string
	attempts                                                                   int
	mayBeSent                                                                  bool   // the row was DISPATCHING or UNKNOWN: a send may have happened
	decided                                                                    string // set when the claim settled the row itself: refused, held or suppressed
}

func (n *Notifications) defaults() (maxAttempts int, backoff, lease time.Duration, batch int) {
	maxAttempts, backoff, lease, batch = n.MaxAttempts, n.Backoff, n.Lease, n.Batch
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	if backoff <= 0 {
		backoff = 30 * time.Second
	}
	if lease <= 0 {
		lease = 2 * time.Minute
	}
	if batch <= 0 {
		batch = 50
	}
	return
}

// Tick takes the notifications that are due and decides each: refuse a destination that is revoked or has no adapter,
// suppress what somebody can read now, resolve what may have been sent by the channel's evidence, and send the rest.
// The intent to send is stored before the send; a row that stays DISPATCHING longer than the lease is treated as UNKNOWN.
func (n *Notifications) Tick(ctx context.Context) (NotifyResult, error) {
	var res NotifyResult
	maxAttempts, backoff, lease, batch := n.defaults()
	for range batch {
		c, ok, err := n.claim(ctx, lease)
		if err != nil {
			return res, err
		}
		if !ok {
			return res, nil
		}
		if err := n.handle(ctx, c, maxAttempts, backoff, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

// claim moves one due row to DISPATCHING in its own transaction, so that two processes never take the same row, and
// returns it with its destination as it is now.
func (n *Notifications) claim(ctx context.Context, lease time.Duration) (claimed, bool, error) {
	tx, err := n.DB.BeginTx(ctx, nil)
	if err != nil {
		return claimed{}, false, fmt.Errorf("proactive: begin the claim: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var c claimed
	var state string
	var optedIn, revoked bool
	// The destination is locked before its row, so that the claims of one destination are one after the other: a limit counts what the
	// claim before it did, and two notifiers never hold rows of one destination that wait for each other. The candidate is read without
	// a lock, the destination locked, and the row then taken (it may be gone by then: nothing is lost, the next claim finds the next).
	var candidate, candidateDest string
	err = tx.QueryRowContext(ctx, `
		SELECT n.notification_id, n.destination_id FROM robotelos_notifications n
		 WHERE (n.state = 'PENDING' AND n.next_attempt_at <= now())
		    OR (n.state IN ('DISPATCHING', 'UNKNOWN') AND n.updated_at <= now() - make_interval(secs => $1))
		 ORDER BY n.next_attempt_at, n.notification_id LIMIT 1`, lease.Seconds()).Scan(&candidate, &candidateDest)
	if errors.Is(err, sql.ErrNoRows) {
		return claimed{}, false, nil
	}
	if err != nil {
		return claimed{}, false, fmt.Errorf("proactive: find a notification to claim: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('notify/' || $1))`, candidateDest); err != nil {
		return claimed{}, false, fmt.Errorf("proactive: lock the destination %s: %w", candidateDest, err)
	}
	err = tx.QueryRowContext(ctx, `
		SELECT n.notification_id, n.account_id, n.conversation_id, n.event_id, n.destination_id, n.state, n.attempts,
		       d.channel, d.address, d.principal_id, d.opted_in_at IS NOT NULL, d.revoked_at IS NOT NULL
		  FROM robotelos_notifications n JOIN robotelos_notification_destinations d USING (destination_id)
		 WHERE ((n.state = 'PENDING' AND n.next_attempt_at <= now())
		     OR (n.state IN ('DISPATCHING', 'UNKNOWN') AND n.updated_at <= now() - make_interval(secs => $1)))
		   AND n.notification_id = $2
		 FOR UPDATE OF n SKIP LOCKED`, lease.Seconds(), candidate).
		Scan(&c.id, &c.account, &c.conversation, &c.event, &c.destination, &state, &c.attempts, &c.channel, &c.address, &c.principal, &optedIn, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return claimed{decided: decidedRetry}, true, nil // taken by another notifier meanwhile
	}
	if err != nil {
		return claimed{}, false, fmt.Errorf("proactive: claim a notification: %w", err)
	}
	c.mayBeSent = state != StatePending
	// A destination that is revoked or without an adapter is refused before anything is sent.
	switch {
	case !optedIn || revoked:
		err = setTx(ctx, tx, c.id, StateRefused, "destination", "")
	case n.Channels[c.channel] == nil:
		err = setTx(ctx, tx, c.id, StateRefused, "no_channel", "")
	default:
		var verdict gateVerdict
		why := ""
		if !c.mayBeSent {
			// What needs no notification any more is settled before the gates, so that it is never held, never counts against a limit
			// and never holds back another notification.
			if why = n.unneeded(ctx, c); why == "" {
				verdict, err = n.gate(ctx, tx, c)
			}
		}
		switch {
		case err != nil:
		case why != "":
			c.decided = StateSuppressed
			err = setTx(ctx, tx, c.id, StateSuppressed, why, "")
		case verdict.state != "":
			c.decided = verdict.state
			err = holdTx(ctx, tx, c.id, verdict)
		default:
			_, err = tx.ExecContext(ctx, `UPDATE robotelos_notifications SET state = 'DISPATCHING', attempts = attempts + 1, updated_at = now(), dispatched_at = COALESCE(dispatched_at, now()) WHERE notification_id = $1`, c.id)
			c.attempts++
		}
	}
	if err != nil {
		return claimed{}, false, fmt.Errorf("proactive: claim %s: %w", c.id, err)
	}
	if err := tx.Commit(); err != nil {
		return claimed{}, false, fmt.Errorf("proactive: commit the claim: %w", err)
	}
	if !optedIn || revoked || n.Channels[c.channel] == nil {
		return claimed{id: ""}, true, nil // decided: refused
	}
	if c.decided != "" {
		return claimed{id: "", decided: c.decided}, true, nil
	}
	return c, true, nil
}

func setTx(ctx context.Context, tx *sql.Tx, id, state, reason, receipt string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE robotelos_notifications SET state = $2, reason = NULLIF($3, ''), receipt = COALESCE(NULLIF($4, ''), receipt), updated_at = now()
		 WHERE notification_id = $1`, id, state, reason, receipt)
	if err != nil {
		return fmt.Errorf("notify: settle %s: %w", id, err)
	}
	return nil
}

// set moves a row that this process holds as DISPATCHING; a row that was changed by another process is left alone.
func (n *Notifications) set(ctx context.Context, id, state, reason, receipt string, retryIn time.Duration) error {
	_, err := n.DB.ExecContext(ctx, `
		UPDATE robotelos_notifications
		   SET state = $2, reason = NULLIF($3, ''), receipt = COALESCE(NULLIF($4, ''), receipt), updated_at = now(),
		       next_attempt_at = now() + make_interval(secs => $5)
		 WHERE notification_id = $1 AND state = 'DISPATCHING'`, id, state, reason, receipt, retryIn.Seconds())
	if err != nil {
		return fmt.Errorf("proactive: set %s to %s: %w", id, state, err)
	}
	return nil
}

func (n *Notifications) handle(ctx context.Context, c claimed, maxAttempts int, backoff time.Duration, res *NotifyResult) error {
	if c.id == "" {
		switch c.decided {
		case decidedRetry:
		case StatePending:
			res.Held++
		case StateSuppressed:
			res.Suppressed++
		default:
			res.Refused++
		}
		return nil
	}
	ch := n.Channels[c.channel]
	note := Notification{Key: c.id, Channel: c.channel, Address: c.address, Template: TemplateUpdate, ConversationID: c.conversation, EventID: c.event}
	// What may have been sent is asked of the channel before anything is sent again.
	if c.mayBeSent {
		receipt, found, err := ch.Lookup(ctx, c.id)
		switch {
		case err != nil: // ErrNoLookup, or a provider that cannot answer now
			res.Unknown++
			return n.set(ctx, c.id, StateUnknown, "no_evidence", "", 0)
		case found:
			res.Sent++
			return n.set(ctx, c.id, StateSent, "", receipt, 0)
		}
		// The provider says it never accepted this key: sending it again cannot repeat an effect.
	}
	// A message the person has read, on any device, or a question that is no longer open, needs no notification (ADR 0053). Both are
	// asked again on every attempt, so a notification held by quiet hours or a limit, or waiting for a retry, is dropped once either holds.
	if why := n.unneeded(ctx, c); why != "" {
		res.Suppressed++
		return n.set(ctx, c.id, StateSuppressed, why, "", 0)
	}
	// A message that somebody can read now needs no notification.
	if listeners, err := n.Presence.Listeners(ctx, c.account, c.conversation); err == nil && len(listeners) > 0 {
		res.Suppressed++
		return n.set(ctx, c.id, StateSuppressed, "live", "", 0)
	}
	// A consent that was revoked after the claim is seen here, before the provider is asked: nothing is sent to a person who withdrew it.
	var consent bool
	if err := n.DB.QueryRowContext(ctx, `SELECT opted_in_at IS NOT NULL AND revoked_at IS NULL FROM robotelos_notification_destinations WHERE destination_id = $1`, c.destination).Scan(&consent); err != nil {
		return fmt.Errorf("proactive: read the consent of %s: %w", c.destination, err)
	}
	if !consent {
		res.Refused++
		return n.set(ctx, c.id, StateRefused, "destination", "", 0)
	}
	receipt, err := ch.Send(ctx, note)
	switch {
	case err == nil:
		res.Sent++
		if err := n.set(ctx, c.id, StateSent, "", receipt, 0); err != nil {
			return err
		}
		return n.foldHeld(ctx, c)
	case errors.Is(err, ErrNotSent):
		if c.attempts >= maxAttempts {
			res.Failed++
			return n.set(ctx, c.id, StateFailed, "attempts", "", 0)
		}
		res.Retry++
		return n.set(ctx, c.id, StatePending, "retry", "", backoff<<(c.attempts-1))
	default:
		// The provider may have accepted it. It is not sent again until its own evidence says it did not.
		res.Unknown++
		return n.set(ctx, c.id, StateUnknown, "ambiguous", "", 0)
	}
}

// unneeded says why a notification is no longer needed (ADR 0053): "read" when its recipient has read the message on any device, "stale"
// when the message asks a question that is no longer open, "" otherwise. It is asked when the notification is claimed and again just
// before it is sent. A check that cannot answer does not stop delivery: the notification is sent, one interruption too many rather than
// one lost.
func (n *Notifications) unneeded(ctx context.Context, c claimed) string {
	if n.Reads != nil {
		read, err := n.Reads.HasRead(ctx, c.account, c.conversation, c.principal, c.event)
		if err != nil {
			slog.WarnContext(ctx, "notify: read state unknown, notifying", "notification", c.id, "err", err)
		} else if read {
			return "read"
		}
	}
	if n.Questions != nil {
		closed, err := n.Questions.Closed(ctx, c.account, c.conversation, c.event)
		if err != nil {
			slog.WarnContext(ctx, "notify: question state unknown, notifying", "notification", c.id, "err", err)
		} else if closed {
			return "stale"
		}
	}
	return ""
}
