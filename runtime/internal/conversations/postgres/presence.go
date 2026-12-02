// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol/server/store"
)

// Presence is the PostgreSQL store.Presence (migration 20261114120000, table
// robotelos_presence). Every statement runs in a transaction that first sets the account, so
// row level security separates tenants exactly as for conversations. The protocol server
// connects as robotelos_app and may write; the engine connects as robotelos_engine and may only
// read.
type Presence struct{ db *sql.DB }

var _ store.Presence = (*Presence)(nil)

// NewPresence returns a Presence on a pool.
func NewPresence(db *sql.DB) *Presence { return &Presence{db: db} }

func (p *Presence) tx(ctx context.Context, account string, fn func(tx *sql.Tx) error) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("presence: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setAccount(ctx, tx, account); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("presence: commit: %w", err)
	}
	return nil
}

// Touch implements store.Presence. Rows of the same conversation whose lease ran out are
// removed on the way, so the table does not collect rows of crashed servers.
func (p *Presence) Touch(ctx context.Context, l store.Listener, lease time.Duration) error {
	return p.tx(ctx, l.AccountID, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM robotelos_presence WHERE conversation_id = $1 AND lease_until < now()`, l.ConversationID); err != nil {
			return fmt.Errorf("presence: remove expired: %w", err)
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_presence (conversation_id, connection_id, account_id, client_kind, ephemeral, lease_until)
			VALUES ($1, $2, $3, $4, $5, now() + make_interval(secs => $6))
			ON CONFLICT (conversation_id, connection_id)
			DO UPDATE SET client_kind = EXCLUDED.client_kind, ephemeral = EXCLUDED.ephemeral,
			              lease_until = EXCLUDED.lease_until, updated_at = now()`,
			l.ConversationID, l.ConnectionID, l.AccountID, l.ClientKind, l.Ephemeral, lease.Seconds())
		if err != nil {
			return fmt.Errorf("presence: touch: %w", err)
		}
		return nil
	})
}

// Leave implements store.Presence.
func (p *Presence) Leave(ctx context.Context, accountID, conversationID, connectionID string) error {
	return p.tx(ctx, accountID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`DELETE FROM robotelos_presence WHERE conversation_id = $1 AND connection_id = $2`, conversationID, connectionID)
		if err != nil {
			return fmt.Errorf("presence: leave: %w", err)
		}
		return nil
	})
}

// Listeners implements store.Presence.
func (p *Presence) Listeners(ctx context.Context, accountID, conversationID string) ([]store.Listener, error) {
	var out []store.Listener
	err := p.tx(ctx, accountID, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT account_id, conversation_id, connection_id, client_kind, ephemeral, lease_until
			FROM robotelos_presence WHERE conversation_id = $1 AND account_id = $2 AND lease_until > now()`, conversationID, accountID)
		if err != nil {
			return fmt.Errorf("presence: read: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var l store.Listener
			if err := rows.Scan(&l.AccountID, &l.ConversationID, &l.ConnectionID, &l.ClientKind, &l.Ephemeral, &l.LeaseUntil); err != nil {
				return fmt.Errorf("presence: scan: %w", err)
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// TouchBatch implements store.Presence: one statement per account renews all of that
// account's listeners. Listeners of different accounts need separate transactions because
// each transaction works for one account (row level security).
func (p *Presence) TouchBatch(ctx context.Context, ls []store.Listener, lease time.Duration) error {
	byAccount := map[string][]store.Listener{}
	for _, l := range ls {
		byAccount[l.AccountID] = append(byAccount[l.AccountID], l)
	}
	var first error
	for account, group := range byAccount {
		convs := make([]string, len(group))
		conns := make([]string, len(group))
		kinds := make([]string, len(group))
		eph := make([]bool, len(group))
		for i, l := range group {
			convs[i], conns[i], kinds[i], eph[i] = l.ConversationID, l.ConnectionID, l.ClientKind, l.Ephemeral
		}
		err := p.tx(ctx, account, func(tx *sql.Tx) error {
			// Rows that ran out long ago are removed on the way (only this account's, by policy).
			if _, err := tx.ExecContext(ctx, `DELETE FROM robotelos_presence WHERE lease_until < now() - interval '5 minutes'`); err != nil {
				return fmt.Errorf("presence: remove expired: %w", err)
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO robotelos_presence (conversation_id, connection_id, account_id, client_kind, ephemeral, lease_until)
				SELECT t.c, t.k, $1, t.kind, t.e, now() + make_interval(secs => $6)
				FROM unnest($2::text[], $3::text[], $4::text[], $5::boolean[]) AS t(c, k, kind, e)
				ON CONFLICT (conversation_id, connection_id)
				DO UPDATE SET client_kind = EXCLUDED.client_kind, ephemeral = EXCLUDED.ephemeral,
				              lease_until = EXCLUDED.lease_until, updated_at = now()`,
				account, pgArray(convs), pgArray(conns), pgArray(kinds), pgBoolArray(eph), lease.Seconds())
			if err != nil {
				return fmt.Errorf("presence: renew: %w", err)
			}
			return nil
		})
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}

// pgArray and pgBoolArray render Go slices as PostgreSQL array literals, so the
// statement does not depend on how the driver encodes slices.
func pgArray(xs []string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, x := range xs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		b.WriteString(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(x))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

func pgBoolArray(xs []bool) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = strconv.FormatBool(x)
	}
	return "{" + strings.Join(parts, ",") + "}"
}
