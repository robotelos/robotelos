// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package pgfixtures is the MCP mock's fixture table, event state and lost-answer store in the control database
// (issue #296): the tables mcp_mock_fixtures, mcp_mock_events and mcp_mock_lost_answers, read and written as the
// role robotelos_mcpmock. A Store serves one account and is a mcpmock.Fixtures, mcpmock.EffectObserver,
// mcpmock.ToolValidator and mcpmock.AnswerStore, so mcpmock.FixtureHandler serves it as it serves MemoryFixtures.
//
// Differences from the in-memory fixtures:
//   - Inputs are compared as jsonb, so 1, 1.0 and 1e0 are the same input here (MemoryFixtures keeps numbers as
//     written), for fixtures, events and the "same request" rule of a lost answer alike. jsonb refuses a NUL
//     character in a string, so such a call fails with a protocol error.
//   - The event state (calls, fired_at) and the lost answers live in the database: they survive a restart of the
//     mock, and two mocks of one account share them. Advance does not exist; an event fires after its calls only.
//   - A replay waits until the owner of the key called Dropped, or until the claim is older than the lease (by the
//     database clock). The lease recovers a key whose owner crashed, failed its Dropped or never learned that its
//     Claim succeeded; the replay then answers with the stored answer without an effect.
//   - Claim and ObserveEffect errors after a statement was sent are ambiguous (the statement may have committed);
//     they are reported and never retried. A key deleted by a test reset is claimed again by the next call.
//
// The tools are read once at start (Tools): a tool seeded later needs a restart of the mock. Seeding is SQL only
// for now; there is no UI or CLI for the tables yet.
package pgfixtures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/mcpmock"
)

// MockRole is the group role a login of the mock must be a member of.
const MockRole = "robotelos_mcpmock"

// Default timings of a Store.
const (
	DefaultLease          = 30 * time.Second
	DefaultPollInterval   = 50 * time.Millisecond
	DefaultObserveTimeout = 5 * time.Second
	DefaultDroppedTimeout = 5 * time.Second
)

// Querier is what a Store needs of the database; *pgxpool.Pool satisfies it.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Store is the database-backed fixtures of one account. It holds no state of its own besides its settings, so one
// Store may serve several handlers, and a rebuilt Store continues where the last one stopped.
type Store struct {
	db             Querier
	account        string
	lease          time.Duration
	poll           time.Duration
	observeTimeout time.Duration
	droppedTimeout time.Duration
	events         []mcpmock.Event
}

// Option changes a setting of a Store.
type Option func(*Store)

// WithLease sets how old an undropped claim must be (by the database clock) before a replay answers anyway.
func WithLease(d time.Duration) Option { return func(s *Store) { s.lease = d } }

// WithPollInterval sets how often a replay looks again while the owner of its key is not done.
func WithPollInterval(d time.Duration) Option { return func(s *Store) { s.poll = d } }

// WithObserveTimeout bounds the statement that counts an effect towards the events. Keep it well below the lease,
// so an owner's effect is decided before a replay may answer.
func WithObserveTimeout(d time.Duration) Option { return func(s *Store) { s.observeTimeout = d } }

// WithDroppedTimeout bounds the statement that releases a key; the server runs Dropped without cancellation.
func WithDroppedTimeout(d time.Duration) Option { return func(s *Store) { s.droppedTimeout = d } }

