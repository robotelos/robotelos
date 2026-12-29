//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// An open question is never lost (design-lost-question.md, path L3). An answer that the engine does not take, because the question
// changed while the interpreter was asked, is no reason to say nothing: when the question is still open and the person may answer it,
// the agent asks for what is open now. For a question that is closed, lapsed or not the person's, it asks nothing.

const (
	staleBoth = "on the 27th at 8 pm" // a complete answer, to a question that changes under it
	staleTime = "at 8 pm sharp"       // a part of an answer, to a question that changes under it
)

// MixedOpen is a table that asks the day and the time and a taxi after it that asks its time: two questions, one of two values.
const MixedOpen = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table and a taxi"},"steps":[` +
	`{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2},` +
	`"provenance":{"date":{"source":"default","confidence":0,"quote":""},"time":{"source":"default","confidence":0,"quote":""},"party_size":{"source":"user","confidence":1,"quote":"two"}}},` +
	`{"key":"taxi","capability":"taxi.book","dependsOn":["reserve"],"input":{"date":"2030-06-15","time":"18:30"},"provenance":{"time":{"source":"default","confidence":0,"quote":""}}}]}`

// whileAsking is what happens to the question "reserve" between the moment the agent has read it and the moment the interpreter
// answers: the engine takes a part of an answer, so that the version moves on and the answer that follows is stale. It is the engine's
// own call, made by a person who may answer.
func (w *world) whileAsking(by string, o engine.Obligation, account, conversation string, values map[string]string) func(context.Context) {
	return func(ctx context.Context) {
		kept, _, err := engine.KeepPartial(ctx, w.appDB(), engine.PartialAnswerRequest{
			AccountID: account, ConversationID: conversation, TriggerEventID: "evt_meanwhile", ObligationID: o.ID, Version: o.Version,
			By: by, Values: rawValues(values), Now: func() time.Time { return answeredAt },
		})
		if err != nil || len(kept) == 0 {
			w.t.Errorf("the question could not be changed in the meantime: kept %v, %v", kept, err)
		}
	}
}

// heard waits until the narrator was given the person's words: the agent has gone through the turn.
func (w *world) heard(turn string) {
	w.t.Helper()
	w.eventually("the turn to be told to the narrator", func() bool {
		for _, r := range w.narr.Requests() {
			for _, f := range r.Facts {
				if f.Kind == "user.message" && f.Data["text"] == turn {
					return true
				}
			}
		}
		return false
	})
}

func (w *world) wantAskedNow(want ...string) {
	w.t.Helper()
	if got := w.lastAsked(); !slices.Equal(got, want) {
		w.t.Errorf("asked for %v, want %v", got, want)
	}
}

func TestAnAnswerToAQuestionThatMovedOnAsksForWhatIsOpenNow(t *testing.T) {
	w, c := bookingTalk(t)
	account, conversation, starter, o := w.waiting()
	w.interp.On(staleBoth, InterpretValues("date", "2026-11-27", "time", "20:00")).
		OnceDuring(staleBoth, w.whileAsking(starter, o, account, conversation, map[string]string{"time": `"20:00"`}))
	said := c.say(staleBoth, "Quick question")
	if !strings.Contains(said[len(said)-1], "Quick question") {
		t.Fatalf("said %q", said)
	}
	w.wantAskedNow("date")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); n != 0 {
		t.Errorf("%d answers recorded: the stale answer must not be taken", n)
	}
	if _, _, _, now := w.waiting(); now.Version != 2 || len(now.Asks) != 1 {
		t.Errorf("the question is %+v, want the date only at version 2", now)
	}
}

func TestAPartOfAnAnswerToAQuestionThatMovedOnAsksForWhatIsOpenNow(t *testing.T) {
	w, c := bookingTalk(t)
	account, conversation, starter, o := w.waiting()
	w.interp.On(staleTime, InterpretValues("time", "20:00")).
		OnceDuring(staleTime, w.whileAsking(starter, o, account, conversation, map[string]string{"date": friday}))
	c.say(staleTime, "Quick question")
	// The old version asked for both; the question asks for the time only, and so does the person hear it.
	w.wantAskedNow("time")
	if got := w.str(`SELECT version FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "2" {
		t.Errorf("the question is at version %s, want 2: nothing of the stale part was kept", got)
	}
}

func TestAStaleAnswerFromSomeoneWhoMayNotAnswerIsNotAskedAgain(t *testing.T) {
	for _, tc := range []struct{ name, turn string }{{"a full answer", staleBoth}, {"a part of an answer", staleTime}} {
		t.Run(tc.name, func(t *testing.T) {
			w, c := bookingTalk(t)
			account, conversation, _, o := w.waiting()
			if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_waits SET responders = '{par_other}' WHERE kind = 'INPUT'`); err != nil {
				t.Fatal(err)
			}
			w.interp.On(staleBoth, InterpretValues("date", "2026-11-27", "time", "20:00")).On(staleTime, InterpretValues("time", "20:00")).
				OnceDuring(tc.turn, w.whileAsking("par_other", o, account, conversation, map[string]string{"date": friday}))
			before := len(w.askedFacts())
			if err := c.conv.Send(w.ctx, tc.turn); err != nil {
				t.Fatal(err)
			}
			w.heard(tc.turn)
			if got := len(w.askedFacts()); got != before {
				t.Errorf("%d questions were put to the person, want none: it is not theirs to answer", got-before)
			}
		})
	}
}

