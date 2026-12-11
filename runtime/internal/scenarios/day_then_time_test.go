//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The day, then the time, of a reminder, said in two messages (docs/architecture/design-reminder-day-then-time.md, issue 43). The half
// that is valid on its own is kept in the payload member parts, the other half is asked, and the reminder is made once both are known.
// answeredAt is Thursday 2026-11-26, so "tomorrow" is Friday 2026-11-27.

// RemindDentist is a reminder whose text the person said and whose moment is asked.
const RemindDentist = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a reminder"},"steps":[` +
	`{"key":"remind","capability":"reminder.create","input":{"text":"call the dentist","at":"2030-06-15T00:00:00"},` +
	`"provenance":{"text":{"source":"user","confidence":1,"quote":"call the dentist"},"at":{"source":"default","confidence":0,"quote":""}}}]}`

const remindDentist = "Remind me to call the dentist."

// saidDay and saidTime are the interpreter's answers that give one half of "at".
func saidDay(day string) string {
	return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"at","value":"","day":` + day + `}]}]}`
}

func saidTime(clock string) string {
	return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"at","value":"","time":"` + clock + `"}]}]}`
}

// testClock is the clock of the answers, which a test moves between two messages.
type testClock struct{ at atomic.Int64 }

func (c *testClock) now() time.Time   { return time.Unix(0, c.at.Load()).UTC() }
func (c *testClock) set(at time.Time) { c.at.Store(at.UnixNano()) }

var dentistInterp = map[string]string{
	"tomorrow":  saidDay(`{"in_days":1}`),
	"at 9":      saidTime("09:00"),
	"at 25:00":  saidTime("25:00"),
	"on Sunday": saidDay(`{"weekday":"sunday"}`),
}

// dentistTalk is a conversation in which the reminder waits for its moment alone.
func dentistTalk(t *testing.T, catalog *taskplanner.Registry) (*world, *talk, *testClock) {
	t.Helper()
	w := plannerWorld(t, RemindDentist)
	if catalog != nil {
		w.catalog = catalog
	}
	w.providers = map[string]engine.Provider{"reminder.create": reminderStub{}}
	w.interp.On(remindDentist, InterpretWork)
	for said, out := range dentistInterp {
		w.interp.On(said, out)
	}
	clock := &testClock{}
	clock.set(answeredAt)
	w.zone, w.now, w.agent.Now = "Europe/Berlin", func() time.Time { return answeredAt }, clock.now
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(remindDentist, "Quick question")
	w.eventually("the step to wait", func() bool { return w.openObligations() == 1 })
	return w, c, clock
}

// parts is the member parts of the open question, "" when it has none.
func (w *world) parts() string {
	return w.str(`SELECT coalesce(payload::jsonb->>'parts', '') FROM robotelos_engine_waits WHERE kind = 'INPUT'`)
}

// noRefusal says that no answer was refused and nothing was asked again with a refusal.
func (w *world) noRefusal() {
	w.t.Helper()
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER' AND status = 'REJECTED'`); n != 0 {
		w.t.Errorf("%d answers refused", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/again/%'`); n != 0 {
		w.t.Errorf("%d questions put again after a refusal", n)
	}
}

func TestADayThenATimeMakesTheReminder(t *testing.T) {
	w, c, _ := dentistTalk(t, nil)
	c.say("tomorrow", "Quick question")
	if p := w.parts(); !strings.Contains(p, `"in_days": 1`) {
		t.Fatalf("the day is not kept: %q", p)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); n != 0 {
		t.Errorf("a half was recorded as %d answers", n)
	}
	c.say("at 9", "Done:")
	w.sentOnce("2026-11-27T09:00:00")
	w.noRefusal()
}

