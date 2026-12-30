// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package usagestore is public so that the fleet agent, a separate module, can use it, as it uses releasestore. It is the data
// plane's side of tenant usage (ADR 0041): a Writer records one row per model call in the data
// database, and a Reader hands the rows that were not yet reported to the control plane and marks
// them reported one by one. A row holds counts and identifiers, never a prompt, an answer or a fact.
// Neither side knows a control plane table.
package usagestore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The traffic classes of a call, set from the run's origin. The database refuses any other value.
const (
	TrafficLive           = "live"
	TrafficControlPlane   = "control_plane"
	TrafficEvaluation     = "evaluation"
	TrafficTestPlayground = "test_playground"
	TrafficTestAutomation = "test_automation"
	TrafficTestWorkflow   = "test_workflow"
)

// The environments a row may name. A process that serves no tenant environment (a local run) states none.
const (
	EnvDev  = "dev"
	EnvStg  = "stg"
	EnvProd = "prod"
)

// The outcomes of a call. A failed call has zero tokens; an unmetered call is one whose provider
// stated no usage.
const (
	StatusOK        = "ok"
	StatusFailed    = "failed"
	StatusUnmetered = "unmetered"
)

// MaxBatch is the largest number of rows Unreported returns.
const MaxBatch = 1000

// Row is one model call. SourceKey is its identity (turn, attempt and ordinal of the call in the
// attempt): writing the same call twice stores it once. It is also the event id sent to the meter.
type Row struct {
	SourceKey      string
	AccountID      string
	OccurredAt     time.Time
	ConversationID string
	TurnID         string
	Attempt        int
	AgentID        string
	// MemberID is the user who drove the call, when known.
	MemberID          string
	Provider          string
	Model             string
	InputTokens       int64
	OutputTokens      int64
	CachedInputTokens int64
	ReasoningTokens   int64
	TrafficClass      string
	Status            string
	// Environment is the environment (dev, stg or prod) of the process that made the call; empty when it is not known.
	Environment string
	// VoiceSeconds is the length of a finished voice call. A row with seconds is a voice call and carries no tokens; every other
	// row is a model call.
	VoiceSeconds int64
}

// The provider and the model of the row of a voice call.
const (
	ProviderVoice = "robotelos"
	ModelVoice    = "voice-call"
)

// IsVoice says whether the row is a voice call.
func (r Row) IsVoice() bool { return r.VoiceSeconds > 0 }

func (r Row) validate() error {
	switch {
	case r.SourceKey == "":
		return errors.New("a usage row needs a source key")
	case r.AccountID == "":
		return errors.New("a usage row needs an account")
	case r.OccurredAt.IsZero():
		return errors.New("a usage row needs the time of the call")
	case r.Provider == "" || r.Model == "":
		return errors.New("a usage row needs a provider and a model")
	case r.VoiceSeconds < 0:
		return errors.New("the seconds of a voice call cannot be negative")
	case r.VoiceSeconds > 0 && (r.InputTokens != 0 || r.OutputTokens != 0 || r.CachedInputTokens != 0 || r.ReasoningTokens != 0):
		return errors.New("a voice call is a row of seconds and carries no tokens")
	}
	switch r.Environment {
	case "", EnvDev, EnvStg, EnvProd:
	default:
		return fmt.Errorf("a usage row names the environment dev, stg or prod, not %q", r.Environment)
	}
	return nil
}

// Writer records usage rows. Connect it as robotelos_app, robotelos_engine or robotelos_voice.
type Writer struct{ pool *pgxpool.Pool }

// NewWriter returns a Writer over a pool connected as a platform role.
func NewWriter(pool *pgxpool.Pool) (*Writer, error) {
	if pool == nil {
		return nil, errors.New("a data database pool is required")
	}
	return &Writer{pool: pool}, nil
}

// Insert stores the row and reports whether it was new. A row with a source key that is already
// stored is left as it is and is not an error: a retry of the same call writes once.
func (w *Writer) Insert(ctx context.Context, r Row) (bool, error) {
	if err := r.validate(); err != nil {
		return false, err
	}
	inserted := false
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		// Row level security of the application role compares the row's account with this setting.
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, r.AccountID); err != nil {
			return fmt.Errorf("bind the session to the account: %w", err)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO robotelos_usage_events
			(source_key, account_id, occurred_at, conversation_id, turn_id, attempt, agent_id, member_id, provider, model,
			 input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, traffic_class, status, environment, voice_seconds)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
			ON CONFLICT DO NOTHING`,
			r.SourceKey, r.AccountID, r.OccurredAt, r.ConversationID, r.TurnID, r.Attempt, r.AgentID, r.MemberID, r.Provider, r.Model,
			r.InputTokens, r.OutputTokens, r.CachedInputTokens, r.ReasoningTokens, r.TrafficClass, r.Status, r.Environment, r.VoiceSeconds)
		if err != nil {
			return fmt.Errorf("insert the usage row: %w", err)
		}
		inserted = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("record usage %q: %w", r.SourceKey, err)
	}
	return inserted, nil
}

// Reader hands out rows to report. Connect it as robotelos_usage_reader.
type Reader struct{ pool *pgxpool.Pool }

// NewReader returns a Reader over a pool connected as the usage reader role.
func NewReader(pool *pgxpool.Pool) (*Reader, error) {
	if pool == nil {
		return nil, errors.New("a data database pool is required")
	}
	return &Reader{pool: pool}, nil
}

// Unreported returns up to limit rows that were not marked reported, oldest first, of every account.
func (rd *Reader) Unreported(ctx context.Context, limit int) ([]Row, error) {
	if limit < 1 || limit > MaxBatch {
		return nil, fmt.Errorf("the batch size is 1 to %d, not %d", MaxBatch, limit)
	}
	rows, err := rd.pool.Query(ctx, `SELECT source_key, account_id, occurred_at, conversation_id, turn_id, attempt, agent_id, member_id,
			provider, model, input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, traffic_class, status, environment, voice_seconds
		FROM robotelos_usage_events WHERE reported_at IS NULL ORDER BY occurred_at, source_key LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("read unreported usage: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Row, error) {
		var u Row
		err := r.Scan(&u.SourceKey, &u.AccountID, &u.OccurredAt, &u.ConversationID, &u.TurnID, &u.Attempt, &u.AgentID, &u.MemberID,
			&u.Provider, &u.Model, &u.InputTokens, &u.OutputTokens, &u.CachedInputTokens, &u.ReasoningTokens, &u.TrafficClass, &u.Status, &u.Environment, &u.VoiceSeconds)
		u.OccurredAt = u.OccurredAt.UTC()
		return u, err
	})
	if err != nil {
		return nil, fmt.Errorf("read unreported usage: %w", err)
	}
	return out, nil
}

// MarkReported marks the rows with these source keys reported, once the control plane has committed
// them, and returns how many it changed. A key that is unknown or already marked changes nothing, so
// a repeated acknowledgement is harmless. Rows are marked one by one, never by a cursor: ids commit
// out of order, and a cursor would skip a row that committed late.
func (rd *Reader) MarkReported(ctx context.Context, sourceKeys []string) (int64, error) {
	if len(sourceKeys) == 0 {
		return 0, nil
	}
	tag, err := rd.pool.Exec(ctx, `UPDATE robotelos_usage_events SET reported_at = now()
		WHERE source_key = ANY($1) AND reported_at IS NULL`, sourceKeys)
	if err != nil {
		return 0, fmt.Errorf("mark usage reported: %w", err)
	}
	return tag.RowsAffected(), nil
}
