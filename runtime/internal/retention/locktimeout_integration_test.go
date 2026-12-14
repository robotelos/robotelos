//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package retention

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// holdReceipt locks the old receipt row in a second session until release is called.
func (f fixture) holdReceipt(t *testing.T) (release func()) {
	t.Helper()
	tx, err := f.admin.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`SELECT 1 FROM robotelos_command_receipts WHERE command_id = 'old' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	done := false
	release = func() {
		if !done {
			done = true
			_ = tx.Rollback()
		}
	}
	t.Cleanup(release)
	return release
}

func (f fixture) oldReceipt(t *testing.T) {
	t.Helper()
	f.conversation(t, "c", `now(), NULL, NULL, false`)
	f.exec(t, `INSERT INTO robotelos_command_receipts (sender, conversation_id, command_id, account_id, payload_digest, receipt, created_at)
		VALUES ('s', 'c', 'old', 'acct', 'd', '{}', now() - interval '3 hours')`)
}

// A sweep that needs a row another session holds gives up at the lock bound with a
// classified error instead of waiting, and the row stays.
func TestSweepGivesUpAtTheLockBound(t *testing.T) {
	f := newFixture(t, Config{ReceiptTTL: time.Hour, TurnTTL: 2 * time.Hour, LockTimeout: 500 * time.Millisecond})
	f.oldReceipt(t)
	f.holdReceipt(t)

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := f.p.RunOnce(ctx)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("the sweep waited %v, want about the 500ms bound", elapsed)
	}
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want a classified lock timeout", err)
	}
	if res.ReceiptsDeleted != 0 {
		t.Fatalf("deleted %d receipts while the row was held", res.ReceiptsDeleted)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_command_receipts WHERE command_id = 'old'`); n != 1 {
		t.Fatalf("the held row must stay, %d found", n)
	}
}

// A holder that lets go before the bound does not make the sweep fail.
func TestSweepSucceedsWhenTheHolderReleasesBeforeTheBound(t *testing.T) {
	f := newFixture(t, Config{ReceiptTTL: time.Hour, TurnTTL: 2 * time.Hour, LockTimeout: 2 * time.Second})
	f.oldReceipt(t)
	release := f.holdReceipt(t)
	time.AfterFunc(time.Second, release)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := f.p.RunOnce(ctx)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.ReceiptsDeleted != 1 {
		t.Fatalf("deleted %d receipts, want 1", res.ReceiptsDeleted)
	}
}