func TestATimeThenADayMakesTheReminder(t *testing.T) {
	w, c, _ := dentistTalk(t, nil)
	c.say("at 9", "Quick question")
	if p := w.parts(); !strings.Contains(p, `"09:00"`) {
		t.Fatalf("the time is not kept: %q", p)
	}
	c.say("tomorrow", "Done:")
	w.sentOnce("2026-11-27T09:00:00")
	w.noRefusal()
}

// "tomorrow" said at 23:58 is the day after that message, also when "at 9" is said after midnight.
func TestAKeptDayIsTheDayAfterTheMessageThatSaidIt(t *testing.T) {
	w, c, clock := dentistTalk(t, nil)
	clock.set(time.Date(2026, 11, 26, 22, 58, 0, 0, time.UTC)) // Thursday 23:58 in Berlin
	c.say("tomorrow", "Quick question")
	clock.set(time.Date(2026, 11, 26, 23, 2, 0, 0, time.UTC)) // Friday 00:02
	c.say("at 9", "Done:")
	w.sentOnce("2026-11-27T09:00:00")
}

// A second day replaces the first.
func TestASecondDayReplacesTheKeptDay(t *testing.T) {
	w, c, _ := dentistTalk(t, nil)
	c.say("tomorrow", "Quick question")
	c.say("on Sunday", "Quick question")
	c.say("at 9", "Done:")
	w.sentOnce("2026-11-29T09:00:00")
}

