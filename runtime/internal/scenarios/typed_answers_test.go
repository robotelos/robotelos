//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Answers to a question about a typed value (docs/architecture/robotelos-agent/DESIGN-TYPED-DATE-ANSWERS.md).

// RemindOpen is a reminder of which neither the text nor the time is the person's: both are asked.
const RemindOpen = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a reminder"},"steps":[` +
	`{"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2030-06-15T00:00:00"},` +
	`"provenance":{"text":{"source":"default","confidence":0,"quote":""},"at":{"source":"default","confidence":0,"quote":""}}}]}`

type reminderStub struct{}

func (reminderStub) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	return json.RawMessage(`{"status":"created","reminder_id":"rem-1"}`), nil
}

func (reminderStub) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// reAsked returns the asks of the question that was put again, as persisted, by field.
func (w *world) reAsked() map[string]map[string]any {
	w.t.Helper()
	var in struct {
		Facts []struct {
			Kind string `json:"kind"`
			Data struct {
				Ask []map[string]any `json:"ask"`
			} `json:"data"`
		} `json:"facts"`
	}
	raw := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/again/%'`)
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		w.t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, f := range in.Facts {
		if f.Kind == "plan.needs_input" {
			for _, a := range f.Data.Ask {
				field, _ := a["field"].(string)
				out[field] = a
			}
		}
	}
	return out
}

func (w *world) waitReAsk() {
	w.t.Helper()
	w.eventually("the question to be put again", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/again/%'`) == 1
	})
}

// A refused value is told to the person with the reason: the failing field, and only it, is marked INVALID with its constraint.
func TestARefusedValueIsAskedAgainWithTheConstraintOfThatFieldOnly(t *testing.T) {
	w := plannerWorld(t, RemindOpen)
	w.providers = map[string]engine.Provider{"reminder.create": reminderStub{}}
	w.interp.On("remind me", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("remind me", "Quick question")
	account, conversation, starter, o := w.waiting()

	if _, err := w.answer(account, conversation, o, starter, "evt_bad_at", o.Version,
		map[string]string{"text": `"call Anna"`, "at": `"tomorrow at 9"`}); err != nil {
		t.Fatal(err)
	}
	w.waitReAsk()
	asks := w.reAsked()
	if at := asks["at"]; at["reason"] != "INVALID" || at["constraint"] != "local date and time (YYYY-MM-DDTHH:MM:SS, no time zone), required" {
		t.Errorf("the failing field is not told why: %v", at)
	}
	if text := asks["text"]; text["reason"] != "MISSING" || text["constraint"] != nil {
		t.Errorf("the field that was fine must stay as it was asked: %v", text)
	}
}

// RemindGuessedDay is a reminder whose time is a guess to confirm; its date part is the day on offer.
const RemindGuessedDay = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a reminder"},"steps":[` +
	`{"key":"remind","capability":"reminder.create","input":{"text":"call Anna","at":"2030-06-15T10:00:00"},` +
	`"provenance":{"text":{"source":"user","confidence":1,"quote":"remind me"},"at":{"source":"inferred","confidence":0.3}}}]}`

// runUntil drives an engine pass by pass until ok, so that a test decides which process does what.
func (w *world) runUntil(e *engine.Engine, what string, ok func() bool) {
	w.t.Helper()
	w.eventually(what, func() bool {
		if _, err := e.RunOnce(w.ctx); err != nil {
			w.t.Fatal(err)
		}
		return ok()
	})
}

// remindWorld is a world with a reminder that waits, planned at the given instant in the given zone, and the process that planned it
// stopped: nothing runs but what the test runs.
func remindWorld(t *testing.T, plan, zone string, planned time.Time) (w *world, account, conversation, starter string, o engine.Obligation) {
	t.Helper()
	w = plannerWorld(t, plan)
	w.providers = map[string]engine.Provider{"reminder.create": reminderStub{}}
	w.interp.On("remind me", InterpretWork)
	w.zone, w.now = zone, func() time.Time { return planned }
	e := w.engine("engine-planner", engine.Hooks{})
	conv, err := w.client.Start(w.ctx, "concierge", "Reminder")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "remind me"); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the question", func() bool { return w.openObligations() == 1 })
	account, conversation, starter, o = w.waiting()
	return w, account, conversation, starter, o
}

