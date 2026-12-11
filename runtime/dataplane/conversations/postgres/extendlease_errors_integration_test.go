// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

func leaseUntil(t *testing.T, sd schemaDB, turnID string) time.Time {
	t.Helper()
	var at time.Time
	if err := openDB(t, sd.Admin, 1).QueryRowContext(context.Background(), `SELECT lease_until FROM robotelos_agent_turns WHERE turn_id = $1`, turnID).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// A bound under one millisecond would read as "wait forever" in PostgreSQL: the extension refuses it
// and leaves the lease as it was.
func TestExtendLeaseRefusesASubMillisecondBound(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t, WithLockTimeout(500*time.Microsecond))
	turn := claimedTurn(t, sd, st, "conv_ext_sub")
	before := leaseUntil(t, sd, turn.ID)

	err := st.ExtendLease(context.Background(), turn.ConversationID, turn.ID, "owner-1", time.Hour)
	if err == nil || !strings.Contains(err.Error(), "extend lease") || !strings.Contains(err.Error(), "at least 1ms") {
		t.Fatalf("err = %v, want the bound refused", err)
	}
	if errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("a refused bound is no lock timeout: %v", err)
	}
	if after := leaseUntil(t, sd, turn.ID); !after.Equal(before) {
		t.Fatalf("lease_until changed from %v to %v although the bound was refused", before, after)
	}
}

// Without a bound (WithLockTimeout(0)) the extension sets none and still extends the lease.
func TestExtendLeaseWithoutABoundExtendsTheLease(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t, WithLockTimeout(0))
	turn := claimedTurn(t, sd, st, "conv_ext_none")

	if err := st.ExtendLease(context.Background(), turn.ConversationID, turn.ID, "owner-1", time.Hour); err != nil {
		t.Fatalf("ExtendLease: %v", err)
	}
	if left := time.Until(leaseUntil(t, sd, turn.ID)); left < 50*time.Minute {
		t.Fatalf("lease not extended: %v left", left)
	}
}

// An ended context fails the extension before its transaction starts; the lease stays.
func TestExtendLeaseWithAnEndedContextFailsAtBegin(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t, WithLockTimeout(time.Second))
	turn := claimedTurn(t, sd, st, "conv_ext_ctx")
	before := leaseUntil(t, sd, turn.ID)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := st.ExtendLease(ctx, turn.ConversationID, turn.ID, "owner-1", time.Hour)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "extend lease: begin") {
		t.Fatalf("err = %v, want context.Canceled at begin", err)
	}
	if after := leaseUntil(t, sd, turn.ID); !after.Equal(before) {
		t.Fatalf("lease_until changed from %v to %v", before, after)
	}
}
