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
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A time of day in an answer is taken without a yes only when the words of the answering message show it
// (docs/architecture/design-time-nobody-said.md, section 4, issue 42). The reminder of the restaurant catalog says a wrong date is cheap,
// so that no day is in doubt here and only the time can be.

// sayWords answers the reminder's question with the words of the message, as the gateway hands them over.
func (r *dateRun) sayWords(event, value, words string) engine.ObligationAnswerReceipt {
	r.t.Helper()
	values := map[string]json.RawMessage{}
	for _, a := range r.o.Asks {
		values[a.Field] = json.RawMessage(value)
		if a.Field == "text" {
			values[a.Field] = json.RawMessage(`"call Anna"`)
		}
	}
	rec, err := engine.AnswerObligation(r.ctx, r.appDB(), engine.ObligationAnswerRequest{
		AccountID: r.account, ConversationID: r.conversation, TriggerEventID: event, ObligationID: r.o.ID, Version: r.o.Version, By: r.starter,
		Values: values, Words: words, Now: func() time.Time { return answeredAt },
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return rec
}

func TestATimeTheAnswerDoesNotShowIsAskedBack(t *testing.T) {
	r := planDate(t, nil, "remind me", RemindOpen)
	if rec := r.sayWords("evt_a1", `{"day":{"weekday":"friday"},"time":"00:00"}`, "on Friday"); rec.WillRefuse {
		t.Error("announced as refused")
	}
	e := r.engine("engine-2", engine.Hooks{})
	r.asksBack(e, "2026-11-27T00:00:00")
	if err := r.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	r.completes(e, "2026-11-27T00:00:00")
}

func TestATimeTheAnswerShowsIsNotAskedBack(t *testing.T) {
	for name, words := range map[string]string{
		"the words show it":                          "Friday at 8 pm",
		"no words, from an older gateway":            "",
		"no words and a time nobody said, as before": "",
	} {
		t.Run(name, func(t *testing.T) {
			r := planDate(t, nil, "remind me", RemindOpen)
			value, want := `{"day":{"weekday":"friday"},"time":"20:00"}`, "2026-11-27T20:00:00"
			if strings.HasPrefix(name, "no words and") {
				value, want = `{"day":{"weekday":"friday"},"time":"00:00"}`, "2026-11-27T00:00:00"
			}
			r.sayWords("evt_a1", value, words)
			r.completes(r.engine("engine-2", engine.Hooks{}), want)
			if n := r.approvals(); n != 0 {
				t.Errorf("%d approvals", n)
			}
		})
	}
}

// The words travel in the command: a message delivered twice, and a command applied twice, ask once.
func TestTheSameAnswerWithAnUnshownTimeAsksBackOnce(t *testing.T) {
	r := planDate(t, nil, "remind me", RemindOpen)
	value := `{"day":{"weekday":"friday"},"time":"00:00"}`
	r.sayWords("evt_a1", value, "on Friday")
	e := r.engine("engine-2", engine.Hooks{})
	r.asksBack(e, "2026-11-27T00:00:00")
	if rec := r.sayWords("evt_a1", value, "on Friday"); rec.Created || rec.WillRefuse {
		t.Errorf("redelivered: %+v", rec)
	}
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_commands SET status = 'PENDING' WHERE kind = 'ANSWER'`); err != nil {
		t.Fatal(err)
	}
	r.runUntil(e, "the second application", func() bool {
		return r.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'ANSWER'`) != "PENDING"
	})
	r.asksBack(e, "2026-11-27T00:00:00")
	if n := r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/approval/%'`); n != 1 {
		t.Errorf("%d questions", n)
	}
}

// A yes to the time on offer is not asked again; another time is.
func TestAYesToTheOfferedTimeIsNotAskedAgain(t *testing.T) {
	t.Run("the offered time", func(t *testing.T) {
		r := planDate(t, nil, "remind me", RemindGuessedDay)
		r.sayWords("evt_a1", `{"time":"10:00"}`, "yes, that is fine")
		r.completes(r.engine("engine-2", engine.Hooks{}), "2030-06-15T10:00:00")
		if n := r.approvals(); n != 0 {
			t.Errorf("%d approvals", n)
		}
	})
	t.Run("another time", func(t *testing.T) {
		r := planDate(t, nil, "remind me", RemindGuessedDay)
		r.sayWords("evt_a1", `{"time":"11:00"}`, "yes, but a bit later")
		r.asksBack(r.engine("engine-2", engine.Hooks{}), "2030-06-15T11:00:00")
	})
}

