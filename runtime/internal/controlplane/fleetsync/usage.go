// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

var usageRefused, usageGaps, usageReceived = usageInstruments(otel.GetMeterProvider())

func usageInstruments(mp metric.MeterProvider) (refused, gaps, received metric.Int64Counter) {
	m := mp.Meter("github.com/robotelos/robotelos/runtime/controlplane/fleetsync")
	refused, _ = m.Int64Counter("robotelos.usage.report.refused", metric.WithDescription("Usage rows a fleet reported that the control plane refused (an account the fleet does not serve, or a row that is not valid)"), metric.WithUnit("{row}"))
	gaps, _ = m.Int64Counter("robotelos.usage.report.gaps", metric.WithDescription("Batches of usage rows missing from the numbering of an agent run"), metric.WithUnit("{batch}"))
	received, _ = m.Int64Counter("robotelos.usage.received", metric.WithDescription("Usage rows stored in the inbox"), metric.WithUnit("{row}"))
	return refused, gaps, received
}

// CreateInstruments creates the usage instruments and records nothing: the check of the dashboards reads their names from it.
func CreateInstruments(mp metric.MeterProvider) { usageInstruments(mp) }

var (
	usageClasses  = map[string]bool{"live": true, "control_plane": true, "evaluation": true, "test_playground": true, "test_automation": true, "test_workflow": true}
	usageStatuses = map[string]bool{"ok": true, "failed": true, "unmetered": true}
	// usageEnvironments are the environments a row may name; empty is a row of a process that states none.
	usageEnvironments = map[string]bool{"": true, "dev": true, "stg": true, "prod": true}
)

// MaxUsageBatch is the most rows one report may carry.
const MaxUsageBatch = 1000

// ReportUsage stores the usage rows a fleet reports and returns the source keys the control plane now holds, rows it
// already held included. A row of an account the fleet was not granted, or a row that is not valid, is refused and counted;
// it is not returned as committed but listed as refused, so the agent keeps it and gives up after repeated refusals. The rows are stored in one transaction, and a row already
// stored changes nothing: a repeated or reordered batch is harmless. The batch number of an epoch is recorded so that a
// gap shows; it decides nothing.
func (c *Coordinator) ReportUsage(ctx context.Context, fleetID, epoch string, seq int64, rows []fleet.UsageRow) (committed, refused []string, err error) {
	if epoch == "" || seq < 1 {
		return nil, nil, core.Errorf(core.ErrInvalid, "a usage report needs an epoch and a batch number of 1 or more")
	}
	if len(rows) > MaxUsageBatch {
		return nil, nil, core.Errorf(core.ErrInvalid, "a usage report carries at most %d rows", MaxUsageBatch)
	}
	err = c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		granted, err := grantedAccounts(ctx, tx, fleetID)
		if err != nil {
			return err
		}
		batch := &pgx.Batch{}
		var keys []string
		var refusedKeys []string
		for _, r := range rows {
			account, err := uuid.Parse(r.AccountID)
			if err != nil || r.SourceKey == "" || r.Provider == "" || r.Model == "" || !usageClasses[r.TrafficClass] || !usageStatuses[r.Status] || !usageEnvironments[r.Environment] ||
				r.InputTokens < 0 || r.OutputTokens < 0 || r.CachedInputTokens < 0 || r.ReasoningTokens < 0 || r.Attempt < 0 || !validVoice(r) || !granted[account] {
				refusedKeys = append(refusedKeys, r.SourceKey)
				continue
			}
			batch.Queue(`INSERT INTO usage_inbox (source_key, account_id, fleet_id, occurred_at, conversation_id, turn_id, attempt, agent_id, member_id,
					provider, model, input_tokens, output_tokens, cached_input_tokens, reasoning_tokens, traffic_class, status, environment, voice_seconds)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19) ON CONFLICT DO NOTHING`,
				r.SourceKey, account, fleetID, r.OccurredAt, r.ConversationID, r.TurnID, r.Attempt, r.AgentID, r.MemberID,
				r.Provider, r.Model, r.InputTokens, r.OutputTokens, r.CachedInputTokens, r.ReasoningTokens, r.TrafficClass, r.Status, r.Environment, r.VoiceSeconds)
			keys = append(keys, r.SourceKey)
		}
		results := tx.SendBatch(ctx, batch)
		var stored int64
		for range keys {
			tag, err := results.Exec()
			if err != nil {
				_ = results.Close()
				return fmt.Errorf("store a usage row: %w", err)
			}
			stored += tag.RowsAffected()
		}
		if err := results.Close(); err != nil {
			return fmt.Errorf("store usage rows: %w", err)
		}
		gap, err := recordBatchNumber(ctx, tx, fleetID, epoch, seq)
		if err != nil {
			return err
		}
		if gap > 0 {
			usageGaps.Add(ctx, gap)
		}
		if len(refusedKeys) > 0 {
			usageRefused.Add(ctx, int64(len(refusedKeys)))
		}
		refused = refusedKeys
		usageReceived.Add(ctx, stored)
		committed = keys
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return committed, refused, nil
}

