//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// owners reads the owner columns of one row of a table keyed by its id column.
func owners(t *testing.T, db *sql.DB, table, idColumn, id string) (env, agent, principal sql.NullString) {
	t.Helper()
	if err := db.QueryRowContext(context.Background(), `SELECT owner_environment, owner_agent, owner_principal FROM `+table+` WHERE `+idColumn+` = $1`, id).
		Scan(&env, &agent, &principal); err != nil {
		t.Fatalf("read the owner of %s: %v", id, err)
	}
	return env, agent, principal
}

// TestOpenWorkFromBeforeTheOwnerGetsItsOwnerAndTheEngineGivesItsEnvironment is ADR 0065 decision 10: open runs, goals and standing goals
// that were stored before the owner was recorded get the principal and agent of their request from the migration, and the environment
// from the engine that finds them; ended work and work asked without a principal stay without an owner.
func TestOpenWorkFromBeforeTheOwnerGetsItsOwnerAndTheEngineGivesItsEnvironment(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sch.Admin, 2)
	engineDB := pgtest.OpenDB(t, sch.Engine, 2)

	// Rows as they were stored before the owner columns: no owner.
	for _, q := range []string{
		`INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision)
		 VALUES ('goal_open', 'acct_1', 'conv_1', 'a table', '[]', 'ACTIVE', 1, 1), ('goal_done', 'acct_1', 'conv_1', 'a taxi', '[]', 'ACHIEVED', 1, 1)`,
		`INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, goal_id, status) VALUES
		 ('run_open', 'acct_1', 'conv_1', '{"agent_id":"concierge","origin":{"Subject":"user:ada"}}', 'goal_open', 'RUNNING'),
		 ('run_paused', 'acct_1', 'conv_1', '{"agent_id":"concierge","origin":{"Subject":"user:ada"}}', NULL, 'PAUSED'),
		 ('run_done', 'acct_1', 'conv_1', '{"agent_id":"concierge","origin":{"Subject":"user:ada"}}', 'goal_done', 'COMPLETED'),
		 ('run_anonymous', 'acct_1', 'conv_2', '{"agent_id":"concierge","origin":{}}', NULL, 'RUNNING'),
		 ('run_noagent', 'acct_1', 'conv_3', '{"origin":{"Subject":"user:bo"}}', NULL, 'RUNNING')`,
		`INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, agent_id, request, every_seconds, next_slot_at, until_at, status) VALUES
		 ('std_open', 'acct_1', 'conv_1', 'concierge', '{"origin":{"Subject":"user:ada"}}', 3600, now(), now() + interval '1 day', 'ACTIVE'),
		 ('std_over', 'acct_1', 'conv_1', 'concierge', '{"origin":{"Subject":"user:ada"}}', 3600, now(), now() + interval '1 day', 'ENDED')`,
	} {
		if _, err := admin.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	// The migration runs again over them; it only fills rows that have no owner, so running it twice is the same as once.
	migration, err := os.ReadFile(filepath.Join(pgtest.MigrationsDir(t), "20270121110000_goal_owner.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, string(migration)); err != nil {
		t.Fatalf("apply the migration again: %v", err)
	}

	want := func(table, idColumn, id, env, agent, principal string) {
		t.Helper()
		e, a, p := owners(t, admin, table, idColumn, id)
		if e.String != env || a.String != agent || p.String != principal || e.Valid != (env != "") || p.Valid != (principal != "") {
			t.Errorf("%s: owner %v/%v/%v, want %q/%q/%q", id, e, a, p, env, agent, principal)
		}
	}
	want("robotelos_engine_runs", "run_id", "run_open", "", "concierge", "user:ada")
	want("robotelos_engine_runs", "run_id", "run_paused", "", "concierge", "user:ada")
	want("robotelos_engine_runs", "run_id", "run_done", "", "", "")      // ended work is never read by owner
	want("robotelos_engine_runs", "run_id", "run_anonymous", "", "", "") // asked without a principal: no owner
	want("robotelos_engine_runs", "run_id", "run_noagent", "", "", "")
	want("robotelos_goals", "goal_id", "goal_open", "", "concierge", "user:ada")
	want("robotelos_goals", "goal_id", "goal_done", "", "", "")
	want("robotelos_standing_goals", "standing_id", "std_open", "", "concierge", "user:ada")
	want("robotelos_standing_goals", "standing_id", "std_over", "", "", "")

	// A gateway of the release before still stores a run without an owner after the migration; an engine that states no environment
	// gives it principal and agent only, so that one that states its environment can still fill that.
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status) VALUES
		('run_late', 'acct_1', 'conv_1', '{"agent_id":"concierge","origin":{"Subject":"user:ada"}}', 'RUNNING')`); err != nil {
		t.Fatal(err)
	}
	if n, err := FillOwners(ctx, engineDB, ""); err != nil || n != 1 {
		t.Errorf("an engine without an environment filled %d rows (%v), want the late run", n, err)
	}
	want("robotelos_engine_runs", "run_id", "run_late", "", "concierge", "user:ada")
	n, err := FillOwners(ctx, engineDB, "prod")
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Errorf("the engine filled %d rows, want the 5 open ones with an owner", n)
	}
	want("robotelos_engine_runs", "run_id", "run_open", "prod", "concierge", "user:ada")
	want("robotelos_engine_runs", "run_id", "run_paused", "prod", "concierge", "user:ada")
	want("robotelos_engine_runs", "run_id", "run_late", "prod", "concierge", "user:ada")
	want("robotelos_goals", "goal_id", "goal_open", "prod", "concierge", "user:ada")
	want("robotelos_standing_goals", "standing_id", "std_open", "prod", "concierge", "user:ada")
	want("robotelos_engine_runs", "run_id", "run_anonymous", "", "", "")
	want("robotelos_engine_runs", "run_id", "run_done", "", "", "")
	if n, err := FillOwners(ctx, engineDB, "stg"); err != nil || n != 0 {
		t.Errorf("a second engine filled %d rows (%v), want none: an owner once given stays", n, err)
	}

	// A round of a standing goal from before takes the environment its standing goal was given.
	tx, err := engineDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	g, err := loadSlotGoal(ctx, tx, "std_open", "acct_1", "conv_1", "concierge", OverlapSkip, Request{Origin: Origin{Principal: "user:ada"}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := OwnerOf(g.request("standing/std_open/1")); got != (Owner{Environment: "prod", Agent: "concierge", Principal: "user:ada"}) {
		t.Errorf("the round's owner is %+v", got)
	}
	_ = tx.Rollback()

	// A run of an old request that goes on takes the environment its owner was given, so what it makes has the same owner.
	e := &Engine{cfg: Config{DB: engineDB, Owner: "eng-1", Environment: "prod"}}
	st, err := e.load(ctx, "run_open")
	if err != nil {
		t.Fatal(err)
	}
	if got := OwnerOf(st.Request); got != (Owner{Environment: "prod", Agent: "concierge", Principal: "user:ada"}) {
		t.Errorf("the loaded run's owner is %+v", got)
	}
}

// TestASubmittedRequestRecordsItsOwner: a request of a verified principal records the principal, the agent and the environment; one
// without a principal or an agent is refused.
func TestASubmittedRequestRecordsItsOwner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin, app := pgtest.OpenDB(t, sch.Admin, 2), pgtest.OpenDB(t, sch.App, 2)
	owned, _, err := Submit(ctx, app, Request{
		AccountID: "acct_1", ConversationID: "conv_1", TriggerEventID: "evt_1", AgentID: "concierge", Environment: "stg", Text: "a table",
		Origin: Origin{Principal: "user:ada"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if e, a, p := owners(t, admin, "robotelos_engine_runs", "run_id", owned); e.String != "stg" || a.String != "concierge" || p.String != "user:ada" {
		t.Errorf("owner %v/%v/%v, want stg/concierge/user:ada", e, a, p)
	}
	// New work that nobody can own is refused, and nothing of it is stored (ADR 0065 decision 2).
	for name, r := range map[string]Request{
		"no principal": {AccountID: "acct_1", ConversationID: "conv_2", TriggerEventID: "evt_2", AgentID: "concierge", Text: "a table"},
		"no agent":     {AccountID: "acct_1", ConversationID: "conv_3", TriggerEventID: "evt_3", Text: "a table", Origin: Origin{Principal: "user:ada"}},
	} {
		if _, _, err := Submit(ctx, app, r); !errors.Is(err, ErrNoOwner) {
			t.Errorf("%s: %v, want ErrNoOwner", name, err)
		}
	}
	var stored int
	if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_engine_runs`).Scan(&stored); err != nil || stored != 1 {
		t.Errorf("%d runs are stored (%v), want the owned one only", stored, err)
	}
}

