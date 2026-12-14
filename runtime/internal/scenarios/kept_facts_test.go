//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Issue 41 (design-keep-after-refusal.md, part B): every fact about an open question that keeps values lists them under kept, beside
// what is asked, in the form the contract takes. A question that keeps nothing has no kept member.

// keptValues is the kept member of a needs_input fact as field to value; nil when the fact has none. An engine fact is JSON, a fact
// of the agent Go values.
func keptValues(data map[string]any) map[string]string {
	raw, ok := data["kept"]
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var entries []struct{ Field, Description, Value string }
	if json.Unmarshal(b, &entries) != nil {
		return nil
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.Description == "" {
			out[e.Field] = "(no description) " + e.Value
			continue
		}
		out[e.Field] = e.Value
	}
	return out
}

func (w *world) lastKept() map[string]string {
	w.t.Helper()
	asked := w.askedFacts()
	if len(asked) == 0 {
		w.t.Fatal("nothing was asked")
	}
	return keptValues(asked[len(asked)-1])
}

func (w *world) wantKeptNow(want map[string]string) {
	w.t.Helper()
	if got := w.lastKept(); !maps.Equal(got, want) {
		w.t.Errorf("kept %v, want %v", got, want)
	}
}

// reAskKept is the kept member of the engine's re-ask after a refusal.
func (w *world) reAskKept() map[string]string {
	w.t.Helper()
	var in struct {
		Facts []struct {
			Kind string         `json:"kind"`
			Data map[string]any `json:"data"`
		} `json:"facts"`
	}
	if err := json.Unmarshal([]byte(w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/again/%'`)), &in); err != nil {
		w.t.Fatal(err)
	}
	for _, f := range in.Facts {
		if f.Kind == "plan.needs_input" {
			return keptValues(f.Data)
		}
	}
	return nil
}

func TestTheFactAfterAPartialAnswerListsTheKeptValue(t *testing.T) {
	w, c := bookingTalk(t)
	c.say("at 8 pm", "Quick question")
	w.wantAskedNow("date")
	w.wantKeptNow(map[string]string{"time": "20:00"})
}

func TestTheDayKeptInWordsIsListedAsTheDayItMeans(t *testing.T) {
	w, c := bookingTalk(t)
	c.say("on Friday", "Quick question")
	w.wantAskedNow("time")
	w.wantKeptNow(map[string]string{"date": "2026-11-27"})
}

// An earlier value stays listed when a later message gives a value that is not kept, or gives no value at all.
func TestAKeptValueStaysListedWhenTheNextAnswerAddsNothing(t *testing.T) {
	for _, tc := range []struct{ name, turn, interpret string }{
		{"an invalid day", "on someday", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"date","value":"","day":{"weekday":"someday"}}]}]}`},
		{"an answer without a value", "the day I said", InterpretAnswer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c := bookingTalk(t)
			w.interp.On(tc.turn, tc.interpret)
			c.say("at 8 pm", "Quick question")
			c.say(tc.turn, "Quick question")
			w.wantAskedNow("date")
			w.wantKeptNow(map[string]string{"time": "20:00"})
		})
	}
}

func TestATurnThatAnswersNothingListsTheKeptValue(t *testing.T) {
	w, c := bookingTalk(t)
	w.interp.On("hello there", InterpretChat())
	c.say("at 8 pm", "Quick question")
	c.say("hello there", "Quick question")
	w.wantAskedNow("date")
	w.wantKeptNow(map[string]string{"time": "20:00"})
}

func TestNothingKeptMeansNoKeptMember(t *testing.T) {
	w, c := bookingTalk(t)
	w.interp.On("hello there", InterpretChat())
	c.say("late", "Quick question") // given, and not kept
	w.wantAskedNow("date", "time")
	if _, ok := w.askedFacts()[len(w.askedFacts())-1]["kept"]; ok {
		t.Error("a fact after a value that was not kept has a kept member")
	}
	c.say("hello there", "Quick question")
	if _, ok := w.askedFacts()[len(w.askedFacts())-1]["kept"]; ok {
		t.Error("the repeat of a question that keeps nothing has a kept member")
	}
}

// The question moved on while the interpreter was asked: what is asked now is told with what the question keeps now.
func TestAQuestionThatMovedOnIsToldWithWhatItKeepsNow(t *testing.T) {
	w, c := bookingTalk(t)
	account, conversation, starter, o := w.waiting()
	w.interp.On(staleTime, InterpretValues("time", "20:00")).
		OnceDuring(staleTime, w.whileAsking(starter, o, account, conversation, map[string]string{"date": friday}))
	c.say(staleTime, "Quick question")
	w.wantAskedNow("time")
	w.wantKeptNow(map[string]string{"date": "2026-11-27"})
}

// The engine's re-ask after a refusal lists the refused day under ask and the kept time under kept.
func TestTheReAskAfterARefusalListsWhatStaysKept(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"time": `"20:00"`}, "time")
	if rec := r.complete("evt_2", answeredAt, map[string]string{"date": `{"day":{"weekday":"someday"}}`, "party_size": `"2"`}, nil); !rec.WillRefuse {
		t.Error("an invalid day was not announced as refused")
	}
	r.runUntil(r.engine("engine-2", engine.Hooks{}), "the refusal", func() bool { return r.command() == "REJECTED:ANSWER_INVALID" })
	r.waitReAsk()
	asked := r.reAsked()
	if asked["date"]["reason"] != "INVALID" || asked["time"] != nil {
		t.Errorf("asked again for %v", asked)
	}
	if got, want := r.reAskKept(), map[string]string{"time": "20:00"}; !maps.Equal(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}

// KeepPartial reports, beside the fields a message kept, everything the question keeps then: after a new value, on a redelivery, on a
// message that keeps nothing new, and while an answer waits for the engine.
func TestKeepPartialReportsAllThatTheQuestionKeeps(t *testing.T) {
	r := planBooking(t)
	values := func(all []engine.KeptField) map[string]string {
		out := map[string]string{}
		for _, k := range all {
			out[k.Field] = k.Value
		}
		return out
	}
	check := func(name string, kept []string, all []engine.KeptField, err error, wantKept []string, want map[string]string) {
		t.Helper()
		if err != nil || !slices.Equal(kept, wantKept) || !maps.Equal(values(all), want) {
			t.Errorf("%s: kept %v, all %+v, %v; want %v and %v", name, kept, all, err, wantKept, want)
		}
	}
	kept, all, err := r.keepAll("evt_1", 1, answeredAt, map[string]string{"time": `"20:00"`})
	check("a new value", kept, all, err, []string{"time"}, map[string]string{"time": "20:00"})
	kept, all, err = r.keepAll("evt_2", 2, answeredAt, map[string]string{"date": friday})
	check("a second value", kept, all, err, []string{"date"}, map[string]string{"time": "20:00", "date": "2026-11-27"})
	kept, all, err = r.keepAll("evt_1", 3, answeredAt.Add(time.Hour), map[string]string{"time": `"20:00"`})
	check("a redelivery", kept, all, err, []string{"time"}, map[string]string{"time": "20:00", "date": "2026-11-27"})
}

func TestKeepPartialReportsAllThatIsKeptWhenNothingNewIs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(r *partialRun)
	}{
		{"a value that is not kept", func(*partialRun) {}},
		{"an answer that waits for the engine", func(r *partialRun) {
			r.complete("evt_all", answeredAt, map[string]string{"date": friday, "party_size": `"2"`}, nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := planBooking(t)
			r.mustKeep("evt_1", 1, answeredAt, map[string]string{"time": `"20:00"`}, "time")
			tc.prepare(r)
			kept, all, err := r.keepAll("evt_2", 2, answeredAt, map[string]string{"party_size": `"99"`})
			if err != nil || len(kept) != 0 || len(all) != 1 || all[0].Field != "time" || all[0].Value != "20:00" {
				t.Errorf("kept %v, all %+v, %v; want nothing new and the time", kept, all, err)
			}
		})
	}
}