// New returns the Store of the account. It refuses an account that is not a UUID, a connection whose
// robotelos.account_id is another account (or none), and events that mcpmock.NewEventFixtures refuses (an event
// declared twice, a tool flipped twice, a cycle, an invalid behaviour); the event rules are checked by mcpmock and
// not repeated here.
func New(ctx context.Context, db Querier, account string, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("pgfixtures: the database is nil")
	}
	if _, err := uuid.Parse(account); err != nil {
		return nil, fmt.Errorf("pgfixtures: the account %q is not a UUID", account)
	}
	s := &Store{
		db: db, account: account, lease: DefaultLease, poll: DefaultPollInterval,
		observeTimeout: DefaultObserveTimeout, droppedTimeout: DefaultDroppedTimeout,
	}
	for _, o := range opts {
		o(s)
	}
	if s.lease <= 0 || s.poll <= 0 || s.observeTimeout <= 0 || s.droppedTimeout <= 0 {
		return nil, errors.New("pgfixtures: the lease, the poll interval and the timeouts must be positive")
	}
	var same bool
	if err := db.QueryRow(ctx, `SELECT robotelos_account_id() IS NOT DISTINCT FROM $1::uuid`, account).Scan(&same); err != nil {
		return nil, fmt.Errorf("pgfixtures: read the account of the connection: %w", err)
	}
	if !same {
		return nil, fmt.Errorf("pgfixtures: the connection is not scoped to the account %s (set robotelos.account_id, see PoolConfig)", account)
	}
	events, err := s.loadEvents(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := mcpmock.NewEventFixtures(&mcpmock.MemoryFixtures{}, events); err != nil {
		return nil, fmt.Errorf("pgfixtures: events of the account: %w", err)
	}
	s.events = events
	return s, nil
}

type eventRow struct {
	Name       string          `json:"name"`
	Tool       string          `json:"tool"`
	Input      json.RawMessage `json:"input"`
	AfterCalls int             `json:"after_calls"`
	Flips      string          `json:"flips"`
	ToBehavior string          `json:"to_behavior"`
	ToText     string          `json:"to_text"`
	ToIsError  bool            `json:"to_is_error"`
}

func (s *Store) loadEvents(ctx context.Context) ([]mcpmock.Event, error) {
	var raw []byte
	err := s.db.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('name', name, 'tool', tool, 'input', input,
		'after_calls', after_calls, 'flips', flips, 'to_behavior', to_behavior, 'to_text', to_text, 'to_is_error', to_is_error)
		ORDER BY name), '[]'::jsonb) FROM mcp_mock_events WHERE account_id = $1::uuid`, s.account).Scan(&raw)
	if err != nil {
		return nil, fmt.Errorf("pgfixtures: read the events: %w", err)
	}
	var rows []eventRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("pgfixtures: decode the events: %w", err)
	}
	events := make([]mcpmock.Event, 0, len(rows))
	for _, r := range rows {
		input := r.Input
		if string(input) == "null" { // SQL NULL: the event counts calls with any input
			input = nil
		}
		events = append(events, mcpmock.Event{
			Name: r.Name, Tool: r.Tool, Input: input, AfterCalls: r.AfterCalls, Flips: r.Flips,
			To: mcpmock.Fixture{Behavior: mcpmock.Behavior(r.ToBehavior), Text: r.ToText, IsError: r.ToIsError},
		})
	}
	return events, nil
}

// Tools returns the tool names of the account: the tools of its fixtures and the tools and flipped tools of its
// events, sorted. The binary reads them once at start, so a tool seeded later needs a restart.
func (s *Store) Tools(ctx context.Context) ([]string, error) {
	var raw []byte
	err := s.db.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(t ORDER BY t), '[]'::jsonb) FROM (
		SELECT tool AS t FROM mcp_mock_fixtures WHERE account_id = $1::uuid
		UNION SELECT tool FROM mcp_mock_events WHERE account_id = $1::uuid
		UNION SELECT flips FROM mcp_mock_events WHERE account_id = $1::uuid) tools`, s.account).Scan(&raw)
	if err != nil {
		return nil, fmt.Errorf("pgfixtures: read the tools: %w", err)
	}
	var tools []string
	if err := json.Unmarshal(raw, &tools); err != nil {
		return nil, fmt.Errorf("pgfixtures: decode the tools: %w", err)
	}
	return tools, nil
}

// ValidateTools implements mcpmock.ToolValidator: every event must name declared tools.
func (s *Store) ValidateTools(tools []string) error {
	declared := make(map[string]bool, len(tools))
	for _, t := range tools {
		declared[t] = true
	}
	for _, ev := range s.events {
		for _, name := range []string{ev.Tool, ev.Flips} {
			if !declared[name] {
				return fmt.Errorf("event %q: tool %q is not declared", ev.Name, name)
			}
		}
	}
	return nil
}

