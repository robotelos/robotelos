//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagestore_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/pgtest"
	"github.com/robotelos/robotelos/usagestore"
)

var ctx = context.Background()

type rig struct {
	app, engine *usagestore.Writer
	reader      *usagestore.Reader
}

// newRig migrates a private schema and opens one pool per role that touches usage rows.
func newRig(t *testing.T) rig {
	t.Helper()
	base := pgtest.BaseURL(t)
	s := pgtest.NewSchema(t, base, pgtest.MigrationsDir)
	as := func(role string) *pgxpool.Pool {
		pool, err := pgxpool.New(ctx, pgtest.WithParams(t, base, "search_path", s.Name, "options", "-c role="+role))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		return pool
	}
	app, err := usagestore.NewWriter(as("robotelos_app"))
	if err != nil {
		t.Fatal(err)
	}
	engine, err := usagestore.NewWriter(as("robotelos_engine"))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := usagestore.NewReader(as("robotelos_usage_reader"))
	if err != nil {
		t.Fatal(err)
	}
	return rig{app: app, engine: engine, reader: reader}
}

func row(account string, n int) usagestore.Row {
	return usagestore.Row{
		SourceKey: fmt.Sprintf("turn_%s_%d/1/1", account, n), AccountID: account,
		OccurredAt:     time.Date(2026, 12, 4, 10, 0, n, 0, time.UTC),
		ConversationID: "conv_1", TurnID: fmt.Sprintf("turn_%s_%d", account, n), Attempt: 1, AgentID: "agent_1", MemberID: "user_1",
		Provider: "openai", Model: "gpt-x", InputTokens: 10, OutputTokens: 5, CachedInputTokens: 2, ReasoningTokens: 1,
		TrafficClass: usagestore.TrafficLive, Status: usagestore.StatusOK,
	}
}

func TestTheSameCallWrittenTwiceStoresOneRow(t *testing.T) {
	r := newRig(t)
	in := row("acct_1", 1)
	first, err := r.app.Insert(ctx, in)
	if err != nil || !first {
		t.Fatalf("first Insert = %v, %v; want stored", first, err)
	}
	again, err := r.app.Insert(ctx, in)
	if err != nil || again {
		t.Fatalf("second Insert = %v, %v; want already stored, no error", again, err)
	}
	rows, err := r.reader.Unreported(ctx, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("Unreported = %d rows, %v; want 1", len(rows), err)
	}
	if rows[0] != in {
		t.Fatalf("stored %+v, want %+v", rows[0], in)
	}
}

func TestTheEngineRoleWritesToo(t *testing.T) {
	r := newRig(t)
	if ok, err := r.engine.Insert(ctx, row("acct_1", 1)); err != nil || !ok {
		t.Fatalf("engine Insert = %v, %v; want stored", ok, err)
	}
}

func TestTheReaderSeesEveryAccountAndMarksRowsOneByOne(t *testing.T) {
	r := newRig(t)
	rows := []usagestore.Row{row("acct_1", 1), row("acct_2", 2), row("acct_1", 3)}
	for _, in := range rows {
		if _, err := r.app.Insert(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.reader.Unreported(ctx, 10)
	if err != nil || len(got) != 3 {
		t.Fatalf("Unreported = %d rows, %v; want 3 across two accounts", len(got), err)
	}
	// The newest row is acknowledged first: the older ones stay (no cursor that could skip them).
	n, err := r.reader.MarkReported(ctx, []string{rows[2].SourceKey})
	if err != nil || n != 1 {
		t.Fatalf("MarkReported = %d, %v; want 1", n, err)
	}
	got, err = r.reader.Unreported(ctx, 10)
	if err != nil || len(got) != 2 || got[0].SourceKey != rows[0].SourceKey || got[1].SourceKey != rows[1].SourceKey {
		t.Fatalf("Unreported = %+v, %v; want the two older rows in time order", got, err)
	}
	if n, err = r.reader.MarkReported(ctx, []string{rows[2].SourceKey, "unknown/1/1"}); err != nil || n != 0 {
		t.Fatalf("marking again = %d, %v; want 0 and no error", n, err)
	}
}

func TestTheEnvironmentOfARowIsStoredAndReadBack(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	for i, env := range []string{"", "dev", "stg", "prod"} {
		x := row("acct_env", i)
		x.Environment = env
		if _, err := r.engine.Insert(ctx, x); err != nil {
			t.Fatalf("environment %q: %v", env, err)
		}
	}
	got, err := r.reader.Unreported(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, x := range got {
		if x.AccountID == "acct_env" {
			seen[x.Environment] = true
		}
	}
	for _, env := range []string{"", "dev", "stg", "prod"} {
		if !seen[env] {
			t.Errorf("a row of environment %q did not come back", env)
		}
	}
}

func TestUnreportedHonoursTheLimit(t *testing.T) {
	r := newRig(t)
	for i := 1; i <= 3; i++ {
		if _, err := r.app.Insert(ctx, row("acct_1", i)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.reader.Unreported(ctx, 2)
	if err != nil || len(got) != 2 {
		t.Fatalf("Unreported(2) = %d rows, %v; want 2", len(got), err)
	}
}

func TestARowTheDatabaseRefusesIsNotStored(t *testing.T) {
	r := newRig(t)
	// The writer binds the session to the row's account, so a row cannot name another one; a row
	// with a negative count is refused by the database, not stored.
	bad := row("acct_1", 1)
	bad.InputTokens = -1
	if _, err := r.app.Insert(ctx, bad); err == nil {
		t.Fatal("a negative count was stored")
	}
}
