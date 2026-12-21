//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Faults set up inside the database, from a second session, in the test schema
// only (docs/architecture/fault-injection-strategy.md, Tier 1). They need no
// code in the store: the store meets them as any application would.

// A deferred constraint trigger fails the transaction at COMMIT, after every
// statement of it has run. Nothing of that transaction may remain: no event, no
// receipt. The same command id, retried once the fault is gone, is applied once.
func TestFailedCommitLeavesNothingBehindAndTheRetryIsAppliedOnce(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	admin := openDB(t, sd.Admin, 5)
	mustExec(t, admin, fmt.Sprintf(`
		CREATE TABLE %[1]s.fault_control (armed boolean NOT NULL);
		INSERT INTO %[1]s.fault_control VALUES (false);
		CREATE FUNCTION %[1]s.fault_fail_commit() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$
		BEGIN
			IF NEW.command_id LIKE 'fail-%%' AND (SELECT armed FROM %[1]s.fault_control) THEN
				RAISE EXCEPTION 'injected: commit refused' USING ERRCODE = '40001';
			END IF;
			RETURN NULL;
		END $$;
		CREATE CONSTRAINT TRIGGER fault_fail_commit AFTER INSERT ON %[1]s.robotelos_command_receipts
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION %[1]s.fault_fail_commit();`, sd.Name))

	srv := newServerCfg(t, sd.newStore(t), mockagent.Agent{Delay: time.Hour}, nil)
	t.Cleanup(srv.Close)
	c := connect(t, srv)
	created, err := c.CreateConversation(tctx(t), "create-pgf", "mock", "pgf")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	conv := created.ConversationID
	keepEvidence(t, admin, conv, 0)

	mustExec(t, admin, fmt.Sprintf(`UPDATE %s.fault_control SET armed = true`, sd.Name))
	rcp, ferr := c.SendText(tctx(t), conv, "fail-1", "hello")
	if ferr == nil && rcp.Disposition == protocol.Accepted {
		t.Fatalf("the command was accepted although its commit was refused: %+v", rcp)
	}
	if ferr == nil && rcp.Disposition == protocol.Rejected {
		t.Fatalf("an infrastructure failure at commit was reported as a rejection: %+v", rcp)
	}
	if n := messagesFrom(t, admin, conv, alice.ID); n != 0 {
		t.Fatalf("%d messages remain from a transaction whose commit failed, want 0", n)
	}
	var receipts int
	if err := admin.QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_command_receipts WHERE command_id = 'fail-1'`).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != 0 {
		t.Fatalf("%d receipts remain from a failed commit, want 0", receipts)
	}

	mustExec(t, admin, fmt.Sprintf(`UPDATE %s.fault_control SET armed = false`, sd.Name))
	retry, err := c.SendText(tctx(t), conv, "fail-1", "hello")
	if err != nil || retry.Disposition != protocol.Accepted {
		t.Fatalf("retry after the fault: %+v %v", retry, err)
	}
	if n := messagesFrom(t, admin, conv, alice.ID); n != 1 {
		t.Fatalf("the command is in the journal %d times, want exactly 1", n)
	}
	journal(t, admin, conv) // fails on a gap
}

// The database terminates the engine's connections (pg_terminate_backend), as a
// failover or an operator would, while clients write. Every acknowledged command
// is in the journal exactly once, the sequence has no gap, and every turn ends
// done.
func TestTerminatedBackendsWhileClientsWrite(t *testing.T) {
	base := baseURL(t)
	sd := newSchema(t, base)
	admin := openDB(t, sd.Admin, 5)
	engine := schemaDB{pgtest.Schema{
		Name:   sd.Name,
		App:    pgtest.WithParams(t, sd.App, "application_name", "engine"),
		Worker: pgtest.WithParams(t, sd.Worker, "application_name", "engine"),
	}}
	srv := newServerCfg(t, engine.newStore(t, WithLockTimeout(2*time.Second)), mockagent.Agent{Delay: 10 * time.Millisecond}, func(c *server.Config) {
		c.Workers = 3
		c.TurnLease = time.Second
		c.MaxTurnAttempts = 25
	})
	t.Cleanup(srv.Close)

	dial := func(ctx context.Context) (*client.Client, error) {
		a, b := transport.Pipe()
		go func() { _ = srv.Serve(context.Background(), b, alice) }()
		c := client.New(a)
		if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "pgf"}}); err != nil {
			_ = c.Close()
			return nil, err
		}
		return c, nil
	}
	policy := client.RetryPolicy{MaxAttempts: 15, BaseDelay: 20 * time.Millisecond, MaxDelay: 300 * time.Millisecond, AttemptTimeout: 5 * time.Second}
	setup := client.NewReliable(dial, policy)
	t.Cleanup(func() { _ = setup.Close() })
	createCmd, _ := json.Marshal(protocol.CreateConversationContent{Kind: "direct", Participants: []protocol.ParticipantRef{{AgentID: "mock"}}})
	created, err := setup.Command(tctx(t), protocol.Command{CommandID: "create-term", Type: protocol.CmdCreateConversation, Content: createCmd})
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	conv := created.ConversationID
	keepEvidence(t, admin, conv, 0)

	stop := make(chan struct{})
	var killer sync.WaitGroup
	killed := 0
	killer.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(150 * time.Millisecond):
				var n int
				_ = admin.QueryRowContext(context.Background(), `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE application_name = 'engine' AND pid <> pg_backend_pid()`).Scan(&n)
				killed += n
			}
		}
	})

	const writers, each = 3, 25
	var mu sync.Mutex
	acknowledged := map[string]bool{}
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			r := client.NewReliable(dial, policy)
			defer func() { _ = r.Close() }()
			for i := range each {
				id := fmt.Sprintf("term-%d-%d", w, i)
				rcp, err := r.SendText(context.Background(), conv, id, "x")
				if err == nil && rcp.Disposition == protocol.Accepted {
					mu.Lock()
					acknowledged[id] = true
					mu.Unlock()
				}
				time.Sleep(40 * time.Millisecond)
			}
		})
	}
	wg.Wait()
	close(stop)
	killer.Wait()
	if killed == 0 {
		t.Fatal("no backend was terminated: the test did not exercise the fault")
	}
	t.Logf("%d backends terminated, %d of %d commands acknowledged", killed, len(acknowledged), writers*each)

	waitFor(t, "every turn to finish", 60*time.Second, func() bool { return undoneTurns(t, admin) == 0 })
	events := journal(t, admin, conv) // fails on a gap
	for _, e := range events {
		if e.Type == protocol.TypeOutcome {
			t.Fatalf("an outcome event appeared (%s): an infrastructure error was turned into an agent failure", e.Content)
		}
	}
	rows, err := admin.QueryContext(t.Context(), `SELECT command_id, count(*) FROM robotelos_conversation_events WHERE conversation_id = $1 AND event_type = 'robotelos.message' AND origin <> '' GROUP BY command_id`, conv)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	seen := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			t.Fatal(err)
		}
		seen[id] = n
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("command %s is in the journal %d times, want 1", id, n)
		}
	}
	for id := range acknowledged {
		if seen[id] != 1 {
			t.Fatalf("command %s was acknowledged but is in the journal %d times", id, seen[id])
		}
	}
}

func mustExec(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), q); err != nil {
		t.Fatalf("%v\n%s", err, strings.TrimSpace(q))
	}
}

func messagesFrom(t *testing.T, db *sql.DB, conv, sender string) int {
	t.Helper()
	n := 0
	for _, e := range journal(t, db, conv) {
		if e.Type == protocol.TypeMessage && e.Sender == sender {
			n++
		}
	}
	return n
}