func TestAnAnswerToAQuestionThatIsNoLongerOpenAsksNothing(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"closed", `UPDATE robotelos_engine_waits SET status = 'CANCELLED' WHERE kind = 'INPUT'`},
		{"lapsed", `UPDATE robotelos_engine_waits SET expires_at = '2000-01-01T00:00:00Z' WHERE kind = 'INPUT'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c := bookingTalk(t)
			w.interp.On(staleBoth, InterpretValues("date", "2026-11-27", "time", "20:00")).
				OnceDuring(staleBoth, func(ctx context.Context) {
					if _, err := w.admin.ExecContext(ctx, tc.change); err != nil {
						w.t.Errorf("close the question: %v", err)
					}
				})
			before := len(w.askedFacts())
			if err := c.conv.Send(w.ctx, staleBoth); err != nil {
				t.Fatal(err)
			}
			w.heard(staleBoth)
			if got := len(w.askedFacts()); got != before {
				t.Errorf("%d questions were put to the person, want none: the question is not open", got-before)
			}
		})
	}
}

// An answer that the engine takes changes nothing about what is said: the work goes on and the engine reports it.
func TestAnAnswerThatIsTakenAddsNoQuestion(t *testing.T) {
	w, c := bookingTalk(t)
	w.interp.On(staleBoth, InterpretValues("date", "2026-11-27", "time", "20:00"))
	before := len(w.askedFacts())
	if err := c.conv.Send(w.ctx, staleBoth); err != nil {
		t.Fatal(err)
	}
	w.eventually("the answer to be applied", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER' AND status = 'APPLIED'`) == 1
	})
	if got := len(w.askedFacts()); got != before {
		t.Errorf("%d questions were put to the person after an answer that was taken", got-before)
	}
}

// One question takes its answer, the other has moved on: the person hears what is still asked, and the turn is not silent.
func TestATurnThatRecordsOneAnswerAndLosesAnotherSpeaksOfTheOneThatIsOpen(t *testing.T) {
	const turn = "the 27th, 8 pm, and the taxi at 7 pm"
	w := plannerWorld(t, MixedOpen)
	w.interp.On("Book a table for two and a taxi", InterpretWork).
		On(turn, InterpretValues("date", "2026-11-27", "reserve.time", "20:00", "taxi.time", "19:00"))
	w.zone, w.now, w.agent.Now = "Europe/Berlin", func() time.Time { return answeredAt }, func() time.Time { return answeredAt }
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two and a taxi", "Quick question")
	w.eventually("both steps to wait", func() bool { return w.openObligations() == 2 })
	account := w.str(`SELECT account_id FROM robotelos_engine_runs`)
	conversation := w.str(`SELECT conversation_id FROM robotelos_engine_runs`)
	starter := w.starter()
	open, err := engine.OpenObligations(w.ctx, w.appDB(), account, conversation)
	if err != nil {
		t.Fatal(err)
	}
	var reserve engine.Obligation
	for _, o := range open {
		if o.Task == "reserve" {
			reserve = o
		}
	}
	if reserve.ID == "" || len(reserve.Asks) != 2 {
		t.Fatalf("the table asks two values: %+v", open)
	}
	w.interp.OnceDuring(turn, w.whileAsking(starter, reserve, account, conversation, map[string]string{"time": `"20:00"`}))
	said := c.say(turn, "Quick question")
	if !strings.Contains(said[len(said)-1], "Quick question") {
		t.Fatalf("said %q", said)
	}
	asked := w.askedFacts()
	got := fieldsOf(asked[len(asked)-1])
	if len(got) != 1 || !strings.HasSuffix(got[0], "date") {
		t.Errorf("asked for %v, want the day of the table only", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); n != 1 {
		t.Errorf("%d answers recorded, want the taxi's only", n)
	}
}
