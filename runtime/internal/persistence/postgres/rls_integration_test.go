//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	"github.com/robotelos/robotelos/runtime/internal/persistence"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func newExecution(tenant, n string) persistence.NewExecution {
	a := execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion,
		ExecutionID:     execution.ExecutionID("run-" + n),
		AttemptID:       execution.AttemptID("attempt-" + n),
		FencingEpoch:    1,
		DispatchID:      execution.DispatchID("dispatch-" + n),
		PlanRef:         "lookup-plan-v1",
		OperationID:     "lookup",
		Input:           map[string]any{"query": "Robotelos"},
	}
	return persistence.NewExecution{
		TenantID: tenant, ExecutionID: a.ExecutionID, CommandID: "command-" + n,
		RequestHash: []byte("h-" + n), AgentVersionRef: "builtin.lookup.v1", Assignment: a,
	}
}

// With the roles a deployment uses, an account sees only its own executions, the
// worker claims across accounts, and neither role can do the other's work.
func TestExecutionsAreSeparatedByAccount(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))

	store, err := Open(ctx, sd.App, WithWorkerDatabaseURL(sd.Worker))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	a, err := store.Admit(ctx, newExecution("acct_a", "1"))
	if err != nil {
		t.Fatalf("admit as the application role: %v", err)
	}
	if _, err := store.Admit(ctx, newExecution("acct_b", "2")); err != nil {
		t.Fatal(err)
	}

	// Reads are scoped to the account.
	if _, err := store.Get(ctx, "acct_a", a.ExecutionID); err != nil {
		t.Fatalf("own execution: %v", err)
	}
	if _, err := store.Get(ctx, "acct_b", a.ExecutionID); !errors.Is(err, persistence.ErrNotFound) {
		t.Fatalf("another account must not see the execution: %v", err)
	}
	// Admission with an existing command id of another account is not a replay of theirs.
	if _, err := store.Get(ctx, "", a.ExecutionID); err == nil {
		t.Fatal("a read without an account must fail closed")
	}

	// The application role, with no account set, sees no row at all.
	app := pgtest.OpenDB(t, sd.App, 2)
	var n int
	if err := app.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_executions`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("no account set: %d rows (%v), want 0", n, err)
	}
	// It cannot change a state either.
	if _, err := app.ExecContext(ctx, `UPDATE robotelos_executions SET state = 'SUCCEEDED'`); err == nil {
		t.Fatal("the application role must not update executions")
	}

	// The worker claims both accounts' dispatches and finishes them.
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		claim, err := store.Claim(ctx, time.Minute)
		if err != nil {
			t.Fatalf("claim %d: %v", i, err)
		}
		seen[claim.TenantID] = true
		if err := store.Complete(ctx, claim, execution.Receipt{Result: map[string]any{"ok": true}}); err != nil {
			t.Fatalf("complete: %v", err)
		}
	}
	if !seen["acct_a"] || !seen["acct_b"] {
		t.Fatalf("the worker must serve every account: %v", seen)
	}
	done, err := store.Get(ctx, "acct_a", a.ExecutionID)
	if err != nil || done.State != execution.StateSucceeded {
		t.Fatalf("after completion: %+v %v", done, err)
	}

	// The worker cannot create an execution.
	worker := pgtest.OpenDB(t, sd.Worker, 2)
	if _, err := worker.ExecContext(ctx, `INSERT INTO robotelos_executions (tenant_id, execution_id, command_id, request_hash, agent_version_ref, state)
		VALUES ('acct_a', 'x', 'x', '\x00', 'v', 'ACCEPTED')`); err == nil {
		t.Fatal("the worker role must not create executions")
	}
}
