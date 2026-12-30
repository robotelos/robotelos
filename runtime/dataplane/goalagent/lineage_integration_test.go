//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/suites/scenarios"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A turn in a successor conversation submits its run with the lineage root of its predecessor (design-cancel-with-approval.md 3.6).

const lineageText = "please reserve a table for two at seven"

type lineageWorld struct {
	st    *postgres.Store
	app   *sql.DB
	admin *sql.DB
}

func newLineageWorld(t *testing.T) *lineageWorld {
	t.Helper()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	app := pgtest.OpenDB(t, sch.App, 4)
	st := postgres.New(app)
	t.Cleanup(func() { _ = st.Close() })
	return &lineageWorld{st: st, app: app, admin: pgtest.OpenDB(t, sch.Admin, 2)}
}

// seed creates a conversation of acct_1 with an owner and the agent; predecessor links it to an earlier segment.
func (w *lineageWorld) seed(t *testing.T, id, predecessor string) {
	t.Helper()
	const account = "acct_1"
	ev := func(eventID, typ, stateKey string, content any) protocol.Event {
		raw, err := json.Marshal(content)
		if err != nil {
			t.Fatal(err)
		}
		return protocol.Event{EventID: eventID, ConversationID: id, Type: typ, Sender: "par_owner", CreatedAt: "2026-01-01T00:00:00Z", Content: raw, StateKey: &stateKey}
	}
	key := store.ReceiptKey{Sender: "par_owner", CommandID: "create-" + id}
	existing, err := w.st.Create(store.WithAccount(t.Context(), account), key, id, func(tx store.Tx) error {
		_, err := tx.Append("par_owner", key.CommandID, []protocol.Event{
			ev(id+"_c", protocol.TypeConversation, "", protocol.ConversationContent{Kind: "direct", ConversationVersion: 1, HomeAccount: account, Predecessor: predecessor}),
			ev(id+"_o", protocol.TypeParticipant, "par_owner", protocol.ParticipantContent{Kind: "member", Role: "owner", Membership: "join", Verification: "authenticated"}),
			ev(id+"_a", protocol.TypeParticipant, "par_agent", protocol.ParticipantContent{
				Kind: "agent", Role: "participant", Membership: "join", Verification: "authenticated", Agent: &protocol.AgentRef{AgentID: "concierge"},
			}),
		})
		return err
	})
	if err != nil || existing != nil {
		t.Fatalf("seed %s: %v %v", id, existing, err)
	}
}

func (w *lineageWorld) agent(interpretation string) *Agent {
	return &Agent{
		Conversations: w.st, DB: w.app, AgentID: "concierge",
		Interpreter: &interaction.Interpreter{Model: scenarios.NewScriptedInterpreter().On(lineageText, interpretation)},
		Narrator:    &narrator.Narrator{Model: scenarios.NewScriptedNarrator().On(lineageText, "I am looking into it.")},
	}
}

func lineageMessage(t *testing.T, conversation string) []protocol.Event {
	t.Helper()
	raw, err := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(lineageText)}})
	if err != nil {
		t.Fatal(err)
	}
	return []protocol.Event{{EventID: "evt_turn", ConversationID: conversation, Type: protocol.TypeMessage, Sender: "par_owner", CreatedAt: "2026-01-01T00:01:00Z", Content: raw}}
}

func TestATurnInASuccessorStoresThePredecessorsRoot(t *testing.T) {
	w := newLineageWorld(t)
	w.seed(t, "conv_a", "")
	w.seed(t, "conv_b", "conv_a")
	// conv_a itself took the root of an earlier segment: its stored root is not its id.
	if _, _, err := engine.Submit(t.Context(), w.app, engine.Request{AgentID: "agent", Origin: engine.Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_a", TriggerEventID: "evt_a", Text: "x", LineageRoot: "conv_root"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.agent(scenarios.InterpretWork).Reply(t.Context(), lineageMessage(t, "conv_b")); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	var root sql.NullString
	if err := w.admin.QueryRowContext(t.Context(), `SELECT lineage_root FROM robotelos_engine_runs WHERE conversation_id = 'conv_b'`).Scan(&root); err != nil {
		t.Fatalf("the run of conv_b: %v", err)
	}
	if root.String != "conv_root" {
		t.Errorf("the run of conv_b stored the root %q, want conv_a's stored root conv_root", root.String)
	}
}

type failingRoots struct{ err error }

func (f failingRoots) segment(context.Context, string) (string, string, error) {
	return "", "", f.err
}

func (f failingRoots) runRoot(context.Context, string, string) (string, bool, error) {
	return "", false, f.err
}

// A request for other work while a question is open closes the question only when the run can be submitted: a failed read of the lineage
// fails the turn and leaves the question open.
func TestAFailedRootReadLeavesTheOpenQuestionOpen(t *testing.T) {
	w := newLineageWorld(t)
	w.seed(t, "conv_a", "")
	w.seed(t, "conv_b", "conv_a")
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{AgentID: "agent", Origin: engine.Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_b", Text: "book a table"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
		VALUES ('wait_1', 'acct_1', 'conv_b', $1, 'INPUT', 'book a table', '{"ask":[{"field":"party_size","description":"how many people"}]}', 1, now() + interval '1 hour')`, runID); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("connection reset")
	a := w.agent(scenarios.InterpretWork)
	a.lineage = failingRoots{err: boom}
	if _, err := a.Reply(t.Context(), lineageMessage(t, "conv_b")); !errors.Is(err, boom) {
		t.Fatalf("Reply = %v, want the failed read", err)
	}
	var status string
	if err := w.admin.QueryRowContext(t.Context(), `SELECT status FROM robotelos_engine_waits WHERE wait_id = 'wait_1'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "OPEN" {
		t.Errorf("the question is %s, want OPEN", status)
	}
	var runs int
	if err := w.admin.QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_engine_runs WHERE conversation_id = 'conv_b'`).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Errorf("%d runs in conv_b, want only the one that asked", runs)
	}
}
