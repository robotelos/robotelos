// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// Reminders is the provider of reminder.create. It honours the idempotency key of the call:
// the reminder is named by the key, so a repeated attempt finds the reminder that exists, and
// Lookup answers from the key alone.
type Reminders struct {
	db  *sql.DB // the engine's database role
	loc *time.Location
}

var (
	_ engine.Provider = (*Reminders)(nil)
	_ engine.Sourced  = (*Reminders)(nil)
)

// NewReminders builds the provider. zone is the IANA zone in which the times of the plans are
// written; an unknown zone is refused here and not on the first call.
func NewReminders(db *sql.DB, zone string) (*Reminders, error) {
	if db == nil {
		return nil, errors.New("capabilities: the reminders need a database")
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("capabilities: the time zone %q: %w", zone, err)
	}
	return &Reminders{db: db, loc: loc}, nil
}

// Source implements engine.Sourced: the reminders are Robotelos's own.
func (r *Reminders) Source() string { return "robotelos" }

type reminderInput struct {
	Text string `json:"text"`
	At   string `json:"at"`
}

// row is what one call writes.
type row struct {
	id, account, text, zone string
	at                      time.Time
}

// prepare checks a call against the contract and turns it into the row it writes. It is pure:
// the same call always gives the same row, the id named by the idempotency key.
func prepare(c engine.Call, loc *time.Location) (row, error) {
	def, _ := Registry().Lookup(ReminderCreate)
	if issues := inputschema.Validate(def.InputSchema, c.Input); len(issues) > 0 {
		return row{}, fmt.Errorf("capabilities: the input of %s breaks its contract: %v", ReminderCreate, issues)
	}
	var in reminderInput
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return row{}, fmt.Errorf("capabilities: read the input: %w", err)
	}
	at, err := time.ParseInLocation("2006-01-02T15:04:05", in.At, loc)
	if err != nil {
		return row{}, fmt.Errorf("capabilities: the time of the reminder: %w", err)
	}
	if c.AccountID == "" || c.IdempotencyKey == "" {
		return row{}, errors.New("capabilities: a reminder needs the account and the idempotency key of the call")
	}
	return row{id: reminderID(c.IdempotencyKey), account: c.AccountID, text: in.Text, zone: loc.String(), at: at.UTC()}, nil
}

// Invoke implements engine.Provider.
func (r *Reminders) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	rw, err := prepare(c, r.loc)
	if err != nil {
		return nil, err
	}
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO robotelos_reminders (reminder_id, account_id, idempotency_key, text, remind_at, zone)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (idempotency_key) DO NOTHING`,
		rw.id, rw.account, c.IdempotencyKey, rw.text, rw.at, rw.zone); err != nil {
		return nil, fmt.Errorf("capabilities: create the reminder: %w", err)
	}
	return result(rw.id), nil
}

// Lookup implements engine.Provider: has a call with this key taken effect, and with what result?
func (r *Reminders) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT reminder_id FROM robotelos_reminders WHERE idempotency_key = $1`, c.IdempotencyKey).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, false, nil
	case err != nil:
		return nil, false, fmt.Errorf("capabilities: look up the reminder: %w", err)
	}
	return result(id), true, nil
}

func reminderID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "rem_" + hex.EncodeToString(sum[:8])
}

func result(id string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"status": "created", "reminder_id": id})
	return b
}
