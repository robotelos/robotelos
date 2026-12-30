//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// roundTrips is what one database handle asked of PostgreSQL.
type roundTrips struct{ Query, Exec, Begin, Commit, Rollback int64 }

type tally struct{ query, exec, begin, commit, rollback atomic.Int64 }

func (c *tally) read() roundTrips {
	return roundTrips{c.query.Load(), c.exec.Load(), c.begin.Load(), c.commit.Load(), c.rollback.Load()}
}

// countingConnector counts the statements and transactions of its connections. The embedded pgx
// connection keeps everything else, NamedValueChecker included; the ping of ResetSession stays
// inside pgx and is not counted.
type countingConnector struct {
	driver.Connector
	n *tally
}

func (c countingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, fmt.Errorf("counting connector: connect: %w", err)
	}
	return countingConn{conn.(*stdlib.Conn), c.n}, nil
}

type countingConn struct {
	*stdlib.Conn
	n *tally
}

func (c countingConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.n.query.Add(1)
	rows, err := c.Conn.QueryContext(ctx, q, args)
	if err != nil {
		return nil, fmt.Errorf("counting connection: query: %w", err)
	}
	return rows, nil
}

func (c countingConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	c.n.exec.Add(1)
	res, err := c.Conn.ExecContext(ctx, q, args)
	if err != nil {
		return nil, fmt.Errorf("counting connection: exec: %w", err)
	}
	return res, nil
}

func (c countingConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.n.begin.Add(1)
	tx, err := c.Conn.BeginTx(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("counting connection: begin: %w", err)
	}
	return countingTx{tx, c.n}, nil
}

type countingTx struct {
	driver.Tx
	n *tally
}

func (t countingTx) Commit() error {
	t.n.commit.Add(1)
	if err := t.Tx.Commit(); err != nil {
		return fmt.Errorf("counting transaction: commit: %w", err)
	}
	return nil
}

func (t countingTx) Rollback() error {
	t.n.rollback.Add(1)
	if err := t.Tx.Rollback(); err != nil {
		return fmt.Errorf("counting transaction: rollback: %w", err)
	}
	return nil
}

// countedRun submits one run, drives it to COMPLETED with RunOnce and returns what the engine's own
// database handle did. Every pass claims the run: the test waits, on another handle, until it is due.
func countedRun(t *testing.T, w *world, submit func() string, sm engine.StepModel) roundTrips {
	t.Helper()
	cfg, err := pgx.ParseConfig(w.sch.Engine)
	if err != nil {
		t.Fatal(err)
	}
	n := &tally{}
	db := sql.OpenDB(countingConnector{stdlib.GetConnector(*cfg), n})
	t.Cleanup(func() { _ = db.Close() })
	e := w.reactEngine("engine-counted", engine.Hooks{}, sm, func(c *engine.Config) {
		c.DB, c.Lease, c.AbandonPoll = db, time.Minute, time.Hour
	})
	runID := submit()
	for range 32 {
		if w.runStatus(runID) == "COMPLETED" {
			return n.read()
		}
		w.eventually("the run to be due", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE run_id = $1 AND wake_at <= now() AND lease_until IS NULL`, runID) == 1
		})
		if _, err := e.RunOnce(w.ctx); err != nil {
			t.Fatalf("the pass failed: %v", err)
		}
	}
	t.Fatalf("the run did not complete: %s, operations %s", w.runStatus(runID), w.opsOf(runID))
	return roundTrips{}
}

func TestAReactAndAGoalRunMakeAKnownNumberOfDatabaseRoundTrips(t *testing.T) {
	t.Run("react", func(t *testing.T) {
		w := newWorld(t)
		w.agents = &fakeAgents{agent: reactAgent()}
		got := countedRun(t, w, func() string {
			runID, _ := w.submitReact("What is the capital of France?")
			return runID
		}, answering(capitalAnswer))
		// Six passes over the run. Before the goal-only reads were skipped: 70 queries, 7 more per pass.
		if want := (roundTrips{Query: 28, Exec: 15, Begin: 7, Commit: 7}); got != want {
			t.Errorf("a one-step react run made %+v, want %+v", got, want)
		}
	})
	t.Run("goal", func(t *testing.T) {
		w := newWorld(t, ReserveProposal)
		got := countedRun(t, w, func() string {
			conv, err := w.client.Start(w.ctx, "concierge", "Chat")
			if err != nil {
				t.Fatal(err)
			}
			runID, _, err := engine.Submit(w.ctx, w.appDB(), engine.Request{
				Origin: engine.Origin{Principal: "par_test"}, AccountID: alice.Account, ConversationID: conv.ID(), TriggerEventID: conv.ID() + "/1",
				AgentID: "concierge", Text: "Book a table for two at 19:00",
			})
			if err != nil {
				t.Fatal(err)
			}
			return runID
		}, nil)
		// One query and one exec more than before superseding capabilities: the decide transaction takes the
		// per-conversation lock and reads the resources a superseding step released (design-superseding-capabilities.md).
		// One query and one exec more for a capability with a lasting effect (ADR 0052 decisions 4 and 5): the step reads whether an
		// earlier booking of the conversation was undone, and the achieved goal keeps its effect.
		if want := (roundTrips{Query: 127, Exec: 31, Begin: 12, Commit: 12}); got != want {
			t.Errorf("a one-step goal run made %+v, want %+v", got, want)
		}
	})
}