func (w *world) answerAt(at time.Time, account, conversation string, o engine.Obligation, by, event string, values map[string]string) engine.ObligationAnswerReceipt {
	w.t.Helper()
	vals := map[string]json.RawMessage{}
	for k, v := range values {
		vals[k] = json.RawMessage(v)
	}
	rec, err := engine.AnswerObligation(w.ctx, w.appDB(), engine.ObligationAnswerRequest{
		AccountID: account, ConversationID: conversation, TriggerEventID: event, ObligationID: o.ID, Version: o.Version, By: by, Values: vals,
		Now: func() time.Time { return at },
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return rec
}

// "Tomorrow at 9" counts from the moment of the answer, in the zone the planning was made with: not from the time and zone of the
// process that applies it.
func TestTomorrowCountsFromTheAnswerInTheZoneOfThePlanning(t *testing.T) {
	at := time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC) // already the 27th in Auckland
	w, account, conversation, starter, o := remindWorld(t, RemindOpen, "Pacific/Auckland", at.Add(-time.Minute))
	rec := w.answerAt(at, account, conversation, o, starter, "evt_a1", map[string]string{
		"text": `"call Anna"`, "at": `{"day":{"in_days":1},"time":"09:00"}`,
	})
	if rec.WillRefuse {
		t.Error("a value that can be composed was announced as refused")
	}
	w.zone, w.now = "UTC", func() time.Time { return at.AddDate(0, 0, 5) }
	w.runUntil(w.engine("engine-later", engine.Hooks{}), "the reminder to be sent", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/remind'`) == 1
	})
	if got := w.opInput("remind"); !strings.Contains(got, `"at":"2026-11-28T09:00:00"`) {
		t.Errorf("sent %s", got)
	}
}

func TestATimeAloneTakesTheDayOfTheGuessItAnswers(t *testing.T) {
	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	w, account, conversation, starter, o := remindWorld(t, RemindGuessedDay, "Europe/Berlin", at)
	if len(o.Asks) != 1 || o.Asks[0].Reason != "CONFIRM" {
		t.Fatalf("asks %+v", o.Asks)
	}
	if rec := w.answerAt(at, account, conversation, o, starter, "evt_a1", map[string]string{"at": `{"time":"09:00"}`}); rec.WillRefuse {
		t.Error("announced as refused")
	}
	w.runUntil(w.engine("engine-2", engine.Hooks{}), "the reminder to be sent", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/remind'`) == 1
	})
	if got := w.opInput("remind"); !strings.Contains(got, `"at":"2030-06-15T09:00:00"`) {
		t.Errorf("sent %s", got)
	}
}

// A time with no known day is refused, and today is not assumed. A command that is applied twice asks again once.
func TestATimeWithoutADayIsRefusedAndAskedAgainOnce(t *testing.T) {
	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	w, account, conversation, starter, o := remindWorld(t, RemindOpen, "Europe/Berlin", at)
	values := map[string]string{"text": `"call Anna"`, "at": `{"time":"09:00"}`}
	if rec := w.answerAt(at, account, conversation, o, starter, "evt_a1", values); !rec.WillRefuse || !rec.Created {
		t.Errorf("receipt %+v: the caller must learn that it will be refused", rec)
	}
	if rec := w.answerAt(at, account, conversation, o, starter, "evt_a1", values); !rec.WillRefuse || rec.Created {
		t.Errorf("redelivered, pending: %+v", rec)
	}
	e := w.engine("engine-2", engine.Hooks{})
	refused := func() bool {
		return w.str(`SELECT status || ':' || outcome FROM robotelos_engine_commands WHERE kind = 'ANSWER'`) == "REJECTED:ANSWER_INVALID"
	}
	w.runUntil(e, "the refusal", refused)
	if rec := w.answerAt(at, account, conversation, o, starter, "evt_a1", values); !rec.WillRefuse {
		t.Errorf("redelivered, refused: %+v", rec)
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_engine_commands SET status = 'PENDING' WHERE kind = 'ANSWER'`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_engine_runs SET wake_at = now()`); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the second refusal", refused)
	w.waitReAsk() // exactly one report of this command
	if a := w.reAsked()["at"]; a["reason"] != "INVALID" || a["constraint"] != "local date and time (YYYY-MM-DDTHH:MM:SS, no time zone), required; a day is needed" {
		t.Errorf("at: %v", a)
	}
	if text := w.reAsked()["text"]; text["reason"] != "MISSING" || text["constraint"] != nil {
		t.Errorf("text: %v", text)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_plan_revisions`); n != 0 {
		t.Errorf("%d revisions", n)
	}
}

// TwoReminders are two reminders whose time is not the person's: two questions, so that one can be answered and one stay open.
const TwoReminders = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create two reminders"},"steps":[` +
	`{"key":"first","capability":"reminder.create","input":{"text":"call Anna","at":"2030-06-15T00:00:00"},"provenance":{"at":{"source":"default","confidence":0,"quote":""}}},` +
	`{"key":"second","capability":"reminder.create","input":{"text":"call Bert","at":"2030-06-16T00:00:00"},"provenance":{"at":{"source":"default","confidence":0,"quote":""}}}]}`

// "Remind me tomorrow", then "09:00": the day is in the words of the request, so the time alone is enough. The field is asked as
// missing and the planner labels it default; the quoted words are what counts. With no quote the time is kept and the day is asked for.
func TestADayOfTheRequestIsNotAskedAgain(t *testing.T) {
	const plan = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a reminder"},"steps":[` +
		`{"key":"remind","capability":"reminder.create","input":{"text":"call Anna","at":"2030-06-15T00:00:00"},` +
		`"provenance":{"text":{"source":"user","confidence":1,"quote":"call Anna"},"at":{"source":"default","confidence":0,"quote":%q,"day":{"in_days":1}}}}]}`
	now := time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC) // already the 27th in Auckland
	for _, tc := range []struct{ name, quote, sent string }{
		{"the day of the request", "tomorrow", `"at":"2026-11-28T09:00:00"`},
		{"no quote", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := plannerWorld(t, fmt.Sprintf(plan, tc.quote))
			w.providers = map[string]engine.Provider{"reminder.create": reminderStub{}}
			w.interp.On("remind me tomorrow, call Anna", InterpretWork).
				On("09:00", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"at","value":"","time":"09:00"}]}]}`)
			w.zone, w.now, w.agent.Now = "Pacific/Auckland", func() time.Time { return now }, func() time.Time { return now }
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say("remind me tomorrow, call Anna", "Quick question")
			w.eventually("the step to wait", func() bool { return w.openObligations() == 1 })
			if tc.sent == "" {
				// No day is known: the time is kept as a half (design-reminder-day-then-time.md) and the day is asked, without a refusal.
				c.say("09:00", "Quick question")
				if p := w.parts(); !strings.Contains(p, `"09:00"`) {
					t.Errorf("the time is not kept: %q", p)
				}
				w.noRefusal()
				return
			}
			c.say("09:00", "Done:")
			w.achieved()
			if got := w.opInput("remind"); !strings.Contains(got, tc.sent) {
				t.Errorf("sent %s", got)
			}
		})
	}
}

// What the engine will refuse is not acknowledged, also in a turn that is not silent because something is still asked.
func TestAnAnswerThatWillBeRefusedIsNotAcknowledged(t *testing.T) {
	w := plannerWorld(t, TwoReminders)
	w.providers = map[string]engine.Provider{"reminder.create": reminderStub{}}
	w.interp.On("remind me", InterpretWork).On("the first at nine", InterpretValues("first.at", "nine"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("remind me", "Quick question")
	w.eventually("the steps to wait", func() bool { return w.openObligations() == 2 })
	accepted := func() int {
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
	before := accepted()
	c.say("the first at nine", "Quick question")
	w.waitReAsk()
	w.eventually("the refusal", func() bool {
		return w.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'ANSWER'`) == "REJECTED"
	})
	if after := accepted(); after != before {
		t.Errorf("an answer the engine refuses was acknowledged (%d work.accepted, was %d)", after, before)
	}
}

