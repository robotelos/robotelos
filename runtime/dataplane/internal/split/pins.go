// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
)

// pgPins keeps the pins in the data database, as robotelos_app: every statement is bound to one account by row level
// security.
type pgPins struct{ pool *pgxpool.Pool }

// bound runs fn in a transaction bound to the account.
func (r pgPins) bound(ctx context.Context, acct uuid.UUID, fn func(pgx.Tx) error) error {
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, acct.String()); err != nil {
			return fmt.Errorf("bind the account: %w", err)
		}
		return fn(tx)
	})
	if err != nil {
		return fmt.Errorf("transaction: %w", err)
	}
	return nil
}

const readPin = `
	SELECT p.variant, p.release_id::text, p.digest, p.generation, r.schema_version, r.artifact, coalesce(p.effective_revision, ''), p.follows
	  FROM conversation_releases p
	  JOIN compiled_releases r ON r.account_id = p.account_id AND r.release_id = p.release_id AND r.digest = p.digest
	 WHERE p.account_id = $1 AND p.conversation_id = $2 AND p.agent_id = $3 AND p.environment = $4`

func (r pgPins) Get(ctx context.Context, acct, agent uuid.UUID, env, conversation string) (Choice, bool, error) {
	var out Choice
	found := false
	err := r.bound(ctx, acct, func(tx pgx.Tx) error {
		var variant string
		err := tx.QueryRow(ctx, readPin, acct, conversation, agent, env).
			Scan(&variant, &out.Release.ReleaseID, &out.Release.Digest, &out.Release.Generation, &out.Release.SchemaVersion, &out.Release.Artifact, &out.Release.EffectiveRevision, &out.Follows)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the pin: %w", err)
		}
		found, out.Variant = true, Variant(variant)
		return nil
	})
	if err != nil || !found {
		return Choice{}, false, err
	}
	out.Release.AccountID, out.Release.AgentID, out.Release.Environment = acct.String(), agent.String(), env
	if fleet.VerifyDigest([]byte(out.Release.Artifact), out.Release.Digest) != nil {
		return Choice{}, false, fmt.Errorf("%w: release %s", releasestore.ErrDigestMismatch, out.Release.ReleaseID)
	}
	return out, true, nil
}

// pin stores the choice unless another node stored one first, and returns the stored one. The revision of the choice
// is stored with it, NULL when it has none (an empty string would break the foreign key); the first pin keeps its
// revision for good.
func (r pgPins) Put(ctx context.Context, acct, agent uuid.UUID, env, conversation string, c Choice, generation int64) (Choice, error) {
	inserted := false
	err := r.bound(ctx, acct, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant, effective_revision, follows)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10)
			ON CONFLICT (account_id, conversation_id, agent_id, environment) DO NOTHING`,
			acct, conversation, agent, env, c.Release.ReleaseID, c.Release.Digest, generation, string(c.Variant), c.Release.EffectiveRevision, c.Follows)
		if err != nil {
			return fmt.Errorf("pin the release: %w", err)
		}
		inserted = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return Choice{}, err
	}
	if inserted {
		return c, nil
	}
	winner, ok, err := r.Get(ctx, acct, agent, env, conversation)
	if err != nil {
		return Choice{}, err
	}
	if !ok {
		return Choice{}, errors.New("the pin of the conversation vanished")
	}
	return winner, nil
}
