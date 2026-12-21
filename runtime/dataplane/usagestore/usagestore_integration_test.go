//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagestore_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/usagestore"
)

var ctx = context.Background()

type rig struct {
	app, engine, voice    *usagestore.Writer
	voicePool, enginePool *pgxpool.Pool
	reader                *usagestore.Reader
	limitsOut             *usagestore.LimitsWriter
	limitsApp             *usagestore.LimitsReader
	limitsEng             *usagestore.LimitsReader
}

// newRig migrates a private schema and opens one pool per role that touches usage rows.
func newRig(t *testing.T) rig {
	t.Helper()
	base := pgtest.BaseURL(t)
	s := pgtest.NewSchema(t, base, pgtest.MigrationsDir(t))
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
	voice, err := usagestore.NewWriter(as("robotelos_voice"))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := usagestore.NewReader(as("robotelos_usage_reader"))
	if err != nil {
		t.Fatal(err)
	}
	lw, err := usagestore.NewLimitsWriter(as("robotelos_usage_reader"))
	if err != nil {
		t.Fatal(err)
	}
	la, err := usagestore.NewLimitsReader(as("robotelos_app"))
	if err != nil {
		t.Fatal(err)
	}
	le, err := usagestore.NewLimitsReader(as("robotelos_engine"))
	if err != nil {
		t.Fatal(err)
	}
	return rig{app: app, engine: engine, voice: voice, voicePool: as("robotelos_voice"), enginePool: as("robotelos_engine"), reader: reader, limitsOut: lw, limitsApp: la, limitsEng: le}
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

func TestTheLimitStateIsReplacedWholeAndBothPlatformRolesReadIt(t *testing.T) {
	r := newRig(t)
	if _, found, err := r.limitsApp.Snapshot(ctx); err != nil || found {
		t.Fatalf("before any state: found %v, err %v", found, err)
	}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	first := usagestore.LimitState{ComputedAt: at, Limits: []usagestore.Limit{
		{AccountID: "acct_1", Reason: usagestore.ReasonSuspended},
		{AccountID: "acct_2", BlockedMembers: []string{"u-1", "u-2"}},
	}}
	if err := r.limitsOut.Replace(ctx, first); err != nil {
		t.Fatal(err)
	}
	for name, rd := range map[string]*usagestore.LimitsReader{"app": r.limitsApp, "engine": r.limitsEng} {
		got, found, err := rd.Snapshot(ctx)
		if err != nil || !found || !got.ComputedAt.Equal(at) || len(got.Limits) != 2 {
			t.Fatalf("%s read %+v found %v: %v", name, got, found, err)
		}
		if got.Limits[0].Reason != "suspended" || len(got.Limits[1].BlockedMembers) != 2 {
			t.Errorf("%s read %+v", name, got.Limits)
		}
	}
	// The next state replaces it: a lifted limit is gone, and a state without limits is still a state.
	later := at.Add(time.Minute)
	if err := r.limitsOut.Replace(ctx, usagestore.LimitState{ComputedAt: later}); err != nil {
		t.Fatal(err)
	}
	got, found, err := r.limitsApp.Snapshot(ctx)
	if err != nil || !found || len(got.Limits) != 0 || !got.ComputedAt.Equal(later) {
		t.Fatalf("after lifting everything: %+v found %v: %v", got, found, err)
	}
}

// The tables list members of every account: a platform role cannot read or change them, only the snapshot function reads them.
func TestThePlatformRolesCannotTouchTheLimitTablesDirectly(t *testing.T) {
	base := pgtest.BaseURL(t)
	s := pgtest.NewSchema(t, base, pgtest.MigrationsDir(t))
	for _, role := range []string{"robotelos_app", "robotelos_engine"} {
		pool, err := pgxpool.New(ctx, pgtest.WithParams(t, base, "search_path", s.Name, "options", "-c role="+role))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		if _, err := pool.Exec(ctx, `SELECT * FROM robotelos_usage_limits`); err == nil {
			t.Errorf("%s read the limit table", role)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM robotelos_usage_limits`); err == nil {
			t.Errorf("%s changed the limit table", role)
		}
	}
}

// A slow or second fleet agent must not put an older state over a newer one.
func TestAnOlderLimitStateNeverReplacesANewerOne(t *testing.T) {
	r := newRig(t)
	newer := time.Date(2026, 12, 6, 10, 0, 10, 0, time.UTC)
	if err := r.limitsOut.Replace(ctx, usagestore.LimitState{ComputedAt: newer, Limits: []usagestore.Limit{{AccountID: "a1", Reason: usagestore.ReasonSuspended}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.limitsOut.Replace(ctx, usagestore.LimitState{ComputedAt: newer.Add(-time.Minute)}); err != nil {
		t.Fatalf("an older state is skipped without an error: %v", err)
	}
	got, ok, err := r.limitsApp.Snapshot(ctx)
	if err != nil || !ok || !got.ComputedAt.Equal(newer) || len(got.Limits) != 1 {
		t.Fatalf("snapshot = %+v, %v, %v; the newer state must stay", got, ok, err)
	}
}

func voiceRow(account string, n int, seconds int64) usagestore.Row {
	return usagestore.Row{
		SourceKey: fmt.Sprintf("voice_%s_%d", account, n), AccountID: account, OccurredAt: time.Date(2026, 12, 7, 9, 0, n, 0, time.UTC),
		ConversationID: "conv_1", AgentID: "agent_1", MemberID: "user_1", Provider: usagestore.ProviderVoice, Model: usagestore.ModelVoice,
		TrafficClass: usagestore.TrafficLive, Status: usagestore.StatusOK, VoiceSeconds: seconds,
	}
}

func TestTheVoiceRoleWritesTheSecondsOfACallAndTheReaderSeesThem(t *testing.T) {
	r := newRig(t)
	in := voiceRow("acct_1", 1, 185)
	if stored, err := r.voice.Insert(ctx, in); err != nil || !stored {
		t.Fatalf("Insert = %v, %v; want stored", stored, err)
	}
	if stored, err := r.voice.Insert(ctx, in); err != nil || stored {
		t.Fatalf("the same call again = %v, %v; want stored once", stored, err)
	}
	rows, err := r.reader.Unreported(ctx, 10)
	if err != nil || len(rows) != 1 || rows[0] != in || !rows[0].IsVoice() {
		t.Fatalf("Unreported = %+v, %v; want the voice row of 185 seconds", rows, err)
	}
}

func TestTheVoiceRoleCanOnlyInsertForTheBoundAccountAndReadsNothing(t *testing.T) {
	r := newRig(t)
	if _, err := r.voice.Insert(ctx, voiceRow("acct_1", 1, 60)); err != nil {
		t.Fatal(err)
	}
	// The writer binds the session to the row's own account, so the policy lets it through; a pool that binds another account is
	// refused. The reader role reads, the voice role cannot.
	rd, err := usagestore.NewReader(r.voicePool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rd.Unreported(ctx, 10); err == nil {
		t.Fatal("the voice role read the usage rows")
	}
	if _, err := r.voicePool.Exec(ctx, `UPDATE robotelos_usage_events SET reported_at = now()`); err == nil {
		t.Fatal("the voice role changed a usage row")
	}
	if _, err := r.voicePool.Exec(ctx, `DELETE FROM robotelos_usage_events`); err == nil {
		t.Fatal("the voice role deleted a usage row")
	}
	tx, err := r.voicePool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', 'acct_1', true)`); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, provider, model, traffic_class, status, voice_seconds)
		VALUES ('x', 'acct_2', now(), 'robotelos', 'voice-call', 'live', 'ok', 60)`)
	// SQLSTATE 42501 is the refusal of row level security, whatever language the server speaks.
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("a row for an account the session is not bound to: %v, want a row level security refusal", err)
	}
}

func TestTheDatabaseRefusesAVoiceCallWithTokensOrNegativeSeconds(t *testing.T) {
	r := newRig(t)
	for name, stmt := range map[string]string{
		"tokens":   `INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, provider, model, traffic_class, status, voice_seconds, input_tokens) VALUES ('a', 'acct_1', now(), 'robotelos', 'voice-call', 'live', 'ok', 60, 5)`,
		"negative": `INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, provider, model, traffic_class, status, voice_seconds) VALUES ('b', 'acct_1', now(), 'robotelos', 'voice-call', 'live', 'ok', -1)`,
	} {
		if _, err := r.enginePool.Exec(ctx, stmt); err == nil {
			t.Errorf("a voice call with %s was stored", name)
		}
	}
}
