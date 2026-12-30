//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A settlement whose reason has no refusal text is not recorded: the run stops instead. A settlement for lack of a
// revision is recorded, and the run goes on.
func TestOnlyAKnownSettlementReasonIsRecorded(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	o := obstest.New(t)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sch.Admin, 2)
	e, err := New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-B", Model: staleModel{}, Policy: staleAllow{},
		Catalog:   staleCatalog{steps.ToolKindMCP: {ID: steps.ToolKindMCP, Version: "1", Kind: taskplanner.KindQuery}},
		Providers: map[string]Provider{steps.ToolKindMCP: &staleProvider{}},
		Progress:  ProgressPolicy{Off: true}, Telemetry: o.Providers,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		reason, want string
	}{
		{steps.ReasonNoRevision, "FAILED|0|" + steps.ReasonNoRevision},
		{"made_up_reason", ""},
	} {
		runID, _, err := Submit(ctx, pgtest.OpenDB(t, sch.App, 2), Request{
			AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_" + tc.reason, TriggerEventID: "evt_" + tc.reason, Text: "call the tool",
		})
		if err != nil {
			t.Fatal(err)
		}
		st, err := e.load(ctx, runID)
		if err != nil {
			t.Fatal(err)
		}
		req := steps.Invoke{Key: "m1/t0", Tool: steps.ToolKindMCP, Input: []byte(`{}`), Local: &steps.Settled{State: steps.StateFailed, Reason: tc.reason}}
		if _, err := e.invokeTool(ctx, &st, req, react.Spec{}); err != nil {
			t.Fatalf("%s: %v", tc.reason, err)
		}
		var got string
		_ = admin.QueryRowContext(ctx, `SELECT coalesce(max(state || '|' || attempt || '|' || error), '') FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'm1/t0'`, runID).Scan(&got)
		if got != tc.want {
			t.Errorf("%s: the call is %q, want %q", tc.reason, got, tc.want)
		}
		var stops int
		if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND op_key LIKE 'r/stop/%'`, runID).Scan(&stops); err != nil {
			t.Fatal(err)
		}
		if wantStops := map[bool]int{true: 0, false: 1}[tc.want != ""]; stops != wantStops {
			t.Errorf("%s: %d stops, want %d", tc.reason, stops, wantStops)
		}
	}
}