// cheapTables is the restaurant catalog with a table of which a wrong date is cheap: only a time can put the answer in doubt.
func cheapTables(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := RestaurantRegistry().List()
	for i := range defs {
		if defs[i].ID == "restaurant.reserve" {
			defs[i].WrongDateIsCheap = true
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func cheapBooking(t *testing.T) *partialRun {
	t.Helper()
	r := planBooking(t)
	r.catalog = cheapTables(t)
	return r
}

// waitsForYes runs the engine until the booking is asked back, and a while longer: one question that names the time, nothing sent.
func (r *partialRun) waitsForYes(e *engine.Engine, date, clock string) {
	r.t.Helper()
	sent := func() int { return r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`) }
	approvals := func() int { return r.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) }
	r.runUntil(e, "the time to be asked back", func() bool { return sent() > 0 || approvals() > 0 })
	for range 10 {
		if _, err := e.RunOnce(r.ctx); err != nil {
			r.t.Fatal(err)
		}
	}
	if sent() != 0 || approvals() != 1 {
		r.t.Fatalf("sent %d, %d approvals: %s", sent(), approvals(), r.opInput("reserve"))
	}
	var payload struct {
		Details map[string]any `json:"details"`
	}
	if err := json.Unmarshal([]byte(r.str(`SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)), &payload); err != nil {
		r.t.Fatal(err)
	}
	if payload.Details["date"] != date || payload.Details["time"] != clock {
		r.t.Errorf("the question names %v, want %s at %s", payload.Details, date, clock)
	}
}

func (r *partialRun) booksWithoutYes(e *engine.Engine, clock string) {
	r.t.Helper()
	r.runUntil(e, "the booking", func() bool {
		return r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`) == 1
	})
	if got := r.opInput("reserve"); !strings.Contains(got, `"time":"`+clock+`"`) {
		r.t.Errorf("sent %s", got)
	}
	if n := r.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
		r.t.Errorf("%d approvals", n)
	}
}

func (r *partialRun) completeWords(event, words string, values map[string]string) {
	r.t.Helper()
	_, version := r.question()
	rec, err := engine.AnswerObligation(r.ctx, r.appDB(), engine.ObligationAnswerRequest{
		AccountID: r.account, ConversationID: r.conversation, TriggerEventID: event, ObligationID: r.o.ID, Version: version, By: r.starter,
		Values: rawValues(values), Words: words, Now: func() time.Time { return answeredAt },
	})
	if err != nil || rec.WillRefuse {
		r.t.Fatalf("%+v %v", rec, err)
	}
}

func (r *partialRun) keepWords(event, words string, version int, values map[string]string, want ...string) {
	r.t.Helper()
	req := r.request(event, version, answeredAt, values)
	req.Words = words
	kept, _, err := engine.KeepPartial(r.ctx, r.appDB(), req)
	if err != nil || strings.Join(kept, ",") != strings.Join(want, ",") {
		r.t.Fatalf("kept %v, %v; want %v", kept, err, want)
	}
}

// A time of a field of its own (format local-time) is judged as the time of a date-time is.
func TestALocalTimeTheAnswerDoesNotShowIsAskedBack(t *testing.T) {
	r := cheapBooking(t)
	r.completeWords("evt_1", "Saturday, for two", map[string]string{"date": `"2026-11-28"`, "time": `"00:00"`, "party_size": `"2"`})
	r.waitsForYes(r.engine("engine-2", engine.Hooks{}), "2026-11-28", "00:00")
}

func TestALocalTimeTheAnswerShowsIsBooked(t *testing.T) {
	r := cheapBooking(t)
	r.completeWords("evt_1", "Saturday at 8 pm, for two", map[string]string{"date": `"2026-11-28"`, "time": `"20:00"`, "party_size": `"2"`})
	r.booksWithoutYes(r.engine("engine-2", engine.Hooks{}), "20:00")
}

// A time kept from an earlier message keeps the doubt of that message, whatever the message that completes the question says.
func TestAKeptTimeKeepsItsDoubtUntilTheQuestionIsComplete(t *testing.T) {
	t.Run("not shown", func(t *testing.T) {
		r := cheapBooking(t)
		r.keepWords("evt_1", "in the evening", 1, map[string]string{"time": `"19:00"`}, "time")
		if !strings.Contains(r.payload(), `"unshown":true`) {
			t.Errorf("the kept time does not record its doubt: %s", r.payload())
		}
		r.completeWords("evt_2", "Saturday at 7 pm, for two", map[string]string{"date": `"2026-11-28"`, "party_size": `"2"`})
		r.waitsForYes(r.engine("engine-2", engine.Hooks{}), "2026-11-28", "19:00")
	})
	t.Run("shown", func(t *testing.T) {
		r := cheapBooking(t)
		r.keepWords("evt_1", "at 7 pm", 1, map[string]string{"time": `"19:00"`}, "time")
		if strings.Contains(r.payload(), "unshown") {
			t.Errorf("a shown time records a doubt: %s", r.payload())
		}
		r.completeWords("evt_2", "Saturday, for two", map[string]string{"date": `"2026-11-28"`, "party_size": `"2"`})
		r.booksWithoutYes(r.engine("engine-2", engine.Hooks{}), "19:00")
	})
}

// Through the conversation: the gateway hands the words of the message over with the answer.
func TestTheWordsOfTheMessageTravelWithTheAnswer(t *testing.T) {
	const request, answer = "Book a table at 19:00 and a taxi", "four, and the taxi in the evening"
	w := plannerWorld(t, TwoOpen)
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("party_size", "4", "time", "18:30"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("both steps to wait", func() bool { return w.openObligations() == 2 })
	if err := c.conv.Send(w.ctx, answer); err != nil {
		t.Fatal(err)
	}
	w.eventually("the taxi to be asked back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 1
	})
	time.Sleep(300 * time.Millisecond)
	if n, _ := w.taxi.Counts(); n != 0 {
		t.Errorf("the taxi was booked (%d) before the yes", n)
	}
	if got := w.str(`SELECT payload->>'words' FROM robotelos_engine_commands WHERE kind = 'ANSWER' ORDER BY created_at LIMIT 1`); got != answer {
		t.Errorf("the command keeps the words %q", got)
	}
}
