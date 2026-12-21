// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package postgres

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A message that mentions two agents queues one turn per agent. The unique key used
// to leave out the participant, so ON CONFLICT DO NOTHING dropped every turn but the first.
func TestEachMentionedAgentGetsItsOwnTurn(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t)
	storetest.Seed(t, st, "conv_mentions")
	ctx := store.WithAccount(context.Background(), storetest.Account)
	if err := st.Update(ctx, "conv_mentions", func(tx store.Tx) error {
		for _, p := range []string{"par_agent_a", "par_agent_b"} {
			tx.EnqueueTurn(store.Turn{
				ID: "turn_" + p, ConversationID: "conv_mentions", Kind: store.TurnReply,
				ParticipantID: p, AgentID: p, TriggerEventID: "evt_mention", HistoryUpTo: 1,
			})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := openDB(t, sd.Admin, 2).QueryRow(
		`SELECT count(*) FROM robotelos_agent_turns WHERE conversation_id = 'conv_mentions'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("two mentioned agents must queue two turns, found %d", n)
	}
}

// A deployment makes the worker a login role that is a member of robotelos_worker, without
// the BYPASSRLS attribute. That attribute is not inherited, so the role depends on the
// worker's policies to see the queue at all.
func TestWorkerLoginClaimsQueuedTurns(t *testing.T) {
	base := baseURL(t)
	sd := newSchema(t, base)
	st := sd.newStore(t)
	storetest.Seed(t, st, "conv_login")
	ctx := store.WithAccount(context.Background(), storetest.Account)
	if err := st.Update(ctx, "conv_login", func(tx store.Tx) error {
		tx.EnqueueTurn(store.Turn{
			ID: "turn_login", ConversationID: "conv_login", Kind: store.TurnReply,
			ParticipantID: "par_agent", AgentID: "mock", TriggerEventID: "evt_login", HistoryUpTo: 1,
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	admin := openDB(t, sd.Admin, 2)
	login, password := newWorkerLogin(t, admin)
	// The test's own database (sd.Admin), not base: in base the schema does not exist.
	u, err := url.Parse(sd.Admin)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(login, password)
	loginURL := pgtest.WithParams(t, u.String(), "search_path", sd.Name)

	claimer := New(openDB(t, sd.App, 2), WithWorkerDB(openDB(t, loginURL, 2)))
	turn, err := claimer.ClaimTurn(context.Background(), "worker-login-test", time.Minute)
	if err != nil {
		t.Fatalf("claim as a worker login: %v", err)
	}
	if turn == nil || turn.ID != "turn_login" {
		t.Fatalf("a worker login that is a member of robotelos_worker must claim the queued turn, got %+v", turn)
	}
	// The usage of the turn's model calls is written for this account (ADR 0041).
	if turn.AccountID != storetest.Account {
		t.Fatalf("the claimed turn belongs to account %q, want %q", turn.AccountID, storetest.Account)
	}
}

// newWorkerLogin creates a login role that is a member of robotelos_worker and not a
// superuser, and drops it when the test ends.
func newWorkerLogin(t *testing.T, admin *sql.DB) (string, string) {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	name := "wl_" + hex.EncodeToString(b)
	password := "pw_" + hex.EncodeToString(b)
	if _, err := admin.Exec(fmt.Sprintf(
		"CREATE ROLE %s LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS IN ROLE robotelos_worker", name, password)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec("DROP ROLE IF EXISTS " + name) })
	return name, password
}