// Match implements mcpmock.Fixtures: the first fixture of the tool whose input equals the call's input as jsonb, in
// the order (position, id). When an event that flips the tool has fired, a matched call gets the event's answer
// instead; an input without a fixture stays unmatched, as in mcpmock.EventFixtures.
func (s *Store) Match(ctx context.Context, c mcpmock.Call) (mcpmock.Fixture, bool, error) {
	input, err := mcpmock.CanonicalInput(c.Input)
	if err != nil {
		return mcpmock.Fixture{}, false, fmt.Errorf("pgfixtures: input of tool %q: %w", c.Tool, err)
	}
	var (
		behavior, text string
		isError        bool
		toBehavior     *string
		toText         *string
		toIsError      *bool
	)
	err = s.db.QueryRow(ctx, `SELECT f.behavior, f.result_text, f.is_error, e.to_behavior, e.to_text, e.to_is_error
		FROM mcp_mock_fixtures f
		LEFT JOIN mcp_mock_events e ON e.account_id = f.account_id AND e.flips = f.tool AND e.fired_at IS NOT NULL
		WHERE f.account_id = $1::uuid AND f.tool = $2 AND f.input = $3::jsonb
		ORDER BY f.position, f.id LIMIT 1`, s.account, c.Tool, string(input)).
		Scan(&behavior, &text, &isError, &toBehavior, &toText, &toIsError)
	if errors.Is(err, pgx.ErrNoRows) {
		return mcpmock.Fixture{}, false, nil
	}
	if err != nil {
		return mcpmock.Fixture{}, false, fmt.Errorf("pgfixtures: match tool %q: %w", c.Tool, err)
	}
	if toBehavior != nil {
		f := mcpmock.Fixture{Behavior: mcpmock.Behavior(*toBehavior)}
		if toText != nil {
			f.Text = *toText
		}
		if toIsError != nil {
			f.IsError = *toIsError
		}
		return f, true, nil
	}
	return mcpmock.Fixture{Behavior: mcpmock.Behavior(behavior), Text: text, IsError: isError}, true, nil
}

// ObserveEffect implements mcpmock.EffectObserver: in one statement, the call counts towards every unfired event of
// its tool that fires after calls and whose input is any (SQL NULL) or the call's input, and an event that reached
// its count fires. The statement is bounded by the observe timeout. An error after the statement was sent is
// ambiguous (the count may have been written) and is not retried.
func (s *Store) ObserveEffect(ctx context.Context, c mcpmock.Call) error {
	input, err := mcpmock.CanonicalInput(c.Input)
	if err != nil {
		return fmt.Errorf("pgfixtures: input of tool %q: %w", c.Tool, err)
	}
	ctx, cancel := context.WithTimeout(ctx, s.observeTimeout)
	defer cancel()
	if _, err := s.db.Exec(ctx, `UPDATE mcp_mock_events
		SET calls = calls + 1, fired_at = CASE WHEN calls + 1 >= after_calls THEN now() END
		WHERE account_id = $1::uuid AND tool = $2 AND fired_at IS NULL AND after_calls > 0
		AND (input IS NULL OR input = $3::jsonb)`, s.account, c.Tool, string(input)); err != nil {
		return fmt.Errorf("pgfixtures: count the effect of tool %q (it may have been counted): %w", c.Tool, err)
	}
	return nil
}

// Lookup implements mcpmock.AnswerStore: NotStored when the key has no row, Mismatch when the row is of another tool
// or input (jsonb equality), and Replay once the owner dropped the key or the lease ran out.
func (s *Store) Lookup(ctx context.Context, c mcpmock.Call, canonicalInput string) (mcpmock.StoredAnswer, mcpmock.ClaimResult, error) {
	return s.await(ctx, c, canonicalInput)
}

