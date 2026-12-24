// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A time of day in an answer is taken without a yes only when the words of the message show it (docs/architecture/design-time-nobody-said.md,
// section 4, the answer side).

// Thursday 2026-11-26, 10:00 UTC: "Friday" is 2026-11-27.
var timeAnsweredAt = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

// cheapDef is a field of the format of which a wrong date is cheap, so that a day with no known one is no doubt and only the time can be.
func cheapDef(format string) taskplanner.CapabilityDef {
	def := dateDef(format)
	def.WrongDateIsCheap = true
	return def
}

func TestATimeTheWordsDoNotShowIsInDoubt(t *testing.T) {
	friday := map[string]string{"at": "2026-11-27"} // a known day, so that the day of a written-out value is no doubt
	for _, tc := range []struct {
		name, format, value, words string
		days                       map[string]string
		doubt                      bool
	}{
		{"on Friday, and the model adds midnight", "local-date-time", `{"day":{"weekday":"friday"},"time":"00:00"}`, "on Friday", nil, true},
		{"on Friday, and the model adds the evening", "local-date-time", `{"day":{"weekday":"friday"},"time":"19:00"}`, "on Friday", nil, true},
		{"Friday at 8 pm", "local-date-time", `{"day":{"weekday":"friday"},"time":"20:00"}`, "Friday at 8 pm", nil, false},
		// The digits show a time in any language (issue 129); a number that is the day's, or that nothing explains, shows none.
		{"a German time", "local-date-time", `{"day":{"in_days":1},"time":"09:00"}`, "morgen um 9 Uhr", nil, false},
		{"a German time with minutes", "local-date-time", `{"day":{"in_days":1},"time":"19:30"}`, "morgen um 19 Uhr 30", nil, false},
		{"minutes that were not said", "local-date-time", `{"day":{"in_days":1},"time":"19:30"}`, "morgen um 19 Uhr", nil, true},
		{"the minutes were left out", "local-date-time", `{"day":{"in_days":1},"time":"19:00"}`, "morgen um 19 Uhr 30", nil, true},
		{"noon in December", "local-date-time", `{"day":{"on_month":12,"on_day":5},"time":"12:00"}`, "am 5. Dezember um 12 Uhr", nil, false},
		{"a date in digits and a time", "local-date-time", `{"day":{"on_month":12,"on_day":5},"time":"19:00"}`, "am 5.12. um 19 Uhr", nil, false},
		{"the day is not the time", "local-date-time", `{"day":{"on_month":12,"on_day":5},"time":"17:00"}`, "am 5. Dezember", nil, true},
		{"nor is the day of a weekday", "local-date-time", `{"day":{"weekday":"friday"},"time":"03:00"}`, "Freitag, den 27.", nil, true},
		{"nor are the days from now", "local-date-time", `{"day":{"in_days":3},"time":"15:00"}`, "in 3 Tagen", nil, true},
		{"a span of hours", "local-date-time", `{"day":{"in_days":1},"time":"17:00"}`, "morgen von 15 bis 17 Uhr", nil, true},
		{"a German time in words", "local-date-time", `{"day":{"in_days":1},"time":"19:30"}`, "morgen um halb acht", nil, true},
		{"Friday, 20:00", "local-date-time", `{"day":{"weekday":"friday"},"time":"20:00"}`, "Friday, 20:00", nil, false},
		{"no words: judged as before", "local-date-time", `{"day":{"weekday":"friday"},"time":"00:00"}`, "", nil, false},
		{"only blanks: no words", "local-date-time", `{"day":{"weekday":"friday"},"time":"00:00"}`, "  ", nil, false},
		{"a time alone, not said", "local-date-time", `{"time":"09:00"}`, "the usual", friday, true},
		{"a time alone, said", "local-date-time", `{"time":"09:00"}`, "at 9", friday, false},
		{"written out, the time not said", "local-date-time", `"2026-11-27T00:00:00"`, "on Friday", friday, true},
		{"written out, the time said", "local-date-time", `"2026-11-27T20:00:00"`, "Friday 8 pm", friday, false},
		{"a local time, not said", "local-time", `"00:00"`, "on Friday", nil, true},
		{"a local time, said", "local-time", `"20:00"`, "at 8 pm", nil, false},
		{"a local time with seconds, said", "local-time", `"20:00:00"`, "20:00", nil, false},
		// A zoned date-time is not judged (the planner's timeFields skips it too): `TimeShown` never matches a zoned value, so judging it would ask for a yes on every answer.
		{"a zoned date-time, said", "date-time", `"2026-11-27T20:00:00+01:00"`, "at 8 pm", nil, false},
		{"a zoned date-time, not said", "date-time", `"2026-11-27T00:00:00+01:00"`, "on Friday", nil, false},
		{"a date has no time", "date", `{"day":{"weekday":"friday"}}`, "on Friday", nil, false},
		{"a field of no time format", "", `"00:00"`, "on Friday", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dateObligation(taskplanner.AskMissing, "", "UTC", tc.days)
			a := ObligationAnswer{Values: map[string]json.RawMessage{"at": json.RawMessage(tc.value)}, Words: tc.words}
			_, doubt, err := composeDates(o, a, cheapDef(tc.format), timeAnsweredAt)
			if err != nil || doubt != tc.doubt {
				t.Errorf("doubt %v, %v; want %v", doubt, err, tc.doubt)
			}
		})
	}
}

