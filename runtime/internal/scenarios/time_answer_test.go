//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A time of day in an answer that the person's words do not show is asked back before anything is sent (design-time-nobody-said.md,
// section 4, the answer side; issue 42). The reminder of the restaurant catalog says that a wrong date is cheap, so a day with no known
// one is no doubt: what is asked back here is the time alone. answeredAt is Thursday 2026-11-26, so Friday is 2026-11-27.

// saidWhen is the interpreter's answer for the reminder: the text, and the day and time it wrote for "at".
func saidWhen(text, day, clock string) string {
	return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[` +
		`{"field":"text","value":"` + text + `"},{"field":"at","value":"","day":` + day + `,"time":"` + clock + `"}]}]}`
}

// saidAt is the interpreter's answer that gives the day and time of "at" alone.
func saidAt(day, clock string) string {
	return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[` +
		`{"field":"at","value":"","day":` + day + `,"time":"` + clock + `"}]}]}`
}

// remindTalk is a conversation in which the reminder of RemindOpen waits for its text and its time.
func remindTalk(t *testing.T, interp map[string]string) (*world, *talk) {
	t.Helper()
	w := plannerWorld(t, RemindOpen)
	w.providers = map[string]engine.Provider{"reminder.create": reminderStub{}}
	w.interp.On("remind me", InterpretWork)
	for said, out := range interp {
		w.interp.On(said, out)
	}
	w.zone, w.now, w.agent.Now = "Europe/Berlin", func() time.Time { return answeredAt }, func() time.Time { return answeredAt }
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("remind me", "Quick question")
	w.eventually("the step to wait", func() bool { return w.openObligations() == 1 })
	return w, c
}

func (w *world) reminders() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/remind'`)
}

// waitsForTheYes says that the step waits for a yes that names the composed value, and that nothing was sent before it.
func (w *world) waitsForTheYes(at string) {
	w.t.Helper()
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	time.Sleep(500 * time.Millisecond) // long enough for a reminder sent too early
	if n := w.reminders(); n != 0 {
		w.t.Fatalf("sent before the yes: %s", w.opInput("remind"))
	}
	var payload struct {
		Details map[string]any `json:"details"`
	}
	if err := json.Unmarshal([]byte(w.str(`SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)), &payload); err != nil {
		w.t.Fatal(err)
	}
	if payload.Details["at"] != at {
		w.t.Errorf("the question names %v, want %s", payload.Details, at)
	}
}

// sentOnce says that the reminder was sent once, for that moment.
func (w *world) sentOnce(at string) {
	w.t.Helper()
	w.achieved()
	if got := w.opInput("remind"); w.reminders() != 1 || !strings.Contains(got, `"at":"`+at+`"`) {
		w.t.Errorf("%d sent, %s: want %s once", w.reminders(), got, at)
	}
}

// "On Friday", and the model adds midnight: the step waits for a yes that names Friday and the time, and a yes sends it once.
func TestATimeTheAnswerDidNotSayIsAskedBack(t *testing.T) {
	const msg = "on Friday, call Anna"
	w, c := remindTalk(t, map[string]string{msg: saidWhen("call Anna", `{"weekday":"friday"}`, "00:00")})
	c.say(msg, "Shall I")
	w.waitsForTheYes("2026-11-27T00:00:00")
	if got := w.str(`SELECT payload::jsonb->>'words' FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); got != msg {
		t.Errorf("the command keeps the words %q", got)
	}
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.sentOnce("2026-11-27T00:00:00")
}

// "Friday at 8 pm" shows the time: no yes is asked.
func TestATimeTheAnswerSaidIsNotAskedBack(t *testing.T) {
	const msg = "Friday at 8 pm, call Anna"
	w, c := remindTalk(t, map[string]string{msg: saidWhen("call Anna", `{"weekday":"friday"}`, "20:00")})
	c.say(msg, "Done:")
	w.sentOnce("2026-11-27T20:00:00")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
		t.Errorf("%d approvals", n)
	}
}

// An answer recorded without the words, as an older gateway records it, is judged as before: the time is taken.
func TestAnAnswerWithoutWordsIsJudgedAsBefore(t *testing.T) {
	r := planDate(t, nil, "remind me", RemindOpen)
	if rec := r.say(`{"day":{"weekday":"friday"},"time":"00:00"}`); rec.WillRefuse {
		t.Error("announced as refused")
	}
	r.completes(r.engine("engine-2", engine.Hooks{}), "2026-11-27T00:00:00")
	if n := r.approvals(); n != 0 {
		t.Errorf("%d approvals", n)
	}
}

// A time kept from a message that did not show it is asked back when a later message completes the question; one that was shown is not,
// whatever the completing message says.
func TestAKeptTimeIsAskedBackByTheWordsThatGaveIt(t *testing.T) {
	for _, tc := range []struct {
		name, first, clock, until, approval string
	}{
		{"not shown", "on Friday", "00:00", "Shall I", "OPEN/"},
		{"shown", "Friday at 8 pm", "20:00", "Done:", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c := remindTalk(t, map[string]string{
				tc.first:    saidAt(`{"weekday":"friday"}`, tc.clock),
				"call Anna": InterpretValues("text", "call Anna"),
			})
			c.say(tc.first, "Quick question")
			if got := w.str(`SELECT coalesce(payload::jsonb->'given'->'at'->>'unshown', 'absent') FROM robotelos_engine_waits WHERE kind = 'INPUT'`); (got == "true") != (tc.approval != "") {
				t.Errorf("the kept time is unshown: %s", got)
			}
			c.say("call Anna", tc.until)
			at := "2026-11-27T" + tc.clock + ":00"
			if tc.approval == "" {
				w.sentOnce(at)
				if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
					t.Errorf("%d approvals", n)
				}
				return
			}
			w.waitsForTheYes(at)
			if err := w.decide("APPROVE", "evt_yes"); err != nil {
				t.Fatal(err)
			}
			w.sentOnce(at)
		})
	}
}