// "Tomorrow at 9", as a person says it: the interpreter is told that the field is a date, writes the day and the time, and the
// reminder is sent for that moment.
func TestADayAndTimeSaidInTheConversationReachTheCapability(t *testing.T) {
	const said = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[` +
		`{"field":"text","value":"call Anna"},{"field":"at","value":"","day":{"in_days":1},"time":"09:00"}]}]}`
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	w := plannerWorld(t, RemindOpen)
	w.providers = map[string]engine.Provider{"reminder.create": reminderStub{}}
	w.interp.On("remind me", InterpretWork).On("tomorrow at 9, call Anna", said)
	w.zone, w.now, w.agent.Now = "Europe/Berlin", func() time.Time { return now }, func() time.Time { return now }
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("remind me", "Quick question")
	w.eventually("the step to wait", func() bool { return w.openObligations() == 1 })
	c.say("tomorrow at 9, call Anna", "Done:")
	w.achieved()
	if got := w.opInput("remind"); !strings.Contains(got, `"at":"2026-11-27T09:00:00"`) {
		t.Errorf("sent %s", got)
	}
	var formats []string
	for _, fields := range w.interp.OpenFields() {
		for _, f := range fields {
			formats = append(formats, f.Field+":"+f.Format)
		}
	}
	if !slices.Contains(formats, "at:local-date-time") {
		t.Errorf("the interpreter was told %v", formats)
	}
}

// A question opened before it kept the zone and the contract: the engine takes the zone of the planning, and nothing can be said of the
// answer when it is recorded.
func TestAQuestionWithoutAKeptZoneTakesTheZoneOfThePlanning(t *testing.T) {
	at := time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC)
	w, account, conversation, starter, o := remindWorld(t, RemindOpen, "Pacific/Auckland", at.Add(-time.Minute))
	if _, err := w.admin.Exec(`UPDATE robotelos_engine_waits SET payload = (payload::jsonb - 'zone' - 'days' - 'schema')::json WHERE kind = 'INPUT'`); err != nil {
		t.Fatal(err)
	}
	rec := w.answerAt(at, account, conversation, o, starter, "evt_old", map[string]string{"text": `"call Anna"`, "at": `{"day":{"in_days":0},"time":"09:00"}`})
	if rec.WillRefuse {
		t.Error("announced as refused without a contract to try")
	}
	w.zone = "UTC"
	w.runUntil(w.engine("engine-2", engine.Hooks{}), "the reminder to be sent", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/remind'`) == 1
	})
	if got := w.opInput("remind"); !strings.Contains(got, `"at":"2026-11-27T09:00:00"`) {
		t.Errorf("sent %s", got)
	}
}
