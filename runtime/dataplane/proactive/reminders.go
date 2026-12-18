// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package proactive holds what the system does without a message of the person: it tells them
// what they asked to be told, when it is time. It starts no run and calls no model; a message
// that is appended to a conversation is the whole effect.
package proactive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// EventPrefix starts the id of the message of a reminder. The id is the whole identity of the
// message: whoever appends it, however often, the conversation holds it once.
const EventPrefix = "reminder:"

// defaultBatch is how many due reminders one Tick takes.
const defaultBatch = 50

// Reminders delivers the reminders that are due into the conversation that asked for them.
type Reminders struct {
	// DB is the engine role: it reads the reminders of every account.
	DB *sql.DB
	// Conversations is where the message is appended, in the scope of the account of the reminder.
	Conversations store.Store
	// Batch bounds one Tick; zero takes the default.
	Batch int
	// Notify, when set, plans the notification of each message to the destinations of the people in the conversation.
	Notify *Notifications
}

// Result counts what one Tick did.
type Result struct {
	Delivered int // reminders whose message is now in their conversation and that are marked
	Refused   int // reminders whose conversation refused the message; they are not tried again
}

type due struct{ id, account, conversation, text string }

// Tick delivers the reminders that are due by the clock of the database, oldest first. It is safe
// to call from many processes at once and to repeat: the message of a reminder has a stable event
// id, so a reminder that was appended but not yet marked is marked and not appended again. An error
// ends the Tick; the reminders not yet marked are taken again by the next one.
func (r *Reminders) Tick(ctx context.Context) (Result, error) {
	batch := r.Batch
	if batch <= 0 {
		batch = defaultBatch
	}
	rows, err := r.DB.QueryContext(ctx, `
		SELECT reminder_id, account_id, conversation_id, text FROM robotelos_reminders
		 WHERE delivered_at IS NULL AND refused_at IS NULL AND conversation_id IS NOT NULL AND remind_at <= now()
		 ORDER BY remind_at, reminder_id LIMIT $1`, batch)
	if err != nil {
		return Result{}, fmt.Errorf("proactive: read the due reminders: %w", err)
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.account, &d.conversation, &d.text); err != nil {
			_ = rows.Close()
			return Result{}, fmt.Errorf("proactive: read a due reminder: %w", err)
		}
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return Result{}, fmt.Errorf("proactive: read the due reminders: %w", err)
	}
	var res Result
	for _, d := range list {
		people, err := r.post(ctx, d)
		switch {
		case err == nil:
			if r.Notify != nil {
				if err := r.Notify.Plan(ctx, d.account, d.conversation, EventPrefix+d.id, people); err != nil {
					return res, err
				}
			}
			if _, err := r.DB.ExecContext(ctx, `UPDATE robotelos_reminders SET delivered_at = now() WHERE reminder_id = $1 AND delivered_at IS NULL`, d.id); err != nil {
				return res, fmt.Errorf("proactive: mark reminder %s delivered: %w", d.id, err)
			}
			res.Delivered++
		case errors.Is(err, store.ErrNotFound), errors.Is(err, errNoAgent):
			if _, err := r.DB.ExecContext(ctx, `UPDATE robotelos_reminders SET refused_at = now() WHERE reminder_id = $1 AND refused_at IS NULL`, d.id); err != nil {
				return res, fmt.Errorf("proactive: mark reminder %s refused: %w", d.id, err)
			}
			res.Refused++
		default:
			return res, fmt.Errorf("proactive: post reminder %s: %w", d.id, err)
		}
	}
	return res, nil
}

var errNoAgent = errors.New("the conversation has no agent to speak")

// post appends the message of one reminder, unless the conversation holds it already. The sender is
// the agent of the conversation: a reminder is the agent keeping its word.
func (r *Reminders) post(ctx context.Context, d due) (people []string, err error) {
	eventID := EventPrefix + d.id
	err = r.Conversations.Update(store.WithAccount(ctx, d.account), d.conversation, func(tx store.Tx) error {
		var agents []string
		for id, m := range tx.Members() {
			switch {
			case m.Kind == "agent" && m.Membership == "join":
				agents = append(agents, id)
			case m.Kind == "member" && m.Membership == "join":
				people = append(people, id)
			}
		}
		if tx.HasEvent(eventID) {
			return nil // an earlier attempt appended it
		}
		if len(agents) == 0 {
			return errNoAgent
		}
		slices.Sort(agents)
		sender := agents[0]
		content, err := json.Marshal(protocol.MessageContent{
			Parts: []protocol.Part{protocol.TextPart(d.text)},
			Agent: &protocol.AgentRef{AgentID: tx.Members()[sender].AgentID},
		})
		if err != nil {
			return fmt.Errorf("encode the reminder: %w", err)
		}
		_, err = tx.Append("", "", []protocol.Event{{
			EventID: eventID, ConversationID: d.conversation, Type: protocol.TypeMessage, Sender: sender,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Content: content,
		}})
		return err
	})
	return people, err
}

// DefaultInterval is how often Run looks for due reminders.
const DefaultInterval = 5 * time.Second

// Run calls Tick every interval until ctx ends. A Tick that fails is tried again at the next one; the
// failures are given to onError, which may be nil. It returns ctx's error.
func (r *Reminders) Run(ctx context.Context, interval time.Duration, onError func(error)) error {
	if interval <= 0 {
		interval = DefaultInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := r.Tick(ctx); err != nil && ctx.Err() == nil && onError != nil {
			onError(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}
