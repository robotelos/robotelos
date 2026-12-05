//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage/worker"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
	"github.com/robotelos/robotelos/usagestore"
)

// sourceOf adapts the reader of the data database to what the fleet agent's loop reads, as the agent binary does.
type sourceOf struct{ r *usagestore.Reader }

func (s sourceOf) Unreported(ctx context.Context, limit int) ([]fleet.UsageRow, error) {
	rows, err := s.r.Unreported(ctx, limit)
	out := make([]fleet.UsageRow, len(rows))
	for i, r := range rows {
		out[i] = fleet.UsageRow(r)
	}
	return out, err
}

func (s sourceOf) MarkReported(ctx context.Context, keys []string) (int64, error) {
	return s.r.MarkReported(ctx, keys)
}

// reporterOf is the control plane as the loop calls it: the coordinator of the fleets role.
type reporterOf struct {
	s     *stack.Stack
	fleet string
}

func (r reporterOf) ReportUsage(ctx context.Context, epoch string, seq int64, rows []fleet.UsageRow) ([]string, []string, error) {
	return r.s.Coordinator.ReportUsage(ctx, r.fleet, epoch, seq, rows)
}

// The whole path of one model call's usage: the row of the data database, the fleet agent's report, the control plane's
// inbox, the usage role's rating and send, and the figure on the Usage page. A replay at every step changes nothing.
func TestUsageTravelsFromTheDataDatabaseToTheUsagePage(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()

	// Two calls are recorded in the data database, as the data plane records them (the writer is the role of the engine).
	writer, err := usagestore.NewWriter(s.Env.Admin)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	for i, key := range []string{"turn_1/1/1", "turn_1/1/2"} {
		inserted, err := writer.Insert(ctx, usagestore.Row{
			SourceKey: key, AccountID: tn.Account.ID, OccurredAt: at.Add(time.Duration(i) * time.Second),
			ConversationID: "c1", TurnID: "turn_1", Attempt: 1, Provider: "ollama", Model: "m", InputTokens: 1500, OutputTokens: 500,
			TrafficClass: usagestore.TrafficLive, Status: usagestore.StatusOK,
		})
		if err != nil || !inserted {
			t.Fatalf("record %s: %v, %v", key, inserted, err)
		}
	}

	// The fleet agent reads as the usage reader and reports.
	readerPool, err := pgxpool.New(ctx, pgtest.WithParams(t, s.Env.Schema.Admin, "options", "-c role=robotelos_usage_reader"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(readerPool.Close)
	reader, err := usagestore.NewReader(readerPool)
	if err != nil {
		t.Fatal(err)
	}
	loop := &fleet.UsageLoop{Source: sourceOf{reader}, Reporter: reporterOf{s, fl.ID}, Epoch: "e1"}
	if n, err := loop.Once(ctx); err != nil || n != 2 {
		t.Fatalf("report = %d, %v; want 2 rows", n, err)
	}
	if n := s.Env.Count(`SELECT count(*) FROM robotelos_usage_events WHERE reported_at IS NOT NULL`); n != 2 {
		t.Fatalf("%d rows marked reported in the data database, want 2", n)
	}
	if n := s.Env.Count(`SELECT count(*) FROM usage_inbox`); n != 2 {
		t.Fatalf("%d rows in the inbox, want 2", n)
	}
	if n, err := loop.Once(ctx); err != nil || n != 0 {
		t.Fatalf("a second pass reported %d rows, %v; want none", n, err)
	}

	// The usage role provisions the customer and forwards. The administrator has set 1,000 credits a month.
	w, err := worker.New(s.Env.Control, s.Meter, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	admin := s.Env.NewAccount().Owner.ID
	s.SetPlatformAdmin(admin)
	if _, err := s.Usage.SetAllowance(ctx, admin, tn.Account.ID, 1000, 0); err != nil {
		t.Fatal(err)
	}
	if err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}

	// Each call is 2,000 tokens: 2 credits at the default of one credit per thousand tokens.
	r, err := s.Usage.GetUsage(ctx, tn.Owner)
	if err != nil || r.Used != 4 || r.Balance != 996 || r.Allowance != 1000 {
		t.Fatalf("report = %+v, %v; want 4 used, 996 left of 1000", r, err)
	}
	if n := s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE forwarded_at IS NOT NULL`); n != 2 {
		t.Fatalf("%d rows forwarded, want 2", n)
	}

	// A replay of the whole path (the agent loses its acknowledgement, the control plane reports twice) counts nothing twice.
	s.Env.Exec(`UPDATE robotelos_usage_events SET reported_at = NULL`)
	if _, err := loop.Once(ctx); err != nil {
		t.Fatal(err)
	}
	s.Env.Exec(`UPDATE usage_inbox SET forwarded_at = NULL`)
	if err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if r, _ = s.Usage.GetUsage(ctx, tn.Owner); r.Used != 4 {
		t.Fatalf("after the replay used = %v, want 4: a row counted twice", r.Used)
	}
}