// A yes turns into the guess (interpreter.md): the time of the guess on offer needs no words, also when the day is another one. The time
// part alone is compared, with or without seconds.
func TestTheTimeOfTheGuessOnOfferIsNoDoubt(t *testing.T) {
	for _, tc := range []struct {
		name, format, assumed, value, words string
		doubt                               bool
	}{
		{"yes", "local-date-time", "2026-12-02T10:00:00", `"2026-12-02T10:00:00"`, "yes", false},
		{"yes, as a time alone", "local-date-time", "2026-12-02T10:00:00", `{"time":"10:00"}`, "yes", false},
		{"yes, but Saturday", "local-date-time", "2026-12-02T10:00:00", `{"day":{"weekday":"saturday"},"time":"10:00"}`, "yes, but Saturday", false},
		{"yes, and another time nobody said", "local-date-time", "2026-12-02T10:00:00", `{"time":"11:00"}`, "yes, a bit later", true},
		{"a local time with seconds on offer", "local-time", "19:00:00", `"19:00"`, "yes", false},
		{"a local time on offer, another one", "local-time", "19:00", `"19:30"`, "yes", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := dateObligation(taskplanner.AskConfirm, tc.assumed, "UTC", nil)
			if got := o.timeInDoubt(o.Asks[0], tc.format, json.RawMessage(tc.value), nil, tc.words, timeAnsweredAt); got != tc.doubt {
				t.Errorf("time in doubt %v, want %v", got, tc.doubt)
			}
		})
	}
	// The guess counts only while it is on offer: the same value for a field that is asked as missing is judged by the words.
	o := dateObligation(taskplanner.AskMissing, "2026-12-02T10:00:00", "UTC", nil)
	if !o.timeInDoubt(o.Asks[0], "local-date-time", json.RawMessage(`{"time":"10:00"}`), nil, "yes", timeAnsweredAt) {
		t.Error("a missing value has no guess on offer")
	}
}

// keptTimeQuestion asks the time and the number of people of a table, and keeps the time as given.
func keptTimeQuestion(t *testing.T, given string) Obligation {
	t.Helper()
	payload := `{"ask":[` +
		`{"capability":"restaurant.reserve","field":"time","reason":"MISSING","description":"the time"},` +
		`{"capability":"restaurant.reserve","field":"party_size","reason":"MISSING","description":"how many"}],` +
		`"zone":"Europe/Berlin",` +
		`"schema":{"type":"object","properties":{"time":{"type":"string","format":"local-time"},"party_size":{"type":"integer"}}},` +
		`"given":` + given + `}`
	o := Obligation{ID: "obl_t", Version: 2}
	if err := o.readPayload(payload); err != nil {
		t.Fatal(err)
	}
	return o
}

// A kept time is judged by what was recorded when it was kept, never by the words of the message that completes the question.
func TestAKeptTimeIsJudgedByWhatWasRecordedWhenItWasKept(t *testing.T) {
	def := taskplanner.CapabilityDef{ID: "restaurant.reserve", InputSchema: map[string]any{
		"type": "object", "properties": map[string]any{
			"time":       map[string]any{"type": "string", "format": "local-time"},
			"party_size": map[string]any{"type": "integer"},
		},
	}}
	for _, tc := range []struct {
		name, given, words string
		doubt              bool
	}{
		{"kept unshown, then four", `{"time":{"value":"00:00","at":"` + keptAt + `","trigger":"evt_1","unshown":true}}`, "four", true},
		{"kept unshown, then words that show it", `{"time":{"value":"00:00","at":"` + keptAt + `","trigger":"evt_1","unshown":true}}`, "four, at 00:00", true},
		{"kept shown, then words that do not show it", `{"time":{"value":"20:00","at":"` + keptAt + `","trigger":"evt_1"}}`, "four", false},
		// A value kept before the flag was recorded has none, and is judged as it was then.
		{"kept before the flag", `{"time":{"value":"00:00","at":"` + keptAt + `","trigger":"evt_1"}}`, "four", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := keptTimeQuestion(t, tc.given)
			a := ObligationAnswer{Values: map[string]json.RawMessage{"party_size": json.RawMessage(`4`)}, Words: tc.words}
			filled, doubt, err := o.take(a, def, json.RawMessage(`{"time":"12:00","party_size":1}`), timeAnsweredAt)
			if err != nil || doubt != tc.doubt {
				t.Fatalf("doubt %v, %v; want %v", doubt, err, tc.doubt)
			}
			if !strings.Contains(string(filled), `"party_size":4`) {
				t.Errorf("filled %s", filled)
			}
		})
	}
}

// A time that was shown is kept without the flag, so that what is stored is what an older engine wrote.
func TestAShownKeptTimeIsStoredWithoutTheFlag(t *testing.T) {
	shown, err := json.Marshal(keptValue{Value: json.RawMessage(`"20:00"`), At: timeAnsweredAt, Trigger: "evt_1"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(shown), "unshown") {
		t.Errorf("stored %s", shown)
	}
	unshown, err := json.Marshal(keptValue{Value: json.RawMessage(`"00:00"`), At: timeAnsweredAt, Trigger: "evt_1", Unshown: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unshown), `"unshown":true`) {
		t.Errorf("stored %s", unshown)
	}
}
