//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const (
	poolAccountA = "acct_pool_a"
	poolAccountB = "acct_pool_b"
)

// poolProbe reads, on the one connection of the application pool, what a statement without a scope of its own sees.
type poolProbe struct {
	t     *testing.T
	app   *sql.DB // robotelos_app, one connection
	admin *sql.DB
	pid   int
}

// check runs right after a call returned and before the next one: the setting is empty and account A's runs are invisible
// to an unscoped read; the admin, which row-level security does not bind, sees want of them.
func (p *poolProbe) check(step string, want int) {
	p.t.Helper()
	ctx := p.t.Context()
	var setting, user string
	var pid, runs int
	if err := p.app.QueryRowContext(ctx, `
		SELECT COALESCE(current_setting('robotelos.account_id', true), ''), current_user::text, pg_backend_pid(),
		       (SELECT count(*) FROM robotelos_engine_runs WHERE account_id = $1)`, poolAccountA).Scan(&setting, &user, &pid, &runs); err != nil {
		p.t.Fatalf("%s: probe: %v", step, err)
	}
	if setting != "" || runs != 0 {
		p.t.Fatalf("%s: the reused connection still carries account %q: an unscoped read saw %d runs of account A", step, setting, runs)
	}
	if user != "robotelos_app" {
		p.t.Fatalf("%s: the probe runs as %q, want robotelos_app", step, user)
	}
	if p.pid == 0 {
		p.pid = pid
	} else if pid != p.pid {
		p.t.Fatalf("%s: backend %d, want the same connection %d as before", step, pid, p.pid)
	}
	if open := p.app.Stats().OpenConnections; open != 1 {
		p.t.Fatalf("%s: the pool has %d connections, want 1", step, open)
	}
	var adminRuns int
	if err := p.admin.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_engine_runs WHERE account_id = $1`, poolAccountA).Scan(&adminRuns); err != nil {
		p.t.Fatalf("%s: admin probe: %v", step, err)
	}
	if adminRuns != want {
		p.t.Fatalf("%s: the admin sees %d runs of account A, want %d", step, adminRuns, want)
	}
}

// Issue #410, track D: Submit and LineageRoot bind the account for the transaction only. On an application pool of one
// connection, a committed, a refused and a read-only call of account A leave the connection without A's scope, and the next
// call, of account B, does not see A's runs.
func TestAReusedConnectionDoesNotCarryTheAccountToTheNextSubmit(t *testing.T) {
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// A person of account A starts as many goals as a rate of seeded allows, on another pool, so the one connection under test has
	// served no request yet.
	const seeded = 5
	ada := Origin{Principal: "user:ada"}
	seed := pgtest.OpenDB(t, sch.App, 2)
	for i := range seeded {
		if _, _, err := Submit(ctx, seed, Request{AccountID: poolAccountA, ConversationID: "conv_full", TriggerEventID: fmt.Sprintf("evt_full_%d", i), AgentID: "concierge", Origin: ada, Text: "x", AdmissionsPerMinute: seeded}); err != nil {
			t.Fatal(err)
		}
	}
	app := pgtest.OpenDB(t, sch.App, 1)
	app.SetMaxIdleConns(1)
	app.SetConnMaxLifetime(0)
	app.SetConnMaxIdleTime(0)
	p := &poolProbe{t: t, app: app, admin: pgtest.OpenDB(t, sch.Admin, 2)}
	p.check("before any call", seeded)

	first := Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: poolAccountA, ConversationID: "conv_a", TriggerEventID: "evt_a", Text: "book a table"}
	if _, created, err := Submit(ctx, app, first); err != nil || !created {
		t.Fatalf("submit: created=%v, %v", created, err)
	}
	p.check("after a committed Submit", seeded+1)

	if _, created, err := Submit(ctx, app, first); err != nil || created {
		t.Fatalf("submit again: created=%v, %v", created, err)
	}
	p.check("after a repeated Submit", seeded+1)

	if _, _, err := Submit(ctx, app, Request{AccountID: poolAccountA, ConversationID: "conv_full", TriggerEventID: "evt_full_more", AgentID: "concierge", Origin: ada, Text: "x", AdmissionsPerMinute: seeded}); !errors.Is(err, ErrAdmissionRate) {
		t.Fatalf("submit beyond the rate: %v, want ErrAdmissionRate", err)
	}
	p.check("after a refused Submit (rolled back)", seeded+1)

	if root, ok, err := LineageRoot(ctx, app, poolAccountA, "conv_a"); err != nil || !ok || root != "conv_a" {
		t.Fatalf("lineage root of account A: %q, %v, %v", root, ok, err)
	}
	p.check("after a read (LineageRoot)", seeded+1)

	// The next calls on the same connection are account B's.
	if _, created, err := Submit(ctx, app, Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: poolAccountB, ConversationID: "conv_b", TriggerEventID: "evt_b", Text: "x"}); err != nil || !created {
		t.Fatalf("submit of account B: created=%v, %v", created, err)
	}
	if root, ok, err := LineageRoot(ctx, app, poolAccountB, "conv_a"); err != nil || ok {
		t.Fatalf("account B reads the lineage root of A's conversation: %q, %v, %v", root, ok, err)
	}
	p.check("after account B's calls", seeded+1)
}
