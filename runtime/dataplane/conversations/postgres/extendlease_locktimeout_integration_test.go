// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// claimedTurn seeds a conversation, queues and claims one turn.
func claimedTurn(t *testing.T, sd schemaDB, st *Store, conv string) *store.Turn {
	t.Helper()
	storetest.Seed(t, st, conv)
	err := st.Update(store.WithAccount(context.Background(), storetest.Account), conv, func(tx store.Tx) error {
		tx.EnqueueTurn(store.Turn{
			ID: "turn_ext", ConversationID: conv, Kind: store.TurnReply,
			ParticipantID: "par_agent", AgentID: "mock", TriggerEventID: "evt_ext", HistoryUpTo: 1,
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := st.ClaimTurn(context.Background(), "owner-1", time.Minute)
	if err != nil || turn == nil {
		t.Fatalf("claim: %v %v", turn, err)
	}
	return turn
}

func TestExtendLeaseGivesUpAtTheLockBoundAndLeavesTheLease(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t, WithLockTimeout(500*time.Millisecond))
	turn := claimedTurn(t, sd, st, "conv_ext")
	admin := openDB(t, sd.Admin, 4)
	var before time.Time
	if err := admin.QueryRow(`SELECT lease_until FROM robotelos_agent_turns WHERE turn_id = $1`, turn.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}

	holder, err := admin.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback() }()
	if _, err := holder.Exec(`SELECT 1 FROM robotelos_agent_turns WHERE turn_id = $1 FOR UPDATE`, turn.ID); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = st.ExtendLease(ctx, turn.ConversationID, turn.ID, "owner-1", time.Hour)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("ExtendLease waited %v, want about the 500ms bound", elapsed)
	}
	if !errors.Is(err, pglock.ErrLockTimeout) || errorKind(err) != "lock_timeout" {
		t.Fatalf("err = %v, want a lock timeout (kind %q)", err, errorKind(err))
	}
	_ = holder.Rollback()
	var after time.Time
	if err := admin.QueryRow(`SELECT lease_until FROM robotelos_agent_turns WHERE turn_id = $1`, turn.ID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(before) {
		t.Fatalf("lease_until changed from %v to %v although the extension failed", before, after)
	}
}

func TestExtendLeaseSucceedsWhenTheHolderReleasesBeforeTheBound(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t, WithLockTimeout(2*time.Second))
	turn := claimedTurn(t, sd, st, "conv_ext2")
	admin := openDB(t, sd.Admin, 4)

	holder, err := admin.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback() }()
	if _, err := holder.Exec(`SELECT 1 FROM robotelos_agent_turns WHERE turn_id = $1 FOR UPDATE`, turn.ID); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(time.Second, func() { _ = holder.Rollback() })

	if err := st.ExtendLease(context.Background(), turn.ConversationID, turn.ID, "owner-1", time.Hour); err != nil {
		t.Fatalf("ExtendLease: %v", err)
	}
	var left float64
	if err := admin.QueryRow(`SELECT extract(epoch FROM lease_until - now()) FROM robotelos_agent_turns WHERE turn_id = $1`, turn.ID).Scan(&left); err != nil || left < 3000 {
		t.Fatalf("lease not extended: %v left, %v", left, err)
	}
}