// maxClaimRounds bounds how often Claim inserts again after the row it found was deleted under it.
const maxClaimRounds = 3

// Claim implements mcpmock.AnswerStore: the call that inserts the key's row is the Owner; another finds the row and
// waits as Lookup does. When the row it found is deleted (a test reset) before it was read, it inserts again. An
// error after the insert was sent is ambiguous: the key may be claimed without an owner, and the lease recovers it.
func (s *Store) Claim(ctx context.Context, c mcpmock.Call, canonicalInput string, a mcpmock.StoredAnswer) (mcpmock.StoredAnswer, mcpmock.ClaimResult, error) {
	if a.StructuredContent != nil {
		return mcpmock.StoredAnswer{}, 0, errors.New("pgfixtures: the database keeps no structured content of a lost answer")
	}
	for range maxClaimRounds {
		var inserted bool
		err := s.db.QueryRow(ctx, `INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error)
			VALUES ($1::uuid, $2, $3, $4::jsonb, $5, $6)
			ON CONFLICT (account_id, idempotency_key) DO NOTHING RETURNING true`,
			s.account, c.Key, c.Tool, canonicalInput, a.Text, a.IsError).Scan(&inserted)
		switch {
		case err == nil:
			return a, mcpmock.Owner, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return mcpmock.StoredAnswer{}, 0, fmt.Errorf("pgfixtures: claim the key (it may have been claimed): %w", err)
		}
		stored, r, err := s.await(ctx, c, canonicalInput)
		if err != nil || r != mcpmock.NotStored {
			return stored, r, err
		}
	}
	return mcpmock.StoredAnswer{}, 0, errors.New("pgfixtures: claim the key: its row was deleted while it was claimed, again and again")
}

// await reads the key's row until it can answer: NotStored, Mismatch, or Replay once dropped_at is set or the claim
// is older than the lease by the database clock. It polls and honours ctx.
func (s *Store) await(ctx context.Context, c mcpmock.Call, canonicalInput string) (mcpmock.StoredAnswer, mcpmock.ClaimResult, error) {
	for {
		var (
			same, isError, released bool
			text                    string
		)
		err := s.db.QueryRow(ctx, `SELECT tool = $3 AND input = $4::jsonb, result_text, is_error,
			dropped_at IS NOT NULL OR now() - created_at >= $5::bigint * interval '1 microsecond'
			FROM mcp_mock_lost_answers WHERE account_id = $1::uuid AND idempotency_key = $2`,
			s.account, c.Key, c.Tool, canonicalInput, s.lease.Microseconds()).Scan(&same, &text, &isError, &released)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return mcpmock.StoredAnswer{}, mcpmock.NotStored, nil
		case err != nil:
			return mcpmock.StoredAnswer{}, 0, fmt.Errorf("pgfixtures: read the key: %w", err)
		case !same:
			return mcpmock.StoredAnswer{}, mcpmock.Mismatch, nil
		case released:
			return mcpmock.StoredAnswer{Tool: c.Tool, Input: canonicalInput, Text: text, IsError: isError}, mcpmock.Replay, nil
		}
		timer := time.NewTimer(s.poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return mcpmock.StoredAnswer{}, 0, fmt.Errorf("pgfixtures: waiting for the owner of the key: %w", ctx.Err())
		case <-timer.C:
		}
	}
}

// Dropped implements mcpmock.AnswerStore: it sets dropped_at of the key once, so replays answer. It runs under its
// own timeout because the server calls it without cancellation. A key that is already dropped or was deleted is no
// error.
func (s *Store) Dropped(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, s.droppedTimeout)
	defer cancel()
	if _, err := s.db.Exec(ctx, `UPDATE mcp_mock_lost_answers SET dropped_at = now()
		WHERE account_id = $1::uuid AND idempotency_key = $2 AND dropped_at IS NULL`, s.account, key); err != nil {
		return fmt.Errorf("pgfixtures: release the key: %w", err)
	}
	return nil
}
