// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// People reads the people who have joined a conversation.
type People func(ctx context.Context, account, conversation string) ([]string, error)

// Audience says whether what a call answers is read by the person it acts for alone (robotelos/robotelos#597, ADR 0056 decision 7).
type Audience func(ctx context.Context, c engine.Call) (alone bool, err error)

// AloneWith is the Audience over the engine's database and the people of a conversation: the run was started by the person, not by a
// standing goal's round, which runs unattended and tells whoever is there when it ends, and they are the only person who has joined the
// conversation. Without a person or a way to read the conversation, nobody is alone.
func AloneWith(db *sql.DB, people People) Audience {
	return func(ctx context.Context, c engine.Call) (bool, error) {
		if db == nil || people == nil || c.Subject == "" {
			return false, nil
		}
		var round bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_standing_slots WHERE run_id = $1)`, c.RunID).Scan(&round); err != nil {
			return false, fmt.Errorf("capabilities: is %s a round of a schedule: %w", c.RunID, err)
		}
		if round {
			return false, nil
		}
		joined, err := people(ctx, c.AccountID, c.ConversationID)
		if err != nil {
			return false, fmt.Errorf("capabilities: read the people of %s: %w", c.ConversationID, err)
		}
		return len(joined) == 1 && joined[0] == c.Subject, nil
	}
}
