//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"testing"

	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
)

// A turn records the subject of the message that caused it: the principal that sent it. The engine checks that subject
// before it runs an agent a caller may not run (a personal agent runs for its owner only).
func TestATurnCarriesTheSubjectOfTheMessageThatCausedIt(t *testing.T) {
	base := baseURL(t)
	sd := newSchema(t, base)
	st := sd.newStore(t)
	storetest.Seed(t, st, "conv_subject")
	ctx := store.WithAccount(context.Background(), storetest.Account)
	if err := st.Update(ctx, "conv_subject", func(tx store.Tx) error {
		tx.EnqueueTurn(store.Turn{
			ID: "turn_subject", ConversationID: "conv_subject", Kind: store.TurnReply,
			ParticipantID: "par_agent", AgentID: "mock", TriggerEventID: "evt_subject", HistoryUpTo: 1,
			Principal: "par_alice",
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	admin := openDB(t, sd.Admin, 2)
	var got string
	if err := admin.QueryRow(`SELECT subject FROM robotelos_agent_turns WHERE turn_id = 'turn_subject'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "par_alice" {
		t.Fatalf("the turn stores subject %q, want the principal that sent the message", got)
	}
}
