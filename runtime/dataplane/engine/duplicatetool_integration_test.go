//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A tool call that is delivered twice from one read of the run is one provider call.
//
// What is new compared with TestStaleDispatchSendsNothing: that test moves the row to DISPATCHING by
// hand and then dispatches a stale read of an effect. Here the engine itself creates the Operation
// twice and dispatches it twice from the same read, with the tool capability (mcp), so the two
// deliveries are the engine's own writes and nothing is changed by hand.
//
// The guarantee comes from three places: the stale check of a decision (commit returns errStale
// before the insert runs, so the second createOp never reaches the ON CONFLICT), the unique key
// (run_id, op_key), and the AUTHORIZED guard of markDispatching. No idempotency key reaches MCP,
// and nothing here says that an external effect happens exactly once.
func TestDuplicateDeliveryOfOneToolOperationIsOneCall(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sch.Admin, 2)
	runID, _, err := Submit(ctx, pgtest.OpenDB(t, sch.App, 2), Request{
		AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_dup", TriggerEventID: "evt_dup", Text: "call the tool",
	})
	if err != nil {
		t.Fatal(err)
	}
	provider := &staleProvider{}
	e, err := New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-B", Model: staleModel{}, Policy: staleAllow{},
		Catalog:   staleCatalog{steps.ToolKindMCP: {ID: steps.ToolKindMCP, Version: "1", Kind: taskplanner.KindQuery}},
		Providers: map[string]Provider{steps.ToolKindMCP: provider},
		Progress:  ProgressPolicy{Off: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	count := func(q string) int {
		t.Helper()
		var n int
		if err := admin.QueryRowContext(ctx, q, runID).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	read := func() *runState {
		t.Helper()
		st, err := e.load(ctx, runID)
		if err != nil {
			t.Fatal(err)
		}
		return &st
	}
	const key = "m1/t0"
	want := op{Key: key, Kind: "capability", Capability: steps.ToolKindMCP, Input: []byte(`{}`)}

	// Two creates from ONE read.
	st := read()
	if err := e.createOp(ctx, st, want); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if err := e.createOp(ctx, st, want); !errors.Is(err, errStale) {
		t.Errorf("second create from the same read returned %v, want errStale", err)
	}
	if n := count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1`); n != 1 {
		t.Fatalf("%d operation rows, want 1", n)
	}

	// Two dispatches from ONE read of the AUTHORIZED Operation.
	st = read()
	o, ok := st.Ops[key]
	if !ok || o.State != steps.StateAuthorized {
		t.Fatalf("the operation read is %+v, want AUTHORIZED", o)
	}
	if err := e.dispatch(ctx, st, o); err != nil {
		t.Fatalf("first dispatch: %v", err)
	}
	if err := e.dispatch(ctx, st, o); !errors.Is(err, errStale) {
		t.Errorf("second dispatch from the same read returned %v, want errStale", err)
	}
	if n := provider.invoked.Load(); n != 1 {
		t.Errorf("the provider was sent %d calls, want 1", n)
	}
	var attempt int
	var state string
	if err := admin.QueryRowContext(ctx, `SELECT attempt, state FROM robotelos_engine_operations WHERE run_id = $1`, runID).Scan(&attempt, &state); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if attempt != 1 || state != "SUCCEEDED" {
		t.Errorf("the row is %s/%d, want SUCCEEDED/1", state, attempt)
	}
}
