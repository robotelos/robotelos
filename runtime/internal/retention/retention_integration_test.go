//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package retention

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

type fixture struct {
	sch   pgtest.Schema
	admin *sql.DB
	p     *Purger
}

func newFixture(t *testing.T, cfg Config) fixture {
	t.Helper()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	p, err := New(pgtest.OpenDB(t, sch.Retention, 4), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{sch: sch, admin: pgtest.OpenDB(t, sch.Admin, 4), p: p}
}

func (f fixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.admin.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func (f fixture) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := f.admin.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

const thisMonth = `date_trunc('month', now() AT TIME ZONE 'UTC')::date`

// conversation inserts a conversation of class content-30d with one event, one
// member, one turn, one receipt and a home entry, as the store would have.
func (f fixture) conversation(t *testing.T, id, extra string) {
	t.Helper()
	f.exec(t, `INSERT INTO robotelos_conversations (conversation_id, account_id, retention_class, last_event_at, closed_at, retention_until, legal_hold)
		VALUES ($1, 'acct', 'content-30d', `+extra+`)`, id)
	f.exec(t, `INSERT INTO robotelos_conversation_homes (conversation_id, account_id, retention_class, partition_month)
		VALUES ($1, 'acct', 'content-30d', `+thisMonth+`)`, id)
	f.exec(t, `INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
		VALUES ($1, 1, 'content-30d', `+thisMonth+`, 'acct', 'e1', 'robotelos.message', '{}')`, id)
	f.exec(t, `INSERT INTO robotelos_conversation_members (conversation_id, participant_id, account_id, kind, role, membership)
		VALUES ($1, 'p1', 'acct', 'member', 'owner', 'join')`, id)
	f.exec(t, `INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to)
		VALUES ('t-'||$1, 'acct', $1, 'reply', 'agent', 'mock', 'e1', 1)`, id)
	f.exec(t, `INSERT INTO robotelos_command_receipts (sender, conversation_id, command_id, account_id, payload_digest, receipt)
		VALUES ('s', $1, 'cmd', 'acct', 'd', '{}')`, id)
}

func TestPurgeDeletesAnExpiredConversationAndLeavesATombstone(t *testing.T) {
	f := newFixture(t, Config{})
	f.conversation(t, "expired", `now(), now() - interval '1 day', now() - interval '1 hour', false`)
	f.conversation(t, "fresh", `now(), NULL, NULL, false`)
	f.conversation(t, "later", `now(), now(), now() + interval '10 days', false`)
	f.conversation(t, "held", `now(), now() - interval '1 day', now() - interval '1 hour', true`)

	res, err := f.p.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Purged != 1 {
		t.Fatalf("purged %d conversations, want 1 (%+v)", res.Purged, res)
	}
	for _, tbl := range []string{
		"robotelos_conversations", "robotelos_conversation_homes", "robotelos_conversation_events",
		"robotelos_conversation_members", "robotelos_agent_turns", "robotelos_command_receipts",
	} {
		if n := f.count(t, `SELECT count(*) FROM `+tbl+` WHERE conversation_id = 'expired'`); n != 0 {
			t.Errorf("%s still has %d rows of the purged conversation", tbl, n)
		}
		for _, keep := range []string{"fresh", "later", "held"} {
			if n := f.count(t, `SELECT count(*) FROM `+tbl+` WHERE conversation_id = $1`, keep); n != 1 {
				t.Errorf("%s has %d rows of %s, want 1: it must not be purged", tbl, n, keep)
			}
		}
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_purged_conversations WHERE conversation_id = 'expired' AND account_id = 'acct' AND reason = 'retention_expired'`); n != 1 {
		t.Errorf("tombstone rows = %d, want 1", n)
	}

	// Running again changes nothing, and a purged id cannot come back.
	if res, err = f.p.RunOnce(context.Background()); err != nil || res.Purged != 0 {
		t.Fatalf("second pass: %+v, %v", res, err)
	}
	_, err = f.admin.Exec(`INSERT INTO robotelos_conversations (conversation_id, account_id, retention_class) VALUES ('expired', 'acct', 'content-30d')`)
	if err == nil || !strings.Contains(err.Error(), "cannot be reused") {
		t.Fatalf("reusing a purged id: %v, want a refusal", err)
	}
}

func TestIdleConversationsAreClosedAndLegalHoldIsRespected(t *testing.T) {
	f := newFixture(t, Config{})
	f.conversation(t, "idle", `now() - interval '40 days', NULL, NULL, false`)
	f.conversation(t, "active", `now() - interval '2 days', NULL, NULL, false`)
	f.conversation(t, "idle-held", `now() - interval '40 days', NULL, NULL, true`)

	res, err := f.p.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Closed != 1 {
		t.Fatalf("closed %d conversations, want 1 (%+v)", res.Closed, res)
	}
	var days float64
	if err := f.admin.QueryRow(`SELECT extract(epoch FROM retention_until - closed_at) / 86400 FROM robotelos_conversations WHERE conversation_id = 'idle'`).Scan(&days); err != nil {
		t.Fatal(err)
	}
	if days < 29.99 || days > 30.01 {
		t.Errorf("retention_until is %.2f days after closing, want the 30 days of content-30d", days)
	}
	for _, id := range []string{"active", "idle-held"} {
		if n := f.count(t, `SELECT count(*) FROM robotelos_conversations WHERE conversation_id = $1 AND closed_at IS NOT NULL`, id); n != 0 {
			t.Errorf("%s was closed", id)
		}
	}
}

func TestSweepsDeleteOldReceiptsAndFinishedTurnsOnly(t *testing.T) {
	f := newFixture(t, Config{ReceiptTTL: time.Hour, TurnTTL: 2 * time.Hour, BatchSize: 2})
	f.conversation(t, "c", `now(), NULL, NULL, false`)
	for _, id := range []string{"old1", "old2", "old3", "new1"} {
		age := "interval '3 hours'"
		if id == "new1" {
			age = "interval '1 minute'"
		}
		f.exec(t, `INSERT INTO robotelos_command_receipts (sender, conversation_id, command_id, account_id, payload_digest, receipt, created_at)
			VALUES ('s', 'c', $1, 'acct', 'd', '{}', now() - `+age+`)`, id)
	}
	f.exec(t, `INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to, status, updated_at)
		VALUES ('done-old', 'acct', 'c', 'reply', 'a2', 'mock', 'e2', 1, 'DONE', now() - interval '3 hours'),
		       ('done-new', 'acct', 'c', 'reply', 'a3', 'mock', 'e3', 1, 'DONE', now()),
		       ('queued-old', 'acct', 'c', 'reply', 'a4', 'mock', 'e4', 1, 'ENQUEUED', now() - interval '3 hours')`)

	res, err := f.p.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Three old receipts go in two batches of two; the fixture's own receipt and "new1" are recent.
	if res.ReceiptsDeleted != 3 || res.TurnsDeleted != 1 {
		t.Fatalf("deleted %d receipts and %d turns, want 3 and 1 (%+v)", res.ReceiptsDeleted, res.TurnsDeleted, res)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_agent_turns WHERE turn_id IN ('done-new', 'queued-old')`); n != 2 {
		t.Errorf("a recent finished turn and an unfinished one must stay, %d of 2 left", n)
	}
}

func (f fixture) usageRow(t *testing.T, key, age string, reported bool) {
	t.Helper()
	reportedAt := "NULL"
	if reported {
		reportedAt = "now()"
	}
	f.exec(t, `INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, provider, model, traffic_class, status, reported_at)
		VALUES ($1, 'acct', now() - interval '`+age+`', 'p', 'm', 'live', 'ok', `+reportedAt+`)`, key)
}

// An old row that the control plane never got stays: deleting it would lose usage for ever.
func TestUsageRowsAreDeletedOnlyWhenOldAndReported(t *testing.T) {
	f := newFixture(t, Config{UsageRetention: 24 * time.Hour, BatchSize: 2})
	for _, k := range []string{"old1", "old2", "old3"} {
		f.usageRow(t, k, "3 days", true)
	}
	f.usageRow(t, "old-unreported", "3 days", false)
	f.usageRow(t, "recent-reported", "1 hour", true)

	res, err := f.p.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.UsageDeleted != 3 {
		t.Fatalf("deleted %d usage rows, want the 3 old reported ones (%+v)", res.UsageDeleted, res)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_usage_events WHERE source_key IN ('old-unreported', 'recent-reported')`); n != 2 {
		t.Fatalf("an unreported or a recent row was deleted: %d of 2 left", n)
	}
}

// Two passes at once must not fail, and each row goes once.
func TestTwoUsagePassesAtOnceDeleteEachRowOnce(t *testing.T) {
	f := newFixture(t, Config{UsageRetention: time.Hour, BatchSize: 5})
	for i := 0; i < 12; i++ {
		f.usageRow(t, "k"+string(rune('a'+i)), "3 days", true)
	}
	results := make(chan Result, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			res, err := f.p.RunOnce(context.Background())
			results <- res
			errs <- err
		}()
	}
	var total int64
	for i := 0; i < 2; i++ {
		total += (<-results).UsageDeleted
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if total != 12 || f.count(t, `SELECT count(*) FROM robotelos_usage_events`) != 0 {
		t.Fatalf("two passes deleted %d rows, want 12 once each", total)
	}
}

func TestNewActivityRestartsTheRetentionClock(t *testing.T) {
	f := newFixture(t, Config{})
	st := postgres.New(pgtest.OpenDB(t, f.sch.App, 8))
	t.Cleanup(func() { _ = st.Close() })

	ctx := store.WithAccount(context.Background(), "acct")
	key := store.ReceiptKey{Sender: "s", ConversationID: "", CommandID: "create-1"}
	if _, err := st.Create(ctx, key, "live", func(tx store.Tx) error {
		_, err := tx.Append("s", "create-1", []protocol.Event{{EventID: "e1", Type: protocol.TypeMessage}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE robotelos_conversations SET closed_at = now(), retention_until = now() + interval '10 days' WHERE conversation_id = 'live'`)

	if err := st.Update(ctx, "live", func(tx store.Tx) error {
		_, err := tx.Append("s", "cmd-2", []protocol.Event{{EventID: "e2", Type: protocol.TypeMessage}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_conversations WHERE conversation_id = 'live' AND closed_at IS NULL AND retention_until IS NULL`); n != 1 {
		t.Fatal("a new event must clear closed_at and retention_until")
	}
}

// An assistant (ADR 0063) whose primary conversation is a purged segment moves on to the segment that follows it; one whose
// conversation has no successor is forgotten, so that the next start creates a new conversation (robotelos/robotelos#593).
func TestAPurgedSegmentHandsTheAssistantToItsSuccessor(t *testing.T) {
	f := newFixture(t, Config{})
	expired := `now(), now() - interval '1 day', now() - interval '1 hour', false`
	f.conversation(t, "old-segment", expired)
	f.exec(t, `INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, state_key, event)
		VALUES ('old-segment', 2, 'content-30d', `+thisMonth+`, 'acct', 'e2', 'robotelos.conversation', '',
		        '{"type":"robotelos.conversation","state_key":"","content":{"kind":"direct","successor":"new-segment"}}')`)
	f.conversation(t, "new-segment", `now(), NULL, NULL, false`)
	f.conversation(t, "alone", expired)
	f.exec(t, `INSERT INTO robotelos_assistant_instances (account_id, environment, agent_id, principal, conversation_id) VALUES
		('acct', 'prod', 'assistant', 'alice', 'old-segment'), ('acct', 'prod', 'assistant', 'bob', 'alone'), ('acct', 'prod', 'assistant', 'carol', 'new-segment')`)

	if res, err := f.p.RunOnce(context.Background()); err != nil || res.Purged != 2 {
		t.Fatalf("purged %+v, %v; want the two expired conversations", res, err)
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_assistant_instances WHERE principal = 'alice' AND conversation_id = 'new-segment'`); n != 1 {
		t.Error("Alice's assistant did not move on to the successor of its purged segment")
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_assistant_instances WHERE principal = 'bob'`); n != 0 {
		t.Error("Bob's assistant still names a conversation that is gone and has no successor")
	}
	if n := f.count(t, `SELECT count(*) FROM robotelos_assistant_instances WHERE principal = 'carol' AND conversation_id = 'new-segment'`); n != 1 {
		t.Error("Carol's assistant, whose conversation was kept, changed")
	}
}
