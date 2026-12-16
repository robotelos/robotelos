//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A question of a run that does not run (design-lost-question.md, L1c): the engine claims only RUNNING runs, so an answer to the
// question of a paused run would be recorded and never applied. Such a question is not listed, and no answer or part of one is taken.

// stopped are the states of a run that does not run, each with its pause reason: a paused run, as when a report fails, and one that
// was cancelled.
var stopped = []struct{ status, reason string }{{"PAUSED", "report_failed"}, {"CANCELLED", ""}}

// setRun sets the status of the conversation's one run, and leaves its question open.
func (r *partialRun) setRun(status, reason string) {
	r.t.Helper()
	if n := r.count(`SELECT count(*) FROM robotelos_engine_runs WHERE conversation_id = $1`, r.conversation); n != 1 {
		r.t.Fatalf("%d runs in the conversation, want 1", n)
	}
	run := r.str(`SELECT run_id FROM robotelos_engine_runs WHERE conversation_id = $1`, r.conversation)
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_runs SET status = $2, pause_reason = $3, wake_at = NULL WHERE run_id = $1`,
		run, status, reason); err != nil {
		r.t.Fatal(err)
	}
	if n := r.count(`SELECT count(*) FROM robotelos_engine_waits WHERE run_id = $1 AND kind = 'INPUT' AND status = 'OPEN'`, run); n != 1 {
		r.t.Fatalf("%d open questions of the run that is %s, want the question still open", n, status)
	}
}

func (r *partialRun) pauseRun()  { r.setRun("PAUSED", "report_failed") }
func (r *partialRun) resumeRun() { r.setRun("RUNNING", "") }

func (r *partialRun) answers() int {
	return r.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER'`)
}

var allThree = map[string]string{"date": friday, "time": `"20:00"`, "party_size": `"2"`}

func (r *partialRun) answerAll(event string) (engine.ObligationAnswerReceipt, error) {
	r.t.Helper()
	return r.answer(r.account, r.conversation, r.o, r.starter, event, r.o.Version, allThree)
}

func TestTheQuestionOfARunThatDoesNotRunIsNotListed(t *testing.T) {
	for _, s := range stopped {
		t.Run(s.status, func(t *testing.T) {
			r := planBooking(t)
			r.setRun(s.status, s.reason)
			open, err := engine.OpenObligations(r.ctx, r.appDB(), r.account, r.conversation)
			if err != nil || len(open) != 0 {
				t.Errorf("open obligations of a %s run = %+v, %v; want none", s.status, open, err)
			}
		})
	}
}

func TestTheQuestionOfARunThatDoesNotRunTakesNoAnswer(t *testing.T) {
	for _, s := range stopped {
		t.Run(s.status, func(t *testing.T) {
			r := planBooking(t)
			r.setRun(s.status, s.reason)
			rec, err := r.answerAll("evt_stopped")
			if !errors.Is(err, engine.ErrNothingToAnswer) {
				t.Errorf("an answer to a %s run: %+v, %v; want ErrNothingToAnswer", s.status, rec, err)
			}
			if n := r.answers(); n != 0 {
				t.Errorf("%d answer commands recorded for a %s run", n, s.status)
			}
		})
	}
}

func TestTheQuestionOfARunThatDoesNotRunKeepsNoPart(t *testing.T) {
	for _, s := range stopped {
		t.Run(s.status, func(t *testing.T) {
			r := planBooking(t)
			stored := r.payload()
			r.setRun(s.status, s.reason)
			kept, err := r.keep("evt_stopped", 1, answeredAt, map[string]string{"date": friday})
			if !errors.Is(err, engine.ErrNothingToAnswer) || len(kept) != 0 {
				t.Errorf("a part of an answer to a %s run: kept %v, %v; want ErrNothingToAnswer", s.status, kept, err)
			}
			if got := r.payload(); got != stored {
				t.Errorf("the question of a %s run changed:\n%s\n%s", s.status, stored, got)
			}
		})
	}
}

// Once the run runs again, its question is listed and answered as before.
func TestTheQuestionIsAnswerableAgainWhenTheRunResumes(t *testing.T) {
	r := planBooking(t)
	r.pauseRun()
	r.resumeRun()
	r.wantQuestion(1, "date", "party_size", "time")
	r.mustKeep("evt_part", 1, answeredAt, map[string]string{"date": friday}, "date")
	r.wantQuestion(2, "party_size", "time")
	rec := r.complete("evt_rest", answeredAt, map[string]string{"time": `"20:00"`, "party_size": `"2"`}, nil)
	if !rec.Created || rec.CommandID == "" {
		t.Errorf("the answer after the resume: %+v", rec)
	}
	if n := r.answers(); n != 1 {
		t.Errorf("%d answer commands, want 1", n)
	}
}

// A message that was taken while the run ran and is delivered again after it paused reports what was taken, as any redelivery does.
func TestARedeliveryAfterThePauseReportsWhatWasTaken(t *testing.T) {
	t.Run("an answer", func(t *testing.T) {
		r := planBooking(t)
		first, err := r.answerAll("evt_1")
		if err != nil || !first.Created {
			t.Fatalf("the answer while running: %+v, %v", first, err)
		}
		r.pauseRun()
		again, err := r.answerAll("evt_1")
		if err != nil || again.Created || again.CommandID != first.CommandID || again.RunID != first.RunID {
			t.Errorf("the redelivery after the pause: %+v, %v; want the receipt of %+v", again, err, first)
		}
		if n := r.answers(); n != 1 {
			t.Errorf("%d answer commands, want 1", n)
		}
	})
	t.Run("a part of an answer", func(t *testing.T) {
		r := planBooking(t)
		r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday}, "date")
		stored := r.payload()
		r.pauseRun()
		r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday}, "date")
		if got := r.payload(); got != stored {
			t.Errorf("the redelivery changed the question:\n%s\n%s", stored, got)
		}
	})
}
