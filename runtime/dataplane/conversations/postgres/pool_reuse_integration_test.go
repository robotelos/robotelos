//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

const (
	poolAccountA = "acct_pool_a"
	poolAccountB = "acct_pool_b"
)

// poolProbe reads, on the one connection of the application pool, what a statement without a scope of its own sees.
type poolProbe struct {
	t     *testing.T
	app   *sql.DB // the application pool: robotelos_app, one connection
	admin *sql.DB
	pid   int
}

// check runs right after a request of the store returned and before the next one: the setting must be empty and the
// account's rows invisible. The admin connection, which row-level security does not bind, must see them, so an empty
// answer is not an empty table.
func (p *poolProbe) check(step string, conversations, receipts int) {
	p.t.Helper()
	ctx := p.t.Context()
	var setting, user string
	var pid, convs, recs int
	if err := p.app.QueryRowContext(ctx, `
		SELECT COALESCE(current_setting('robotelos.account_id', true), ''), current_user::text, pg_backend_pid(),
		       (SELECT count(*) FROM robotelos_conversations WHERE account_id = $1),
		       (SELECT count(*) FROM robotelos_command_receipts WHERE account_id = $1)`, poolAccountA).
		Scan(&setting, &user, &pid, &convs, &recs); err != nil {
		p.t.Fatalf("%s: probe: %v", step, err)
	}
	if setting != "" || convs != 0 || recs != 0 {
		p.t.Fatalf("%s: the reused connection still carries account %q: an unscoped read saw %d conversations and %d receipts of account A", step, setting, convs, recs)
	}
	if user != "robotelos_app" {
		p.t.Fatalf("%s: the probe runs as %q, want robotelos_app (row-level security applies)", step, user)
	}
	if p.pid == 0 {
		p.pid = pid
	} else if pid != p.pid {
		p.t.Fatalf("%s: backend %d, want the same connection %d as before", step, pid, p.pid)
	}
	if open := p.app.Stats().OpenConnections; open != 1 {
		p.t.Fatalf("%s: the pool has %d connections, want 1", step, open)
	}
	var adminConvs, adminRecs int
	if err := p.admin.QueryRowContext(ctx, `
		SELECT (SELECT count(*) FROM robotelos_conversations WHERE account_id = $1),
		       (SELECT count(*) FROM robotelos_command_receipts WHERE account_id = $1)`, poolAccountA).Scan(&adminConvs, &adminRecs); err != nil {
		p.t.Fatalf("%s: admin probe: %v", step, err)
	}
	if adminConvs != conversations || adminRecs != receipts {
		p.t.Fatalf("%s: the admin sees %d conversations and %d receipts of account A, want %d and %d", step, adminConvs, adminRecs, conversations, receipts)
	}
}

func receiptOf(command string) store.ReceiptRecord {
	return store.ReceiptRecord{Digest: "sha256:" + command, Receipt: protocol.Receipt{ReceiptID: "rcpt_" + command, CommandID: command, Disposition: protocol.Accepted}}
}

// Issue #410, track D: the account that the store binds for row-level security ends with each transaction. On an
// application pool of one connection, every request of account A (committed, rolled back, failed, read-only) leaves the
// connection without A's scope, and the next request, of account B, does not see A's rows.
// Only the committed steps would fail if the setting outlived the transaction: PostgreSQL also undoes a session-level
// set_config on rollback, so the rolled-back, failed and read-only steps show current behaviour only.
func TestAReusedConnectionDoesNotCarryTheAccountToTheNextRequest(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	app := openDB(t, sd.App, 1)
	app.SetMaxIdleConns(1)
	app.SetConnMaxLifetime(0)
	app.SetConnMaxIdleTime(0)
	st := New(app, WithWorkerDB(openDB(t, sd.Worker, 1)), WithPollInterval(25*time.Millisecond))
	t.Cleanup(func() { _ = st.Close() })
	p := &poolProbe{t: t, app: app, admin: openDB(t, sd.Admin, 2)}
	p.check("before any request", 0, 0)

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ctxA, ctxB := store.WithAccount(ctx, poolAccountA), store.WithAccount(ctx, poolAccountB)
	const conv = "conv_pool_a"

	if rec, err := st.Create(ctxA, store.ReceiptKey{Sender: "par_a", CommandID: "create"}, conv, func(store.Tx) error { return nil }); err != nil || rec != nil {
		t.Fatalf("create: %v, %v", rec, err)
	}
	p.check("after a committed Create", 1, 0)

	key := store.ReceiptKey{Sender: "par_a", ConversationID: conv, CommandID: "cmd_1"}
	if err := st.Update(ctxA, conv, func(tx store.Tx) error { tx.PutReceipt(key, receiptOf("cmd_1")); return nil }); err != nil {
		t.Fatalf("update: %v", err)
	}
	p.check("after a committed Update", 1, 1)

	refused := errors.New("refused by the test")
	if err := st.Update(ctxA, conv, func(tx store.Tx) error {
		tx.PutReceipt(store.ReceiptKey{Sender: "par_a", ConversationID: conv, CommandID: "cmd_2"}, receiptOf("cmd_2"))
		return refused
	}); !errors.Is(err, refused) {
		t.Fatalf("rolled-back update: %v", err)
	}
	p.check("after a rolled-back Update", 1, 1)

	if _, err := st.Create(ctxA, store.ReceiptKey{Sender: "par_a", CommandID: "create-again"}, conv, func(store.Tx) error { return nil }); err == nil {
		t.Fatal("a second Create of the same conversation must fail")
	}
	p.check("after a failed Create", 1, 1)

	if err := st.View(ctxA, conv, func(r store.Reader) error {
		if r.HasEvent("evt_none") {
			return errors.New("an event that was never written")
		}
		return nil
	}); err != nil {
		t.Fatalf("view: %v", err)
	}
	p.check("after a read (View, beginRead)", 1, 1)

	if rec, ok, err := st.Receipt(ctxA, key); err != nil || !ok || rec.Digest != "sha256:cmd_1" {
		t.Fatalf("receipt of account A: %+v, %v, %v", rec, ok, err)
	}
	p.check("after a read (Receipt, beginRead)", 1, 1)

	// The next request on the same connection is account B's.
	if _, err := st.Create(ctxB, store.ReceiptKey{Sender: "par_b", CommandID: "create"}, "conv_pool_b", func(store.Tx) error { return nil }); err != nil {
		t.Fatalf("create of account B: %v", err)
	}
	if err := st.View(ctxB, conv, func(store.Reader) error { return nil }); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("account B view of A's conversation: %v, want ErrNotFound", err)
	}
	// Receipt answers a conversation out of reach as no receipt (false, nil), like a missing one.
	if rec, ok, err := st.Receipt(ctxB, key); err != nil || ok || rec.Digest != "" {
		t.Fatalf("account B receipt of A's command: %+v, %v, %v, want none", rec, ok, err)
	}
	if _, ok, err := st.Receipt(ctxB, store.ReceiptKey{Sender: "par_a", CommandID: "create"}); err != nil || ok {
		t.Fatalf("account B create receipt lookup: %v, %v, want none", ok, err)
	}
	p.check("after account B's requests", 1, 1)
}
