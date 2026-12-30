//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A question that a run asks before it has a plan is the question of the person who started the run (issue 410): only that person
// may answer it or put it aside, and the question of one person does not supersede the question of another in a shared conversation.

const responderConv = "conv_shared"

type responderRig struct {
	t     *testing.T
	ctx   context.Context
	admin *sql.DB
	app   *sql.DB
	e     *Engine
}

func newResponderRig(t *testing.T) *responderRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	e, err := New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-A", Model: staleModel{}, Policy: staleAllow{},
		Catalog: staleCatalog{}, Progress: ProgressPolicy{Off: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &responderRig{t: t, ctx: ctx, admin: pgtest.OpenDB(t, sch.Admin, 2), app: pgtest.OpenDB(t, sch.App, 2), e: e}
}

// ask submits a request of by and lets its run ask its question, as finishPlanless does. It returns the question.
func (r *responderRig) ask(trigger, by string) Wait {
	r.t.Helper()
	if by == "" { // work from before owners were recorded: the engine takes no such request anymore (ADR 0065)
		by = beforeOwners
		if _, err := r.admin.ExecContext(r.ctx, forgetStarter); err != nil {
			r.t.Fatal(err)
		}
	}
	id, _, err := Submit(r.ctx, r.app, Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: responderConv, TriggerEventID: trigger, Text: "book a table", Origin: Origin{Principal: by},
	})
	if err != nil {
		r.t.Fatal(err)
	}
	st, err := r.e.load(r.ctx, id)
	if err != nil {
		r.t.Fatal(err)
	}
	tx, err := r.e.cfg.DB.BeginTx(r.ctx, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.e.openInputWait(r.ctx, tx, &st, json.RawMessage(`{"ask":[{"field":"time"}]}`), DefaultInputTTL); err != nil {
		r.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		r.t.Fatal(err)
	}
	return Wait{ID: waitID(id), AccountID: "acct_1", ConversationID: responderConv, RunID: id, Request: "book a table", Asked: 1}
}

func (r *responderRig) status(wait string) string {
	r.t.Helper()
	var s string
	if err := r.admin.QueryRowContext(r.ctx, `SELECT status FROM robotelos_engine_waits WHERE wait_id = $1`, wait).Scan(&s); err != nil {
		r.t.Fatal(err)
	}
	return s
}

func (r *responderRig) answersOf(wait string) int {
	r.t.Helper()
	var n int
	if err := r.admin.QueryRowContext(r.ctx, `SELECT count(*) FROM robotelos_engine_runs WHERE request->>'wait_id' = $1`, wait).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *responderRig) answer(w Wait, trigger, by string) error {
	_, _, err := SubmitAnswer(r.ctx, r.app, w, Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: responderConv, TriggerEventID: trigger, Text: "at 19:00", Origin: Origin{Principal: by},
	})
	return err
}

func TestARunQuestionNamesTheStarterAsItsResponder(t *testing.T) {
	r := newResponderRig(t)
	w := r.ask("evt_alice", "par_alice")
	var responders string
	if err := r.admin.QueryRowContext(r.ctx, `SELECT array_to_string(responders, ',') FROM robotelos_engine_waits WHERE wait_id = $1`, w.ID).Scan(&responders); err != nil {
		t.Fatal(err)
	}
	if responders != "par_alice" {
		t.Errorf("responders = %q, want par_alice", responders)
	}
}

func TestOnlyTheStarterAnswersARunQuestion(t *testing.T) {
	r := newResponderRig(t)
	w := r.ask("evt_alice", "par_alice")
	for _, by := range []string{"par_bob", ""} {
		if err := r.answer(w, "evt_answer_"+by, by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("an answer by %q = %v, want ErrNotYourWork", by, err)
		}
	}
	if got := r.status(w.ID); got != waitOpen {
		t.Fatalf("after the refused answers the question is %s, want OPEN", got)
	}
	if n := r.answersOf(w.ID); n != 0 {
		t.Fatalf("%d runs answer the question after refused answers, want 0", n)
	}
	if err := r.answer(w, "evt_alice_answer", "par_alice"); err != nil {
		t.Fatalf("the starter's answer: %v", err)
	}
	if got := r.status(w.ID); got != "RESOLVED" {
		t.Errorf("after the starter's answer the question is %s, want RESOLVED", got)
	}
	var subject string
	if err := r.admin.QueryRowContext(r.ctx, `SELECT request->'origin'->>'Subject' FROM robotelos_engine_runs WHERE request->>'wait_id' = $1`, w.ID).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	if subject != "par_alice" {
		t.Errorf("the answer runs as %q, want par_alice", subject)
	}
}

func TestOnlyTheStarterPutsARunQuestionAside(t *testing.T) {
	r := newResponderRig(t)
	w := r.ask("evt_alice", "par_alice")
	for _, by := range []string{"par_bob", ""} {
		if err := CancelWait(r.ctx, r.app, "acct_1", responderConv, w.ID, by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("a cancel by %q = %v, want ErrNotYourWork", by, err)
		}
	}
	if got := r.status(w.ID); got != waitOpen {
		t.Fatalf("after the refused cancels the question is %s, want OPEN", got)
	}
	// Another conversation does not name the question.
	if err := CancelWait(r.ctx, r.app, "acct_1", "conv_other", w.ID, "par_alice"); err != nil {
		t.Fatalf("a cancel from another conversation: %v", err)
	}
	if got := r.status(w.ID); got != waitOpen {
		t.Fatalf("a cancel from another conversation closed the question: %s", got)
	}
	if err := CancelWait(r.ctx, r.app, "acct_1", responderConv, w.ID, "par_alice"); err != nil {
		t.Fatalf("the starter's cancel: %v", err)
	}
	if got := r.status(w.ID); got != "CANCELLED" {
		t.Errorf("after the starter's cancel the question is %s, want CANCELLED", got)
	}
}