// TestAnOwnersAdmissionsAreOneAfterTheOther is ADR 0065 decision 4: what one owner takes on is decided under one lock, whatever the
// conversation; another owner is not held up by it.
func TestAnOwnersAdmissionsAreOneAfterTheOther(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	app := pgtest.OpenDB(t, sch.App, 4)
	ada := Owner{Environment: "stg", Agent: "concierge", Principal: "user:ada"}
	held, err := app.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback() }()
	if _, err := held.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, ownerLockSpace, ownerLock("acct_1", ada)); err != nil {
		t.Fatal(err)
	}
	submit := func(conversation, subject string) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, _, err := Submit(ctx, app, Request{
				AccountID: "acct_1", ConversationID: conversation, TriggerEventID: "evt_" + conversation, AgentID: "concierge", Environment: "stg", Text: "a table",
				Origin: Origin{Principal: subject},
			})
			done <- err
		}()
		return done
	}
	for name, done := range map[string]<-chan error{"another owner": submit("conv_bo", "user:bo")} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s waits for the lock of ada", name)
		}
	}
	waiting := submit("conv_phone", ada.Principal)
	select {
	case err := <-waiting:
		t.Fatalf("ada's request in another conversation was admitted while her admissions were locked: %v", err)
	case <-time.After(time.Second):
	}
	if err := held.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := <-waiting; err != nil {
		t.Fatal(err)
	}
}
