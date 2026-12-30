// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// inboxRow is one row of usage_inbox as the forwarder reads it.
type inboxRow struct {
	key, account, member, provider, model, class, status, agent, conversation, turn, environment, fleet string
	at, due, received                                                                                   time.Time
	input, output, cached, reasoning, voiceSeconds                                                      int64
	attempt                                                                                             int
}

// claim is a batch of inbox rows that one forward pass owns. The token is new for every claim: a forwarder that claims again does
// not own the rows of an earlier claim of its own whose end has passed.
type claim struct {
	token string
	rows  []inboxRow
}

// claimer takes due rows of ready customers that nobody claims, or whose claim has ended. It is one statement, so it holds no
// transaction or lock beyond it; replicas take different rows (SKIP LOCKED), and a replica of an older version, which locks rows
// in a transaction and ignores claims, takes none of the rows a claim holds while the claiming statement runs.
//
// After the statement such an older replica can send a claimed row as well, so "never in flight at two forwarders at once" holds
// only once every replica runs this code (a rolling update). The fence of the record (forwarded_at IS NULL) keeps the first
// recorded result, and the meter de-duplicates the second send by its id within its in-memory window.
type claimer struct {
	pool     *pgxpool.Pool
	batch    int
	duration time.Duration
}

// claim claims up to the batch of rows due at due. The claim ends duration after the database's now().
func (c claimer) claim(ctx context.Context, due time.Time) (claim, error) {
	token := rand.Text()
	rs, err := c.pool.Query(ctx, `WITH free AS (
			SELECT i.source_key FROM usage_inbox i JOIN usage_customers c ON c.account_id = i.account_id AND c.state = 'ready'
			WHERE i.forwarded_at IS NULL AND i.rejections < $3 AND i.next_attempt_at <= $1
				AND (i.claim_until IS NULL OR i.claim_until <= now())
			ORDER BY i.next_attempt_at, i.received_at LIMIT $2 FOR UPDATE OF i SKIP LOCKED)
		UPDATE usage_inbox i SET claim_token = $4, claim_until = now() + make_interval(secs => $5)
		FROM free, fleets f WHERE i.source_key = free.source_key AND f.id = i.fleet_id
		RETURNING i.source_key, i.account_id::text, i.member_id, i.provider, i.model, i.traffic_class, i.status, i.agent_id,
			i.conversation_id, i.turn_id, i.occurred_at, i.input_tokens, i.output_tokens, i.cached_input_tokens, i.reasoning_tokens,
			i.attempt, i.environment, f.name, i.voice_seconds, i.next_attempt_at, i.received_at`,
		due, c.batch, MaxRejections, token, c.duration.Seconds())
	if err != nil {
		return claim{}, fmt.Errorf("claim usage rows: %w", err)
	}
	rows, err := pgx.CollectRows(rs, func(row pgx.CollectableRow) (inboxRow, error) {
		var r inboxRow
		err := row.Scan(&r.key, &r.account, &r.member, &r.provider, &r.model, &r.class, &r.status, &r.agent, &r.conversation, &r.turn,
			&r.at, &r.input, &r.output, &r.cached, &r.reasoning, &r.attempt, &r.environment, &r.fleet, &r.voiceSeconds, &r.due, &r.received)
		return r, err
	})
	if err != nil {
		// The statement committed its claim: the rows wait until the claim ends, and no forwarder of this version sends them
		// before that.
		return claim{}, fmt.Errorf("claim usage rows: %w", err)
	}
	// RETURNING keeps no order: the events go in the order the rows became due.
	slices.SortFunc(rows, func(a, b inboxRow) int {
		return cmp.Or(a.due.Compare(b.due), a.received.Compare(b.received), cmp.Compare(a.key, b.key))
	})
	return claim{token: token, rows: rows}, nil
}