func TestAnAnswerFromAnotherConversationDoesNotCloseTheQuestion(t *testing.T) {
	r := newResponderRig(t)
	w := r.ask("evt_alice", "par_alice")
	_, _, err := SubmitAnswer(r.ctx, r.app, w, Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: "conv_other", TriggerEventID: "evt_elsewhere", Text: "at 19:00", Origin: Origin{Principal: "par_alice"},
	})
	if !errors.Is(err, ErrWaitClosed) {
		t.Errorf("an answer from another conversation = %v, want ErrWaitClosed", err)
	}
	if got := r.status(w.ID); got != waitOpen {
		t.Errorf("the question is %s, want OPEN", got)
	}
}

// A question of a run that was started without a principal names no responder, and a question that names no one is answered by no one
// (ADR 0050, decisions 3 and 7): no member, and no caller that does not say who asks, answers it, puts it aside or is shown it.
func TestNobodyAnswersOrPutsAsideAQuestionWithoutAStarter(t *testing.T) {
	r := newResponderRig(t)
	w := r.ask("evt_nobody", "")
	for _, by := range []string{"", "par_bob", "par_alice"} {
		if err := CancelWait(r.ctx, r.app, "acct_1", responderConv, w.ID, by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("a cancel by %q of a question without a starter = %v, want ErrNotYourWork", by, err)
		}
		if err := r.answer(w, "evt_answer_"+by, by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("an answer by %q to a question without a starter = %v, want ErrNotYourWork", by, err)
		}
		got, err := OpenInput(r.ctx, r.app, "acct_1", responderConv, by)
		if err != nil {
			t.Fatal(err)
		}
		if got != nil {
			t.Errorf("%q is shown the question %s that nobody may answer", by, got.ID)
		}
	}
	if got := r.status(w.ID); got != "OPEN" {
		t.Errorf("the question is %s, want it still OPEN: nothing that was refused closes it", got)
	}
	if n := r.answersOf(w.ID); n != 0 {
		t.Errorf("%d runs carry an answer to it, want 0", n)
	}
}

func TestOpenInputShowsAPersonOnlyTheQuestionsTheyMayAnswer(t *testing.T) {
	r := newResponderRig(t)
	w := r.ask("evt_alice", "par_alice")
	got, err := OpenInput(r.ctx, r.app, "acct_1", responderConv, "par_bob")
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Errorf("bob is shown alice's question %s", got.ID)
	}
	got, err = OpenInput(r.ctx, r.app, "acct_1", responderConv, "par_alice")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.ID != w.ID {
		t.Errorf("alice is shown %v, want her question %s", got, w.ID)
	}
	if err := CancelWait(r.ctx, r.app, "acct_1", responderConv, w.ID, "par_alice"); err != nil {
		t.Fatal(err)
	}
	// A question that names no one is nobody's to answer, so it is shown to nobody.
	ownerless := r.ask("evt_nobody", "")
	got, err = OpenInput(r.ctx, r.app, "acct_1", responderConv, "par_bob")
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Errorf("bob is shown %s, want nothing: the ownerless question %s names no one", got.ID, ownerless.ID)
	}
}

func TestARunQuestionSupersedesOnlyTheRunQuestionOfTheSamePerson(t *testing.T) {
	r := newResponderRig(t)
	alice := r.ask("evt_alice", "par_alice")
	// A step of alice's run waits for a value: a question of a step, not of the run.
	if _, err := r.admin.ExecContext(r.ctx, `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, version, responders)
		VALUES ('wait_step', 'acct_1', $1, $2, 'INPUT', 'book a table', '{}', 1, now() + interval '10 minutes', 's1', 1, '{par_alice}')`,
		responderConv, alice.RunID); err != nil {
		t.Fatal(err)
	}
	bob := r.ask("evt_bob", "par_bob")
	if got := r.status(alice.ID); got != waitOpen {
		t.Errorf("bob's question superseded alice's: %s", got)
	}
	second := r.ask("evt_alice_again", "par_alice")
	if got := r.status(alice.ID); got != "CANCELLED" {
		t.Errorf("alice's second question left her first %s, want CANCELLED", got)
	}
	for _, id := range []string{"wait_step", bob.ID, second.ID} {
		if got := r.status(id); got != waitOpen {
			t.Errorf("question %s is %s after alice's second question, want OPEN", id, got)
		}
	}
}

// beforeOwners is a principal whose requests forgetStarter stores as work from before owners were recorded: without a starter and
// without an owner, as it was written.
const beforeOwners = "par_before_owners"

const forgetStarter = `
	CREATE OR REPLACE FUNCTION forget_starter() RETURNS trigger LANGUAGE plpgsql AS $$
	BEGIN
		IF NEW.request::jsonb->'origin'->>'Subject' = 'par_before_owners' THEN
			NEW.request := jsonb_set(NEW.request::jsonb, '{origin,Subject}', '""');
			NEW.owner_environment := NULL; NEW.owner_agent := NULL; NEW.owner_principal := NULL;
		END IF;
		RETURN NEW;
	END $$;
	DROP TRIGGER IF EXISTS forget_starter ON robotelos_engine_runs;
	CREATE TRIGGER forget_starter BEFORE INSERT ON robotelos_engine_runs FOR EACH ROW EXECUTE FUNCTION forget_starter()`
