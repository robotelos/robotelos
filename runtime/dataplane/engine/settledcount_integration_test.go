//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Settling the same call twice, each time from a fresh read, writes one row and counts one refusal:
// the counter follows the row, not the call.
func TestSettlingTheSameCallTwiceCountsOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	o := obstest.New(t)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sch.Admin, 2)
	runID, _, err := Submit(ctx, pgtest.OpenDB(t, sch.App, 2), Request{
		AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_settle", TriggerEventID: "evt_settle", Text: "call the tool",
	})
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-B", Model: staleModel{}, Policy: staleAllow{},
		Catalog:   staleCatalog{steps.ToolKindMCP: {ID: steps.ToolKindMCP, Version: "1", Kind: taskplanner.KindQuery}},
		Providers: map[string]Provider{steps.ToolKindMCP: &staleProvider{}},
		Progress:  ProgressPolicy{Off: true}, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		st, err := e.load(ctx, runID)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.insertSettledOp(ctx, &st, "m1/t0", []byte(`{}`), steps.ReasonNotAllowed, refusalText[steps.ReasonNotAllowed]); err != nil {
			t.Fatalf("settle %d: %v", i+1, err)
		}
	}
	var rows int
	if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1`, runID).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("%d rows, %v, want 1", rows, err)
	}
	if n := o.Count("robotelos.react.tool.calls", "robotelos.outcome", "denied", "robotelos.reason", "not_allowed"); n != 1 {
		t.Errorf("denied{not_allowed} = %d after two settlements, want 1", n)
	}
}
