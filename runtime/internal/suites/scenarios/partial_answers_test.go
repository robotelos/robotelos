//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A question that asks several values of one step may be answered over several messages: what was given is kept on the open question,
// and only what is missing is asked afterwards.

// BookingOpen is a table of which the day and the time are not the person's: one step asks both.
const BookingOpen = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table"},"steps":[` +
	`{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2},` +
	`"provenance":{"date":{"source":"default","confidence":0,"quote":""},"time":{"source":"default","confidence":0,"quote":""},"party_size":{"source":"user","confidence":1,"quote":"two"}}}]}`

const (
	saidFriday   = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"date","value":"","day":{"weekday":"friday"}}]}]}`
	saidSaturday = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"date","value":"","day":{"weekday":"saturday"}}]}]}`
)

// bookingTalk is a conversation in which the booking asks the day and the time. answeredAt is a Thursday: Friday is the 27th.
func bookingTalk(t *testing.T) (*world, *talk) {
	t.Helper()
	w := plannerWorld(t, BookingOpen)
	w.interp.On("Book a table for two", InterpretWork).
		On("on Friday", saidFriday).On("on Saturday", saidSaturday).
		On("at 8 pm", InterpretValues("time", "20:00")).
		On("late", InterpretValues("time", "late"))
	w.zone, w.now, w.agent.Now = "Europe/Berlin", func() time.Time { return answeredAt }, func() time.Time { return answeredAt }
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two", "Quick question")
	w.eventually("the step to wait", func() bool { return w.openObligations() == 1 })
	if _, _, _, o := w.waiting(); len(o.Asks) != 2 {
		t.Fatalf("one step asks two fields: %+v", o.Asks)
	}
	return w, c
}

func (w *world) lastAsked() []string {
	w.t.Helper()
	asked := w.askedFacts()
	if len(asked) == 0 {
		return nil
	}
	return fieldsOf(asked[len(asked)-1])
}

func (w *world) acknowledged() int {
	n := 0
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == "work.accepted" {
				n++
			}
		}
	}
	return n
}

// The day, as a relative word, has no known day to be checked against, so the booking asks for a yes before it is sent, whichever
// message carried it.
func TestABookingAnsweredInTwoMessagesIsMadeWithBothValues(t *testing.T) {
	for _, tc := range []struct{ name, first, second, missing string }{
		{"day then time", "on Friday", "at 8 pm", "time"},
		{"time then day", "at 8 pm", "on Friday", "date"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c := bookingTalk(t)
			before := w.acknowledged()
			c.say(tc.first, "Quick question")
			if got := w.lastAsked(); !slices.Equal(got, []string{tc.missing}) {
				t.Errorf("asked afterwards for %v, want only %s", got, tc.missing)
			}
			if after := w.acknowledged(); after != before {
				t.Error("a kept value was acknowledged as work that was accepted")
			}
			if _, _, _, o := w.waiting(); len(o.Asks) != 1 || o.Asks[0].Field != tc.missing || o.Version != 2 {
				t.Fatalf("the open question is %+v, want only %s at version 2", o, tc.missing)
			}
			if err := c.conv.Send(w.ctx, tc.second); err != nil {
				t.Fatal(err)
			}
			w.eventually("the day to be asked back", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 1
			})
			if err := w.decide("APPROVE", "evt_yes"); err != nil {
				t.Fatal(err)
			}
			w.achieved()
			got := w.opInput("reserve")
			if !strings.Contains(got, `"date":"2026-11-27"`) || !strings.Contains(got, `"time":"20:00"`) {
				t.Errorf("sent %s", got)
			}
			if n, _ := w.rest.Counts(); n != 1 {
				t.Errorf("%d reservations, want 1", n)
			}
		})
	}
}

// A later message that names a kept field corrects it (issue 44): the booking is made with the later day.
func TestAKeptValueIsReplacedByALaterMessage(t *testing.T) {
	w, c := bookingTalk(t)
	c.say("on Friday", "Quick question")
	c.say("on Saturday", "Quick question")
	if got := w.lastAsked(); !slices.Equal(got, []string{"time"}) {
		t.Errorf("asked for %v", got)
	}
	if err := c.conv.Send(w.ctx, "at 8 pm"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the day to be asked back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 1
	})
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if got := w.opInput("reserve"); !strings.Contains(got, `"date":"2026-11-28"`) {
		t.Errorf("sent %s: the corrected day, Saturday, must be booked", got)
	}
}

// A question that is not the person's to answer takes no part of an answer either, and the turn does not fail.
func TestAPartOfAnAnswerFromAnotherPersonThanTheResponderIsIgnored(t *testing.T) {
	w, c := bookingTalk(t)
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_waits SET responders = '{par_other}' WHERE kind = 'INPUT'`); err != nil {
		t.Fatal(err)
	}
	before := len(w.askedFacts())
	if err := c.conv.Send(w.ctx, "on Friday"); err != nil {
		t.Fatal(err)
	}
	w.heard("on Friday")
	// The question is not this person's: it is not put to them again (design-lost-question.md, L3).
	if got := len(w.askedFacts()); got != before {
		t.Errorf("%d questions were put to a person who may not answer", got-before)
	}
	if got := w.str(`SELECT version || ':' || coalesce(payload->>'given', '') FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "1:" {
		t.Errorf("the question changed: %s", got)
	}
}

func TestAValueThatIsGivenButNotKeptIsStillAsked(t *testing.T) {
	w, c := bookingTalk(t)
	c.say("late", "Quick question")
	if got := w.lastAsked(); !slices.Equal(got, []string{"date", "time"}) {
		t.Errorf("asked for %v, want both: the time that was said is not a time", got)
	}
	if _, _, _, o := w.waiting(); len(o.Asks) != 2 || o.Version != 1 {
		t.Errorf("the question changed: %+v", o)
	}
}
