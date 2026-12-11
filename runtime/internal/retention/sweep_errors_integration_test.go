//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package retention

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A bound under one millisecond would read as "wait forever" in PostgreSQL: the sweep refuses it
// instead of running a batch without a bound, and deletes nothing.
func TestSweepRefusesASubMillisecondLockBound(t *testing.T) {
	f := newFixture(t, Config{ReceiptTTL: time.Hour, TurnTTL: 2 * time.Hour, LockTimeout: 500 * time.Microsecond})
	f.oldReceipt(t)

	res, err := f.p.RunOnce(context.Background())
	if err == nil || !strings.Contains(err.Error(), "sweep receipts") || !strings.Contains(err.Error(), "at least 1ms") {
		t.Fatalf("err = %v, want the receipts sweep to refuse the bound", err)
	}
	if !strings.Contains(err.Error(), "sweep finished turns") {
		t.Fatalf("err = %v, want the turns sweep to refuse the bound too", err)
	}
	if res.ReceiptsDeleted != 0 || res.TurnsDeleted != 0 {
		t.Fatalf("deleted %d receipts and %d turns with a refused bound", res.ReceiptsDeleted, res.TurnsDeleted)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_command_receipts WHERE command_id = 'old'`); n != 1 {
		t.Fatalf("the old receipt must stay, %d found", n)
	}
}

// A pass whose context has ended starts no sweep transaction; the error says which step stopped.
func TestSweepWithAnEndedContextFailsAtBeginAndDeletesNothing(t *testing.T) {
	f := newFixture(t, Config{ReceiptTTL: time.Hour, TurnTTL: 2 * time.Hour})
	f.oldReceipt(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res, err := f.p.RunOnce(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if !strings.Contains(err.Error(), "sweep receipts: begin") {
		t.Fatalf("err = %v, want the receipts sweep to stop at begin", err)
	}
	if res.ReceiptsDeleted != 0 {
		t.Fatalf("deleted %d receipts after the context ended", res.ReceiptsDeleted)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_command_receipts WHERE command_id = 'old'`); n != 1 {
		t.Fatalf("the old receipt must stay, %d found", n)
	}
}