// GetUsageLimits returns the limit state of the accounts the fleet was granted, with the time the control plane computed it. Row
// level security shows the fleet no other account. Before the first computation the time is zero and there are no limits.
func (c *Coordinator) GetUsageLimits(ctx context.Context, fleetID string) (fleet.UsageLimits, error) {
	var out fleet.UsageLimits
	err := c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		var at *time.Time
		if err := tx.QueryRow(ctx, `SELECT max(computed_at) FROM usage_limit_meta`).Scan(&at); err != nil {
			return fmt.Errorf("read the time of the limit state: %w", err)
		}
		if at == nil {
			return nil
		}
		out.ComputedAt = at.UTC()
		rows, err := tx.Query(ctx, `SELECT account_id::text, reason, blocked_members FROM usage_limit_state ORDER BY account_id`)
		if err != nil {
			return fmt.Errorf("read the limit state: %w", err)
		}
		out.Limits, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (fleet.UsageLimit, error) {
			var l fleet.UsageLimit
			err := r.Scan(&l.AccountID, &l.Reason, &l.BlockedMembers)
			return l, err
		})
		if err != nil {
			return fmt.Errorf("read the limit state: %w", err)
		}
		return nil
	})
	return out, err
}

func grantedAccounts(ctx context.Context, tx pgx.Tx, fleetID string) (map[uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, `SELECT account_id FROM fleet_account_grants WHERE fleet_id = $1`, fleetID)
	if err != nil {
		return nil, fmt.Errorf("read the accounts of the fleet: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("read the accounts of the fleet: %w", err)
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// recordBatchNumber remembers the newest batch number of the fleet's epoch and returns how many numbers it skipped. A
// number that is not newer (a repeat after a lost answer) skips none. A new epoch starts the count again.
func recordBatchNumber(ctx context.Context, tx pgx.Tx, fleetID, epoch string, seq int64) (int64, error) {
	var lastEpoch string
	var last int64
	err := tx.QueryRow(ctx, `SELECT epoch, last_seq FROM usage_report_state WHERE fleet_id = $1 FOR UPDATE`, fleetID).Scan(&lastEpoch, &last)
	var gap int64
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if _, err := tx.Exec(ctx, `INSERT INTO usage_report_state (fleet_id, epoch, last_seq) VALUES ($1, $2, $3)`, fleetID, epoch, seq); err != nil {
			return 0, fmt.Errorf("record the batch number: %w", err)
		}
		return 0, nil
	case err != nil:
		return 0, fmt.Errorf("read the batch number: %w", err)
	case lastEpoch != epoch:
		last = 0
	}
	if seq > last+1 {
		gap = seq - last - 1
	}
	if seq > last || lastEpoch != epoch {
		if _, err := tx.Exec(ctx, `UPDATE usage_report_state SET epoch = $2, last_seq = $3, gaps = gaps + $4, updated_at = now() WHERE fleet_id = $1`, fleetID, epoch, seq, gap); err != nil {
			return 0, fmt.Errorf("record the batch number: %w", err)
		}
	}
	return gap, nil
}

// validVoice says whether the seconds of a row make sense: never negative, and a voice call carries no tokens.
func validVoice(r fleet.UsageRow) bool {
	if r.VoiceSeconds < 0 {
		return false
	}
	return r.VoiceSeconds == 0 || (r.InputTokens == 0 && r.OutputTokens == 0 && r.CachedInputTokens == 0 && r.ReasoningTokens == 0)
}