// An invalid half is not kept and is asked again with its reason.
func TestAnInvalidHalfIsNotKeptAndAskedWithItsReason(t *testing.T) {
	w, c, _ := dentistTalk(t, nil)
	c.say("at 25:00", "Quick question")
	w.waitReAsk()
	if got := w.str(`SELECT outcome FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); got != "ANSWER_INVALID" {
		t.Errorf("the answer ended as %s", got)
	}
	if c, _ := w.reAsked()["at"]["constraint"].(string); !strings.Contains(c, "HH:MM") {
		t.Errorf("asked again without the reason: %v", w.reAsked())
	}
	if p := w.parts(); p != "" {
		t.Errorf("the invalid half was kept: %s", p)
	}
}

// "tomorrow", then "at 25:00", then "at 9": the refused time does not drop the kept day.
func TestARefusedTimeKeepsTheKeptDay(t *testing.T) {
	w, c, _ := dentistTalk(t, nil)
	c.say("tomorrow", "Quick question")
	c.say("at 25:00", "Quick question")
	w.waitReAsk()
	if p := w.parts(); !strings.Contains(p, `"in_days": 1`) {
		t.Fatalf("the day was dropped: %q", p)
	}
	c.say("at 9", "Done:")
	w.sentOnce("2026-11-27T09:00:00")
}

// Where a wrong date is not cheap, the completed field asks for a yes.
func TestAKeptDayAsksForAYesWhereAWrongDateIsNotCheap(t *testing.T) {
	w, c, _ := dentistTalk(t, reminderOf(t, costly))
	c.say("tomorrow", "Quick question")
	c.say("at 9", "Shall I")
	w.waitsForTheYes("2026-11-27T09:00:00")
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.sentOnce("2026-11-27T09:00:00")
}

// A half delivered twice is kept once; one from someone who may not answer, for an old version, or after the question lapsed is not
// kept at all.
func TestAHalfIsKeptOnceAndOnlyFromTheResponder(t *testing.T) {
	r := planDate(t, nil, remindDentist, RemindDentist)
	day := map[string]json.RawMessage{"at": json.RawMessage(`{"day":{"in_days":1}}`)}
	request := func(trigger string, at time.Time) engine.PartialAnswerRequest {
		return engine.PartialAnswerRequest{
			AccountID: r.account, ConversationID: r.conversation, TriggerEventID: trigger,
			ObligationID: r.o.ID, Version: r.o.Version, By: r.starter, Values: day, Words: "tomorrow", Now: func() time.Time { return at },
		}
	}
	payload := func() string { return r.str(`SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'INPUT'`) }
	stored := payload()
	for _, tc := range []struct {
		name   string
		change func(*engine.PartialAnswerRequest)
		want   error
	}{
		{"another person", func(p *engine.PartialAnswerRequest) { p.By = "par_mallory" }, engine.ErrWrongResponder},
		{"a stale version", func(p *engine.PartialAnswerRequest) { p.Version++ }, engine.ErrObligationStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request("evt_"+tc.name, answeredAt)
			tc.change(&req)
			if kept, _, err := engine.KeepPartial(r.ctx, r.appDB(), req); !errors.Is(err, tc.want) || len(kept) != 0 {
				t.Errorf("kept %v, %v; want %v", kept, err, tc.want)
			}
			if got := payload(); got != stored {
				t.Errorf("the question changed: %s", got)
			}
		})
	}
	kept, _, err := engine.KeepPartial(r.ctx, r.appDB(), request("evt_day", answeredAt))
	if err != nil || len(kept) != 0 {
		t.Fatalf("kept %v, %v: a half is no kept field", kept, err)
	}
	once := payload()
	if !strings.Contains(once, `"parts"`) || r.str(`SELECT version::text FROM robotelos_engine_waits WHERE kind = 'INPUT'`) != "2" {
		t.Fatalf("the day was not kept once: %s", once)
	}
	// Delivered again, an hour later and with the version it was sent with: the instant of the first stays, and the version too.
	if _, _, err := engine.KeepPartial(r.ctx, r.appDB(), request("evt_day", answeredAt.Add(14*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if got := payload(); got != once {
		t.Errorf("redelivery changed the question:\n%s\n%s", once, got)
	}
	open, err := engine.OpenObligations(r.ctx, r.appDB(), r.account, r.conversation)
	if err != nil || len(open) != 1 {
		t.Fatal(open, err)
	}
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_waits SET expires_at = now() - interval '1 second' WHERE kind = 'INPUT'`); err != nil {
		t.Fatal(err)
	}
	late := request("evt_late", answeredAt)
	late.Version = open[0].Version
	late.Values = map[string]json.RawMessage{"at": json.RawMessage(`{"day":{"in_days":3}}`)}
	if _, _, err := engine.KeepPartial(r.ctx, r.appDB(), late); !errors.Is(err, engine.ErrObligationExpired) {
		t.Errorf("after the expiry: %v", err)
	}
	if got := payload(); got != once {
		t.Errorf("a lapsed question changed: %s", got)
	}
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_waits SET expires_at = now() + interval '1 hour' WHERE kind = 'INPUT'`); err != nil {
		t.Fatal(err)
	}
	// The time completes the field: one reminder, on the day after the message that kept the day.
	if rec := r.answerAt(answeredAt.Add(20*time.Hour), r.account, r.conversation, open[0], r.starter, "evt_time", map[string]string{"at": `{"time":"09:00"}`}); rec.WillRefuse {
		t.Fatal("announced as refused")
	}
	r.completes(r.engine("engine-2", engine.Hooks{}), "2026-11-27T09:00:00")
}

// In a question that asks the text too, the time that completes a kept day is kept as the composed moment, and the text completes the
// question.
func TestADayThenATimeThenTheTextMakesTheReminder(t *testing.T) {
	w, c := remindTalk(t, map[string]string{"tomorrow": saidDay(`{"in_days":1}`), "at 9": saidTime("09:00"), "call Anna": InterpretValues("text", "call Anna")})
	c.say("tomorrow", "Quick question")
	c.say("at 9", "Quick question")
	if got := w.str(`SELECT coalesce(payload::jsonb->'given'->'at'->>'value', '') || '|' || coalesce(payload::jsonb->>'parts', '') FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "2026-11-27T09:00:00|" {
		t.Errorf("kept %q", got)
	}
	c.say("call Anna", "Done:")
	w.sentOnce("2026-11-27T09:00:00")
	w.noRefusal()
}
