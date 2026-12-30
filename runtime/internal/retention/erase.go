// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package retention

import (
	"context"
	"errors"
	"fmt"
)

// Erasure of one owner's things (ADR 0066 decision 5). It erases the things, their links and their values, and nothing else of a
// person: not the Operation ledger and not the journal (ADR 0004, ADR 0065).

// ErrStillOpen says that the owner still has open work or a standing goal, so nothing was erased yet.
var ErrStillOpen = errors.New("retention: the owner still has open work")

// Erasure counts what one call of Erase did and found.
type Erasure struct {
	Asked    int // open runs asked to stop by this call
	OpenRuns int // runs still open
	Standing int // standing goals not ended
	Things   int // things erased, with their links and values
}

// openOwnerRuns are the open runs of the account $1 that the owner $2 started.
const openOwnerRuns = `FROM robotelos_engine_runs r
	WHERE r.account_id = $1 AND r.status IN ('RUNNING', 'PAUSED') AND r.request->'origin'->>'Subject' = $2`

// Erase erases every thing of the owner in the account, whatever its age. Open work of the owner is ended first, by the abandon path of
// the engine: Erase asks each open run to stop and returns ErrStillOpen while one is open, so that nothing is left in flight that could
// keep a new thing. A standing goal that is not ended holds the erasure back too; the person or an operator ends it. Call it again until
// it returns no error.
func (p *Purger) Erase(ctx context.Context, account, owner string) (Erasure, error) {
	var res Erasure
	if account == "" || owner == "" {
		return res, errors.New("retention: an erasure needs an account and an owner")
	}
	asked, err := p.db.ExecContext(ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind)
		SELECT 'cmd_erase_' || md5(r.run_id), r.account_id, r.conversation_id, r.run_id, 'ABANDON' `+openOwnerRuns+`
		   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind = 'ABANDON')
		ON CONFLICT (command_id) DO NOTHING`, account, owner)
	if err != nil {
		return res, fmt.Errorf("retention: ask the open work to stop: %w", err)
	}
	n, _ := asked.RowsAffected()
	res.Asked = int(n)
	err = p.db.QueryRowContext(ctx, `
		SELECT (SELECT count(*) `+openOwnerRuns+`),
		       (SELECT count(*) FROM robotelos_standing_goals s
		         WHERE s.account_id = $1 AND s.status <> 'ENDED' AND s.request->'origin'->>'Subject' = $2)`, account, owner).
		Scan(&res.OpenRuns, &res.Standing)
	if err != nil {
		return res, fmt.Errorf("retention: look for open work: %w", err)
	}
	if res.OpenRuns > 0 || res.Standing > 0 {
		return res, ErrStillOpen
	}
	res.Things, err = p.eraseThings(ctx, account, owner)
	return res, err
}

// eraseThings deletes the things of the owner in batches, each with its links and values in one statement.
func (p *Purger) eraseThings(ctx context.Context, account, owner string) (int, error) {
	total := 0
	for {
		res, err := p.db.ExecContext(ctx, `
			WITH due AS (
				SELECT thing_id, account_id FROM robotelos_things WHERE account_id = $1 AND owner_id = $2 LIMIT $3),
			links AS (
				DELETE FROM robotelos_thing_links l USING due d WHERE l.from_thing_id = d.thing_id OR l.to_thing_id = d.thing_id),
			kept AS (
				DELETE FROM robotelos_facts f USING due d
				 WHERE f.account_id = d.account_id AND f.scope_kind = 'resource' AND f.scope_id = d.thing_id)
			DELETE FROM robotelos_things t USING due d WHERE t.thing_id = d.thing_id`, account, owner, p.cfg.BatchSize)
		if err != nil {
			return total, fmt.Errorf("retention: erase the things: %w", err)
		}
		n, _ := res.RowsAffected()
		total += int(n)
		if n < int64(p.cfg.BatchSize) {
			return total, nil
		}
	}
}
