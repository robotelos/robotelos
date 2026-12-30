//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A run from before owners were recorded that was started without a principal acts with nobody's authority (ADR 0050, decisions 3 and 7). Nobody may make it go on,
// change it, stop it, pause it or take it up again, and nobody may answer its questions: not a member of the conversation, and not a
// caller that does not say who asks. A fact that the world reports is not a person's command and still reaches it.

// submitWithoutStarter stores text as work from before owners were recorded that no principal sent (the engine takes no such request
// anymore, ADR 0065), in a new conversation with the concierge. It returns the conversation and the run.
func (w *world) submitWithoutStarter(text string) (conv, run string) {
	w.t.Helper()
	c, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		w.t.Fatal(err)
	}
	conv = c.ID()
	w.exec(forgetStarter)
	run, created, err := engine.Submit(w.ctx, w.appDB(), engine.Request{
		AccountID: "acct_1", ConversationID: conv, TriggerEventID: "evt_nobody", AgentID: "concierge", Text: text,
		Origin: engine.Origin{Principal: "par_before_owners"},
	})
	if err != nil || !created {
		w.t.Fatalf("submit without a starter: %v %v", created, err)
	}
	if got := w.str(`SELECT coalesce(request->'origin'->>'Subject', '') FROM robotelos_engine_runs WHERE run_id = $1`, run); got != "" {
		w.t.Fatalf("the run has the starter %q: the test would prove nothing", got)
	}
	return conv, run
}

