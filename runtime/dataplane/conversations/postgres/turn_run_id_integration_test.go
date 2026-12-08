//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
)

// A turn row written without the run id column, as one queued before the column existed, is claimed
// with an empty RunID; a turn queued with an id keeps it through the row.
func TestATurnWithoutARunIDReadsBackEmpty(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t)
	storetest.Seed(t, st, "conv_runid")
	admin := openDB(t, sd.Admin, 2)
	if _, err := admin.ExecContext(context.Background(), `INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to)
		VALUES ('turn_old', $1, 'conv_runid', 'reply', 'par_agent', 'mock', 'evt_old', 1)`, storetest.Account); err != nil {
		t.Fatal(err)
	}
	got, err := st.ClaimTurn(context.Background(), "w1", time.Minute)
	if err != nil || got == nil || got.ID != "turn_old" {
		t.Fatalf("claim: %+v %v", got, err)
	}
	if got.RunID != "" {
		t.Fatalf("RunID = %q, want empty for a row without the column", got.RunID)
	}

	ctx := store.WithAccount(context.Background(), storetest.Account)
	if err := st.Update(ctx, "conv_runid", func(tx store.Tx) error {
		tx.EnqueueTurn(store.Turn{
			ID: "turn_new", ConversationID: "conv_runid", Kind: store.TurnReply,
			ParticipantID: "par_agent", AgentID: "mock", TriggerEventID: "evt_new", HistoryUpTo: 1, RunID: "run-1",
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := admin.QueryRowContext(context.Background(), `SELECT run_id FROM robotelos_agent_turns WHERE turn_id = 'turn_new'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "run-1" {
		t.Fatalf("the turn row stores run_id %q, want run-1", stored)
	}
}
