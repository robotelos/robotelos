//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/faultkit/record"
)

// keepEvidence makes a fault test leave what it needs to be replayed when it
// fails: the seed, the journal of the conversation and the turn
// table (see faultkit/record: the files go to the test's artifact directory).
func keepEvidence(t *testing.T, db *sql.DB, conv string, seed uint64) {
	t.Helper()
	record.KeepOnFailure(t, func() map[string][]byte {
		files := map[string][]byte{}
		files["summary.txt"] = fmt.Appendf(nil, "test: %s\nseed: %d\nconversation: %s\n", t.Name(), seed, conv)
		if rows, err := db.QueryContext(context.Background(), `SELECT seq, event FROM robotelos_conversation_events WHERE conversation_id = $1 ORDER BY seq`, conv); err == nil {
			var events []json.RawMessage
			for rows.Next() {
				var seq int64
				var raw []byte
				if rows.Scan(&seq, &raw) == nil {
					events = append(events, raw)
				}
			}
			_ = rows.Close()
			files["journal.json"], _ = json.MarshalIndent(events, "", "  ")
		}
		if trows, err := db.QueryContext(context.Background(), `SELECT turn_id, status, owner, attempts, lease_until FROM robotelos_agent_turns WHERE conversation_id = $1 ORDER BY created_at`, conv); err == nil {
			var lines []string
			for trows.Next() {
				var id, status, owner string
				var attempts int
				var lease sql.NullTime
				if trows.Scan(&id, &status, &owner, &attempts, &lease) == nil {
					lines = append(lines, fmt.Sprintf("%s %s owner=%q attempts=%d lease_until=%v", id, status, owner, attempts, lease.Time))
				}
			}
			_ = trows.Close()
			files["turns.txt"] = []byte(fmt.Sprint(lines))
		}
		return files
	})
}