func TestNobodyApprovesChangesStopsOrPausesARunWithoutAStarter(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, run := w.submitWithoutStarter(askRide)
	w.eventually("the approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	db := w.appDB()
	ap, err := engine.OpenApproval(w.ctx, db, "acct_1", conv)
	if err != nil || ap == nil {
		t.Fatalf("the open approval: %v %v", ap, err)
	}
	changes := map[string]json.RawMessage{"ride.time": json.RawMessage(`"19:30"`)}
	for _, by := range []string{"", "par_alice", "par_bob"} {
		ev := "evt_" + by
		if _, err := engine.RequestApproval(w.ctx, db, engine.ApprovalDecision{AccountID: "acct_1", ConversationID: conv, TriggerEventID: ev + "_yes", Decision: "APPROVE", WaitID: ap.ID, By: by}); !errors.Is(err, engine.ErrNotYourWork) {
			t.Errorf("a yes by %q = %v, want ErrNotYourWork", by, err)
		}
		if _, err := engine.ChangeValues(w.ctx, db, engine.ChangeRequest{AccountID: "acct_1", ConversationID: conv, TriggerEventID: ev + "_values", Changes: changes, By: by, RunID: run}); !errors.Is(err, engine.ErrNotYourWork) {
			t.Errorf("a change of values by %q = %v, want ErrNotYourWork", by, err)
		}
		if _, err := engine.RequestReplan(w.ctx, db, engine.ReplanRequest{AccountID: "acct_1", ConversationID: conv, TriggerEventID: ev + "_replan", Words: "make it a bus", By: by, RunID: run}); !errors.Is(err, engine.ErrNotYourWork) {
			t.Errorf("a change of the plan by %q = %v, want ErrNotYourWork", by, err)
		}
		if _, err := engine.RequestSuspend(w.ctx, db, engine.PauseRequest{AccountID: "acct_1", ConversationID: conv, TriggerEventID: ev + "_wait", By: by, RunID: run}); !errors.Is(err, engine.ErrNotYourWork) {
			t.Errorf("a pause by %q = %v, want ErrNotYourWork", by, err)
		}
		if _, err := engine.RequestAbandon(w.ctx, db, engine.AbandonRequest{AccountID: "acct_1", ConversationID: conv, TriggerEventID: ev + "_stop", Reason: "forget it", By: by, RunID: run}); !errors.Is(err, engine.ErrNotYourWork) {
			t.Errorf("a stop by %q = %v, want ErrNotYourWork", by, err)
		}
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Fatalf("%d commands were recorded, want none", n)
	}
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("approval = %s, want it still open", got)
	}
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Errorf("the taxi was called: %d, %d", r, inv)
	}
	// A run that waits is taken up again by nobody either. The goal is set aside here, as a pause would, because nobody may pause it.
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_goals SET status = 'SUSPENDED' WHERE goal_id = (SELECT goal_id FROM robotelos_engine_runs WHERE run_id = $1)`, run); err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{"", "par_alice"} {
		if _, err := engine.RequestResume(w.ctx, db, engine.PauseRequest{AccountID: "acct_1", ConversationID: conv, TriggerEventID: "evt_go_on_" + by, By: by, RunID: run}); !errors.Is(err, engine.ErrNotYourWork) {
			t.Errorf("a go-on by %q = %v, want ErrNotYourWork", by, err)
		}
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands were recorded, want none", n)
	}
}

// A fact that a trusted source reports is not a person's command: it is recorded for a run without a starter as for any run.
func TestAFactChangeStillReachesARunWithoutAStarter(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, run := w.submitWithoutStarter(askRide)
	w.eventually("the approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	rec, err := engine.RequestFactChange(w.ctx, w.appDB(), engine.FactChange{AccountID: "acct_1", ConversationID: conv, EventID: "evt_fact", Fact: "table.status", To: "cancelled"})
	if err != nil || !rec.Created || rec.RunID != run {
		t.Fatalf("a change of a fact for a run without a starter: %+v %v", rec, err)
	}
}

func TestNobodyAnswersTheQuestionOfAStepOfARunWithoutAStarter(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.start(w.engine("engine-1", engine.Hooks{}))
	_, run := w.submitWithoutStarter("Book a table for two at 19:00")
	account, conversation, _, o := w.waiting()
	for _, by := range []string{"par_alice", "par_bob"} {
		if _, err := w.answer(account, conversation, o, by, "evt_answer_"+by, o.Version, map[string]string{"party_size": "4"}); !errors.Is(err, engine.ErrWrongResponder) {
			t.Errorf("an answer by %q = %v, want ErrWrongResponder", by, err)
		}
		if _, _, err := engine.KeepPartial(w.ctx, w.appDB(), engine.PartialAnswerRequest{
			AccountID: account, ConversationID: conversation, TriggerEventID: "evt_part_" + by, ObligationID: o.ID, Version: o.Version, By: by,
			Values: map[string]json.RawMessage{"party_size": json.RawMessage(`4`)},
		}); !errors.Is(err, engine.ErrWrongResponder) {
			t.Errorf("a part of an answer by %q = %v, want ErrWrongResponder", by, err)
		}
	}
	// A caller that does not say who answers is refused before the question is read.
	if _, err := w.answer(account, conversation, o, "", "evt_answer_nobody", o.Version, map[string]string{"party_size": "4"}); err == nil {
		t.Error("an answer by nobody was taken")
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Fatalf("%d commands were recorded, want none", n)
	}
	// An answer that reached the store anyway, by a path that does not check, is refused by the engine and fills nothing.
	body := `{"obligation_id":"` + o.ID + `","version":1,"responder":"par_alice","values":{"party_size":4}}`
	if _, err := w.admin.ExecContext(w.ctx, `INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject, payload)
		VALUES ('cmd_sneaked', $1, $2, $3, 'ANSWER', $4, $5)`, account, conversation, run, o.ID, body); err != nil {
		t.Fatal(err)
	}
	w.eventually("the answer to be rejected", func() bool {
		return w.str(`SELECT status FROM robotelos_engine_commands WHERE command_id = 'cmd_sneaked'`) == "REJECTED"
	})
	if got := w.str(`SELECT outcome FROM robotelos_engine_commands WHERE command_id = 'cmd_sneaked'`); got != "ANSWER_NOT_ALLOWED" {
		t.Errorf("the engine refused it with %s, want ANSWER_NOT_ALLOWED", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE wait_id = $1`, o.ID); got != "OPEN" {
		t.Errorf("the question is %s, want it still OPEN", got)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d)", n, inv)
	}
}

// forgetStarter makes the database store a request of par_before_owners as a release before owners did without a sender: with no
// starter and no owner, from the moment the row exists, so that no engine sees it otherwise.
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
